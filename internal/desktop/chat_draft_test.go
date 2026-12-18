package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"goim/internal/domain"
)

func TestMixedChatDraftPreviewBackspaceAndSendOrder(t *testing.T) {
	h := newShellTestHarness(t, shellTestState(t))
	h.ui.selectConversation("conv-alice")
	h.settle()
	cache := t.TempDir()
	h.ui.clipboardCacheDir = func() (string, error) { return cache, nil }
	image, err := os.ReadFile(writeExtraTestPNG(t, "paste-source.png"))
	if err != nil {
		t.Fatal(err)
	}
	key := func(key gfx.Key) {
		t.Helper()
		if err := h.driver.Key(key, 0); err != nil {
			t.Fatal(err)
		}
	}
	paste := func() {
		t.Helper()
		if err := h.driver.SetClipboardImage(image); err != nil {
			t.Fatal(err)
		}
		if _, err := h.driver.ShortcutChord(gfx.ModifierControl, 'v'); err != nil {
			t.Fatal(err)
		}
		h.settle()
	}

	h.typeInto(h.ui.ids.chatEditorField, "前后")
	key(gfx.KeyLeft)
	paste()
	draft := h.ui.mixedDraft("conv-alice")
	if draft == nil || len(draft.files) != 1 {
		t.Fatal("image paste never reached the composer")
	}
	path := draft.files[0].file.SourcePath
	want := []domain.ChatDraftPart{{Text: "前"}, {Path: path}, {Text: "后"}}
	if !slices.Equal(draft.parts(), want) || h.snapshot().Focused != draft.texts[1].id {
		t.Fatalf("draft did not insert at caret or move focus after the image: %+v", draft.parts())
	}
	h.waitFor(func() bool { return bitmapReady(h.ui.fileBitmap(path)) })
	h.clickID(draft.files[0].id)
	if h.ui.imageViewerOpen() || draft.selectedFile() != 0 {
		t.Fatal("a single click must select the attachment without opening it")
	}
	hit, _ := h.findHit(draft.files[0].id)
	if err := h.driver.DoubleClick(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !h.ui.imageViewerOpen() || h.ui.viewerPath() != path {
		t.Fatal("draft image did not open in the viewer")
	}
	key(gfx.KeyEscape)
	h.settle()
	if h.ui.imageViewerOpen() || h.snapshot().Focused != draft.texts[1].id {
		t.Fatal("closing the image viewer did not restore the composer")
	}

	paste()
	draft = h.ui.mixedDraft("conv-alice")
	if len(draft.files) != 2 {
		t.Fatal("second image did not remain in the draft")
	}
	key(gfx.KeyBackspace)
	h.settle()
	if !slices.Equal(draft.parts(), want) {
		t.Fatalf("Backspace removed text or the wrong image: %+v", draft.parts())
	}

	if hasCommandKind(h.backend.commandLog(), domain.SendFiles) || hasCommandKind(h.backend.commandLog(), domain.SendChatDraft) {
		t.Fatal("local preview, paste, or deletion sent a message")
	}
	h.backend.deferCommandResult = true
	h.clickID(h.ui.ids.chatSend)
	cmd, _ := findShellCommand(h.backend.commandLog(), domain.SendChatDraft)
	if !slices.Equal(cmd.DraftParts, want) || cmd.OnResult == nil || !h.ui.chatDraftPending() {
		t.Fatalf("wrong send sequence: %+v", cmd)
	}
	cmd.OnResult(&domain.ChatDraftSendError{Accepted: 1, Cause: errors.New("transfer unavailable")})
	h.ui.onWake()
	if remaining := h.ui.mixedDraft("conv-alice"); remaining == nil || !slices.Equal(remaining.parts(), want[1:]) {
		t.Fatalf("failed batch did not retain just the unsent suffix: %+v", remaining)
	}
}

func TestMixedChatDraftPersistsPerConversationAndRemovesFile(t *testing.T) {
	state := shellTestState(t)
	path := filepath.Join(t.TempDir(), "report.pdf")
	for index := range state.Conversations {
		if state.Conversations[index].ID == "conv-alice" {
			state.Conversations[index].Draft = "后文"
			state.Conversations[index].DraftParts = []domain.ChatDraftPart{{Path: path}, {Text: "后文"}}
		}
	}
	h := newShellTestHarness(t, state)
	h.ui.selectConversation("conv-alice")
	h.settle()
	draft := h.ui.mixedDraft("conv-alice")
	if draft == nil || draft.files[0].file.SourcePath != path {
		t.Fatal("persisted file was not restored")
	}
	h.ui.selectConversation("conv-bob")
	h.settle()
	if h.ui.mixedDraft("conv-bob") != nil {
		t.Fatal("draft leaked to the other conversation")
	}
	h.ui.selectConversation("conv-alice")
	h.settle()
	h.clickID(draft.files[0].id)
	h.settle()
	if err := h.driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatal(err)
	}
	if h.ui.mixedDraft("conv-alice") != nil || h.ui.chatEditor.String() != "后文" {
		t.Fatal("Backspace did not return the conversation to its remaining text")
	}
}

func TestDraftAttachmentShowsSizeAndRemovesWithItsButton(t *testing.T) {
	state := shellTestState(t)
	directory := t.TempDir()
	first, second := filepath.Join(directory, "report.pdf"), filepath.Join(directory, "notes.txt")
	if err := os.WriteFile(first, make([]byte, 3*1024), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(second, []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	for index := range state.Conversations {
		if state.Conversations[index].ID == "conv-alice" {
			state.Conversations[index].Draft = "前文后文"
			state.Conversations[index].DraftParts = []domain.ChatDraftPart{{Text: "前文"}, {Path: first}, {Path: second}, {Text: "后文"}}
		}
	}
	h := newShellTestHarness(t, state)
	h.ui.selectConversation("conv-alice")
	h.settle()
	draft := h.ui.mixedDraft("conv-alice")
	if draft == nil || len(draft.files) != 2 {
		t.Fatal("the draft attachments were not restored")
	}
	if !h.hasText("3.0 KB") || !h.hasText("2 B") {
		t.Fatal("ordinary draft files do not show their size")
	}
	if h.hasHit(draft.files[0].remove) {
		t.Fatal("the remove button shows before the attachment is hovered or selected")
	}
	h.clickID(draft.files[0].id)
	h.settle()
	remove := draft.files[0].remove
	hit, ok := h.findHit(remove)
	if !ok || hit.Role != gfx.RoleButton {
		t.Fatalf("selected attachment remove button = %+v, %v", hit, ok)
	}
	h.clickID(remove)
	h.settle()
	draft = h.ui.mixedDraft("conv-alice")
	if draft == nil || len(draft.files) != 1 || draft.files[0].file.SourcePath != second {
		t.Fatal("the remove button did not remove only its attachment")
	}
	parts := draft.parts()
	if len(parts) != 3 || parts[0].Text != "前文" || parts[1].Path != second || parts[2].Text != "后文" {
		t.Fatalf("draft parts after removal = %+v", parts)
	}
	h.clickID(draft.files[0].id)
	h.settle()
	h.clickID(draft.files[0].remove)
	h.settle()
	if h.ui.mixedDraft("conv-alice") != nil || h.ui.chatEditor.String() != "前文后文" {
		t.Fatalf("removing the last attachment left %q", h.ui.chatEditor.String())
	}
}

func TestMixedChatDraftPastesClipboardFilesInsteadOfFilename(t *testing.T) {
	h := newShellTestHarness(t, shellTestState(t))
	h.ui.selectConversation("conv-alice")
	h.settle()
	dir := t.TempDir()
	paths := []string{filepath.Join(dir, "一.pdf"), filepath.Join(dir, "二.txt")}
	h.driver.SetClipboardFiles(paths)
	h.clickID(h.ui.ids.chatEditorField)
	if _, err := h.driver.Shortcut('v'); err != nil {
		t.Fatal(err)
	}
	h.settle()
	draft := h.ui.mixedDraft("conv-alice")
	want := []domain.ChatDraftPart{{Path: paths[0]}, {Path: paths[1]}}
	if draft == nil || !slices.Equal(draft.parts(), want) {
		t.Fatalf("clipboard filenames replaced the actual attachments: %+v", draft)
	}
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	cmd, _ := findShellCommand(h.backend.commandLog(), domain.SendChatDraft)
	if !slices.Equal(cmd.DraftParts, want) {
		t.Fatalf("Enter did not submit the pasted files in order: %+v", cmd)
	}
}

func TestMixedChatDraftScrollsToCaretAfterManyAttachments(t *testing.T) {
	h := newShellTestHarness(t, shellTestState(t))
	h.ui.selectConversation("conv-alice")
	path := writeExtraTestPNG(t, "attachments.png")
	h.ui.stageChatFiles(slices.Repeat([]string{path}, 30))
	h.settle()

	id := h.ui.activeChatFieldID()
	hit, ok := h.findHit(id)
	if !ok || h.snapshot().Focused != id || hit.Bounds.Bottom() > h.ui.draftScroll.Rect().Bottom()+1 {
		t.Fatalf("caret is hidden after paste: editor=%+v focus=%+v bounds=%+v", id, h.snapshot().Focused, hit.Bounds)
	}
	if err := h.driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if got := len(h.ui.mixedDraft("conv-alice").files); got != 29 {
		t.Fatalf("Backspace left %d attachments, want 29", got)
	}
}

func TestMixedChatDraftDoesNotSaveUnchangedDraftFromAnotherWindow(t *testing.T) {
	state := shellTestState(t)
	path := filepath.Join(t.TempDir(), "report.pdf")
	for index := range state.Conversations {
		if state.Conversations[index].ID == "conv-alice" {
			state.Conversations[index].DraftParts = []domain.ChatDraftPart{{Path: path}}
		}
	}
	h := newShellTestHarness(t, state)
	h.ui.selectConversation("conv-alice")
	h.settle()

	before := len(h.backend.commandLog())
	h.ui.saveCurrentDraft()
	if hasCommandKind(h.backend.commandLog()[before:], domain.SaveDraft) {
		t.Fatal("an untouched draft was written back from a second window")
	}
	h.backend.deferCommandResult = true
	h.clickID(h.ui.ids.chatSend)
	command, _ := findShellCommand(h.backend.commandLog(), domain.SendChatDraft)
	command.OnResult(nil)
	h.ui.onWake()
	if h.ui.mixedDraft("conv-alice") != nil {
		t.Fatal("sent draft is still visible")
	}
	if hasCommandKind(h.backend.commandLog()[before:], domain.SaveDraft) {
		t.Fatal("send completion overwrote the persisted draft")
	}
}

func TestMixedChatDraftKeepsAttachmentsCloseToEachOtherAndText(t *testing.T) {
	h := newShellTestHarness(t, shellTestState(t))
	h.ui.selectConversation("conv-alice")
	dir := t.TempDir()
	h.ui.stageChatFiles([]string{filepath.Join(dir, "a.pdf"), filepath.Join(dir, "b.pdf")})
	h.ui.insertChatText("后文")
	h.settle()

	draft := h.ui.mixedDraft("conv-alice")
	first, firstOK := h.findHit(draft.files[0].id)
	second, secondOK := h.findHit(draft.files[1].id)
	editor, editorOK := h.findHit(draft.texts[2].id)
	if !firstOK || !secondOK || !editorOK {
		t.Fatal("attachments and following text must remain reachable")
	}
	if gap := second.Bounds.X - first.Bounds.Right(); gap < 0 || gap > 12 {
		t.Fatalf("gap between adjacent files = %v, want 0 to 12", gap)
	}
	if gap := editor.Bounds.X - second.Bounds.Right(); gap < 0 || gap > 6 {
		t.Fatalf("gap between file and following text = %v, want 0 to 6", gap)
	}
	if first.Bounds.Width >= 100 || second.Bounds.Width >= 100 {
		t.Fatalf("compact file labels should size to their text: %v, %v", first.Bounds, second.Bounds)
	}
}

func TestLinuxComposerContextMenuPastesFilesAndImages(t *testing.T) {
	backend := newShellTestBackend(shellTestState(t))
	shell := New(backend)
	t.Cleanup(shell.Close)
	config := shell.Config()
	config.Width, config.Height = 1440, 960
	// Clearing Config.TextMenu simulates Linux (NativeTextMenu() == false) so
	// GoIM renders its non-native composer context menu.
	config.TextMenu = nil
	driver, err := app.NewDriver(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	h := &shellTestHarness{t: t, ui: shell, backend: backend, driver: driver}
	h.ui.selectConversation("conv-alice")
	h.settle()

	cache := t.TempDir()
	h.ui.clipboardCacheDir = func() (string, error) { return cache, nil }
	image, err := os.ReadFile(writeExtraTestPNG(t, "linux-menu.png"))
	if err != nil {
		t.Fatal(err)
	}

	clickContextPaste := func(target gfx.ID) {
		t.Helper()
		hit, ok := h.findHit(target)
		if !ok {
			t.Fatalf("composer target %v not found", target)
		}
		cx, cy := hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2
		if err := h.driver.Press(cx, cy, gfx.PointerButtonSecondary); err != nil {
			t.Fatal(err)
		}
		if err := h.driver.Release(cx, cy, gfx.PointerButtonSecondary); err != nil {
			t.Fatal(err)
		}
		h.settle()
		var pasteHit gfx.Hit
		found := false
		for _, candidate := range h.snapshot().Hits {
			if candidate.Label == "粘贴" {
				pasteHit = candidate
				found = true
				break
			}
		}
		if !found {
			t.Fatal("non-native composer context menu did not open with localized 粘贴 item")
		}
		if err := h.driver.Click(pasteHit.Bounds.X+pasteHit.Bounds.Width/2, pasteHit.Bounds.Y+pasteHit.Bounds.Height/2); err != nil {
			t.Fatal(err)
		}
		h.settle()
	}

	// 1. Right-click Paste in plain composer stages clipboard files.
	filePath := filepath.Join(t.TempDir(), "notes.pdf")
	h.driver.SetClipboardFiles([]string{filePath})
	clickContextPaste(h.ui.ids.chatEditorField)
	draft := h.ui.mixedDraft("conv-alice")
	if draft == nil || len(draft.files) != 1 || draft.files[0].file.SourcePath != filePath {
		t.Fatalf("right-click Paste did not stage clipboard file: %+v", draft)
	}

	// 2. Right-click Paste in mixed composer stages clipboard image.
	if err := h.driver.SetClipboardImage(image); err != nil {
		t.Fatal(err)
	}
	clickContextPaste(draft.texts[draft.active].id)
	draft = h.ui.mixedDraft("conv-alice")
	if draft == nil || len(draft.files) != 2 {
		t.Fatalf("right-click Paste in mixed composer did not stage clipboard image: %+v", draft)
	}
}
