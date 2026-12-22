package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
	"goim/internal/i18n"
)

// Each attachment sits between two native editing fields. Empty fields keep
// both sides of adjacent attachments reachable with the keyboard.
type mixedChatDraft struct {
	texts    []*draftText
	files    []draftFile
	active   int
	selected *draftSelection
	preedit  *draftText
	saved    []domain.ChatDraftPart
}

type draftText struct {
	id     gfx.ID
	editor *text.Editor
	field  ui.Field

	measuredText string
	measuredSize float32
	textWidth    float32
	lineCount    int
}

type draftFile struct {
	id     gfx.ID
	remove gfx.ID
	file   domain.File
	// size is the attachment's size label, read once when it was attached;
	// empty for folders and files that could not be read.
	size string
}

type pendingMixedChatDraft struct {
	parts   []domain.ChatDraftPart
	quoteID string
	done    <-chan error
}

func (u *UI) newDraftText(value string) *draftText {
	u.chatDraftSequence++
	segment := &draftText{
		id:     u.tree.ID(u.ids.chat, "draft-text-"+strconv.FormatUint(u.chatDraftSequence, 10)),
		editor: text.NewEditor(value),
	}
	segment.field.Bind(segment.editor)
	return segment
}

func (u *UI) newDraftFile(path string) draftFile {
	u.chatDraftSequence++
	key := "draft-file-" + strconv.FormatUint(u.chatDraftSequence, 10)
	attachment := draftFile{
		id:     u.tree.ID(u.ids.chat, key),
		remove: u.tree.ID(u.ids.chat, key+"-remove"),
		file:   domain.File{ID: key, Name: filepath.Base(path), SourcePath: path},
	}
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
		attachment.file.Size = info.Size()
		attachment.size = formatBytes(info.Size())
	}
	return attachment
}

func (u *UI) mixedDraft(id string) *mixedChatDraft { return u.chatDrafts[id] }

func (u *UI) chatDraftPending() bool {
	_, waiting := u.pendingChatDrafts[u.selected]
	return waiting
}

func (u *UI) canStageChatFiles() bool {
	return u.selected != "" && !u.chatDraftPending() &&
		u.chatReadOnlyReason(u.state.Conversation(u.selected)) == ""
}

func (u *UI) stageChatFiles(paths []string) {
	if len(paths) == 0 || !u.canStageChatFiles() || u.chatEditor == nil {
		return
	}
	if _, composing := u.chatEditor.Composition(); composing {
		return
	}
	if draft := u.mixedDraft(u.selected); draft != nil && draft.preedit != nil {
		return
	}
	defer u.beginDraftEdit()()
	u.replaceDraftSelection("")
	draft := u.mixedDraft(u.selected)
	selection := u.chatEditor.Selection()
	if draft == nil {
		draft = &mixedChatDraft{texts: []*draftText{u.newDraftText(u.chatEditor.String())}}
		u.chatDrafts[u.selected] = draft
	}
	if draft.active < 0 || draft.active >= len(draft.texts) {
		draft.active = len(draft.texts) - 1
	}
	current := draft.texts[draft.active]
	runes := []rune(current.editor.String())
	start := min(max(selection.Start, 0), len(runes))
	end := min(max(selection.End, start), len(runes))
	left, right := string(runes[:start]), string(runes[end:])
	current.editor.SetSelection(text.Range{Start: 0, End: current.editor.RuneCount()})
	current.editor.Insert(left)
	current.editor.MoveTo(current.editor.RuneCount(), false)
	current.editor.ClearHistory()

	files := make([]draftFile, 0, len(paths))
	next := make([]*draftText, 0, len(paths))
	for _, path := range paths {
		files = append(files, u.newDraftFile(path))
		next = append(next, u.newDraftText(""))
	}
	last := next[len(next)-1].editor
	last.Insert(right)
	last.MoveTo(0, false)
	last.ClearHistory()
	index := draft.active
	draft.files = slices.Insert(draft.files, index, files...)
	draft.texts = slices.Insert(draft.texts, index+1, next...)
	u.selectDraftText(draft, index+len(files))
	u.persistDraft(u.selected, "")
}

func (u *UI) selectDraftText(draft *mixedChatDraft, index int) {
	u.clearDraftSelection(draft)
	draft.active = index
	u.chatEditor = draft.texts[index].editor
	u.closeMention()
	u.emojiOpen = false
	u.focusChat = true
	u.invalidator.Invalidate()
}

func (u *UI) activeChatField() *ui.Field {
	if draft := u.mixedDraft(u.selected); draft != nil {
		return &draft.texts[draft.active].field
	}
	return &u.chatEditorField
}

func (u *UI) activeChatFieldID() gfx.ID {
	if draft := u.mixedDraft(u.selected); draft != nil {
		if index := draft.selectedFile(); index >= 0 {
			return draft.files[index].id
		}
		return draft.texts[draft.active].id
	}
	return u.ids.chatEditorField
}

func (u *UI) matchDraftEditor(editor *text.Editor) bool {
	draft := u.mixedDraft(u.selected)
	if draft == nil {
		return editor == u.chatEditor
	}
	for index, segment := range draft.texts {
		if segment.editor == editor {
			if u.chatEditor != editor {
				u.closeMention()
				u.clearDraftSelection(draft)
			}
			draft.active, u.chatEditor = index, editor
			return true
		}
	}
	return false
}

func (u *UI) draftBoundaryCommand(command app.TextCommand) bool {
	draft := u.mixedDraft(u.selected)
	if draft == nil || u.chatDraftPending() {
		return false
	}
	if u.draftSelectionCommand(command) {
		return true
	}
	selection := u.chatEditor.Selection()
	if selection.Start != selection.End {
		return false
	}
	if _, composing := u.chatEditor.Composition(); composing {
		return false
	}
	index, caret := draft.active, selection.Start
	switch {
	case caret == 0 && index > 0 && command == app.TextDeleteBackward:
		u.removeDraftFile(draft, index-1)
	case caret == u.chatEditor.RuneCount() && index < len(draft.files) && command == app.TextDeleteForward:
		u.removeDraftFile(draft, index)
	case caret == 0 && index > 0 && command == app.TextMoveLeft:
		u.selectDraftFile(draft, index-1)
	case caret == u.chatEditor.RuneCount() && index < len(draft.files) && command == app.TextMoveRight:
		u.selectDraftFile(draft, index)
	default:
		return false
	}
	return true
}

func (u *UI) removeDraftFile(draft *mixedChatDraft, index int) {
	defer u.beginDraftEdit()()
	left, right := draft.texts[index].editor, draft.texts[index+1].editor
	caret := left.RuneCount()
	left.MoveTo(caret, false)
	left.Insert(right.String())
	left.MoveTo(caret, false)
	left.ClearHistory()
	draft.files = slices.Delete(draft.files, index, index+1)
	draft.texts = slices.Delete(draft.texts, index+1, index+2)
	if len(draft.files) == 0 {
		delete(u.chatDrafts, u.selected)
		delete(u.draftSaved, u.selected)
		u.chatEditor = u.chatPlainEditor
		u.setChatEditorText(left.String())
		u.chatEditor.MoveTo(caret, false)
		u.focusChat = true
		u.syncChatInput(true)
		u.persistDraft(u.selected, left.String())
		return
	}
	u.selectDraftText(draft, index)
	u.persistDraft(u.selected, "")
}

func (draft *mixedChatDraft) parts() []domain.ChatDraftPart {
	parts := make([]domain.ChatDraftPart, 0, 2*len(draft.files)+1)
	for index, segment := range draft.texts {
		if value := segment.editor.CommittedString(); value != "" {
			parts = append(parts, domain.ChatDraftPart{Text: value})
		}
		if index < len(draft.files) {
			parts = append(parts, domain.ChatDraftPart{Path: draft.files[index].file.SourcePath})
		}
	}
	return parts
}

func (u *UI) restoreMixedDraft(id string, parts []domain.ChatDraftPart) *mixedChatDraft {
	draft := &mixedChatDraft{saved: parts}
	var value strings.Builder
	for _, part := range parts {
		if part.Path == "" {
			value.WriteString(part.Text)
			continue
		}
		draft.texts = append(draft.texts, u.newDraftText(value.String()))
		value.Reset()
		draft.files = append(draft.files, u.newDraftFile(part.Path))
	}
	if len(draft.files) == 0 {
		return nil
	}
	draft.texts = append(draft.texts, u.newDraftText(value.String()))
	draft.active = len(draft.texts) - 1
	u.chatDrafts[id] = draft
	return draft
}

func (u *UI) sendMixedChatDraft(draft *mixedChatDraft) {
	if u.backend == nil || u.chatDraftPending() {
		return
	}
	if _, waiting := u.pendingTexts[u.selected]; waiting {
		return
	}
	id := u.selected
	parts := draft.parts()
	u.persistDraft(id, "")
	done := make(chan error, 1)
	quoteID := u.replyTargets[id]
	u.pendingChatDrafts[id] = pendingMixedChatDraft{parts: parts, quoteID: quoteID, done: done}
	u.closeMention()
	u.emojiOpen = false
	u.submit(domain.Command{
		Kind: domain.SendChatDraft, ConversationID: id, DraftParts: parts, QuoteMessageID: quoteID,
		OnResult: func(err error) {
			done <- err
			u.invalidator.Invalidate()
		},
	})
	u.finishMixedChatSubmissions()
}

func (u *UI) finishMixedChatSubmissions() {
	for id, pending := range u.pendingChatDrafts {
		select {
		case err := <-pending.done:
			delete(u.pendingChatDrafts, id)
			accepted := len(pending.parts)
			if err != nil {
				var failure *domain.ChatDraftSendError
				accepted = 0
				if errors.As(err, &failure) {
					accepted = min(max(failure.Accepted, 0), len(pending.parts))
				}
				u.showToast(i18n.T("发送失败"), i18n.Message(err.Error()), components.ToastError)
			}
			if accepted == 0 {
				if id == u.selected {
					u.focusChat = true
				}
				continue
			}
			if pending.quoteID != "" && u.replyTargets[id] == pending.quoteID {
				quoteConsumed := false
				for _, sent := range pending.parts[:accepted] {
					if sent.Path == "" && strings.TrimSpace(sent.Text) != "" {
						quoteConsumed = true
						break
					}
				}
				if quoteConsumed {
					u.clearReplyTarget(id)
				}
			}
			remaining := pending.parts[accepted:]
			delete(u.draftHistory, id)
			delete(u.chatDrafts, id)
			u.drafts[id] = domain.ChatDraftText(remaining)
			u.draftSaved[id] = u.drafts[id]
			u.restoreMixedDraft(id, remaining)
			if id == u.selected {
				u.loadDraft(id)
				u.focusChat = true
				u.chatScrollToEnd = true
			}
		default:
		}
	}
}

func (u *UI) drawMixedChatComposer(draft *mixedChatDraft) {
	u.mentionEditor = ui.Box{}
	ui.Part("draft-scroll")
	u.draftScroll = ui.Scroll().FillWidth().Grow(1).Basis(0).MinHeight(chatEditorMinHeight).Scrollbars().Children(func() {
		ui.Part("draft-flow")
		ui.Flow().FillWidth().Items(ui.End).
			PadSides(6, chatContentInset, 6, chatContentInset).Gap(0).LineGap(5).Children(func() {
			width := max(float32(40), u.lastChat.Width-2*chatContentInset-16)
			size := textSize(u.chatText(14))
			for index, segment := range draft.texts {
				fieldWidth, fieldHeight := segment.dimensions(ui.Canvas(), size, width)
				if segment.editor.RuneCount() == 0 {
					fieldWidth = 12
					for _, neighbor := range []int{index - 1, index} {
						if neighbor >= 0 && neighbor < len(draft.files) {
							file := draft.files[neighbor].file
							bitmap := u.fileBitmap(file.SourcePath)
							if file.Video() {
								fieldHeight = max(fieldHeight, 82)
							} else if fileIsImage(file) && bitmapReady(bitmap) {
								fieldHeight = max(fieldHeight, max(24, fitDraftBitmap(bitmap, gfx.Rect{Width: 138, Height: 82}).Height))
							} else {
								fieldHeight = max(fieldHeight, u.textExtent(28, 14))
							}
						}
					}
				}
				field := &segment.field
				segmentEditor := segment.editor
				if draft.preedit != nil && index == draft.active && draft.selectedFile() < 0 {
					field = &draft.preedit.field
					segmentEditor = draft.preedit.editor
					fieldWidth, fieldHeight = draft.preedit.dimensions(ui.Canvas(), size, width)
				}
				opts := []ui.Option{ui.WithID(segment.id)}
				if !ui.Canvas().NativeTextMenu() {
					opts = append(opts, ui.WithoutEditMenu())
				}
				editor := ui.TextArea(field, i18n.T("消息输入框"), "", opts...).
					Width(fieldWidth).Height(fieldHeight).MinHeight(fieldHeight).PadSides(2, 1, 2, 1).
					Background(ui.Color{}).Border(0, ui.Color{}).Shadow(gfx.ShadowNone).Disabled(u.chatDraftPending())
				if !ui.Canvas().NativeTextMenu() {
					ui.Part("draft-edit-" + strconv.Itoa(index))
					u.attachComposerEditMenu(editor, segment.id, segmentEditor, u.chatDraftPending())
				}
				if index == draft.active && draft.selectedFile() < 0 {
					u.mentionEditor = editor
				}
				if index < len(draft.files) {
					u.drawDraftFile(draft.files[index], index+1)
				}
			}
		})
	})
}

func (u *UI) revealDraftEditorAfterThumbnailChange(path string) {
	draft := u.mixedDraft(u.selected)
	if draft == nil || u.focusedID != draft.texts[draft.active].id {
		return
	}
	for _, attachment := range draft.files {
		if attachment.file.SourcePath == path {
			u.focusChat = true
			return
		}
	}
}

// The active field must enter the scroll viewport before Viva can focus it.
func (u *UI) revealDraftEditor(canvas *gfx.Canvas) bool {
	if u.mixedDraft(u.selected) == nil || !u.draftScroll.Valid() || !u.mentionEditor.Valid() {
		return false
	}
	viewport, editor := u.draftScroll.Rect(), u.mentionEditor.Rect()
	scroll := u.draftScroll.ScrollState()
	offset := scroll.Offset
	switch {
	case editor.Y < viewport.Y:
		offset += editor.Y - viewport.Y
	case editor.Bottom() > viewport.Bottom():
		offset += min(editor.Bottom()-viewport.Bottom(), editor.Y-viewport.Y)
	}
	offset = min(max(offset, 0), scroll.Max())
	if offset >= scroll.Offset-0.5 && offset <= scroll.Offset+0.5 {
		return false
	}
	scroll.ScrollTo(offset)
	canvas.RequestFrame()
	return true
}

func (segment *draftText) dimensions(canvas *gfx.Canvas, size, limit float32) (width, height float32) {
	value := segment.editor.String()
	if segment.measuredText != value || segment.measuredSize != size {
		segment.measuredText, segment.measuredSize = value, size
		segment.lineCount, segment.textWidth = 0, 0
		for line := range strings.SplitSeq(value, "\n") {
			segment.lineCount++
			segment.textWidth = max(segment.textWidth, canvas.TextWidth(line, size))
		}
	}
	width = min(limit, max(6, segment.textWidth+5))
	if segment.lineCount > 1 {
		width = limit
	}
	lines := min(4, max(segment.lineCount, int(segment.textWidth/(width-2))+1))
	return width, 4 + (size+6)*float32(lines)
}

func (u *UI) drawDraftFile(attachment draftFile, right int) {
	draft := u.mixedDraft(u.selected)
	selected := draft.fileSelected(right - 1)
	file := attachment.file
	image := fileIsImage(file)
	bitmap := u.fileBitmap(file.SourcePath)
	label := i18n.T("草稿附件") + " · " + file.Name
	ui.Key(file.ID)
	canvas := ui.Canvas()
	pending := u.chatDraftPending()
	showRemove := !pending && (selected || canvas.Hovered() == attachment.id || canvas.Hovered() == attachment.remove ||
		canvas.FocusVisible() == attachment.remove)
	ui.Stack().Children(func() {
		u.drawDraftFileBox(draft, attachment, right, selected, image, bitmap, label)
		if !showRemove {
			return
		}
		removeLabel := i18n.T("移除附件") + " · " + file.Name
		button := ui.Row().Size(18, 18).Absolute().Right(2).Top(2).Radius(9).Items(ui.Center).Justify(ui.Center).
			Background(u.theme.Foreground.WithAlpha(.62)).Hover(ui.Look{}.Background(u.theme.Danger)).
			HitWith(attachment.remove, removeLabel, gfx.HitOptions{Role: gfx.RoleButton, Hint: i18n.T("移除附件"), SkipFocus: true}).
			Children(func() { ui.Icon(X).Size(11, 11).Color(u.theme.Background) })
		if button.Clicked() {
			id := attachment.id
			conversation := u.selected
			canvas.AfterPaint(func() { u.removeDraftAttachment(conversation, id) })
		}
	})
}

// removeDraftAttachment removes the attachment with id from the conversation's
// draft. It runs after paint, so it looks the attachment up again in case the
// draft changed in between.
func (u *UI) removeDraftAttachment(conversation string, id gfx.ID) {
	draft := u.mixedDraft(conversation)
	if draft == nil || conversation != u.selected || u.chatDraftPending() {
		return
	}
	for index := range draft.files {
		if draft.files[index].id == id {
			u.removeDraftFile(draft, index)
			u.invalidator.Invalidate()
			return
		}
	}
}

func (u *UI) drawDraftFileBox(draft *mixedChatDraft, attachment draftFile, right int, selected, image bool, bitmap gfx.Bitmap, label string) {
	file := attachment.file
	box := ui.Row().Height(u.textExtent(28, 14)).MaxWidth(196).Radius(6).Clip().Items(ui.Center).
		Background(u.palette.fileCard).Border(1, u.palette.fileBorder).
		Hover(ui.Look{}.Background(u.palette.selected)).
		Focus(ui.Look{}.Ring(1.5, u.theme.Ring)).
		HitWith(attachment.id, label, gfx.HitOptions{Role: gfx.RoleTextField, Multiline: true, Selected: selected, Disabled: u.chatDraftPending()}).Tooltip(file.Name)
	if selected {
		box.Background(u.palette.selected).Border(2, u.theme.Ring)
	}
	if file.Video() {
		box.Size(138, 82).Children(func() { u.drawVideoPreview(attachment.id, "draft/"+file.ID, file.SourcePath, 138, 82) })
	} else if image && bitmapReady(bitmap) {
		fitted := fitDraftBitmap(bitmap, gfx.Rect{Width: 138, Height: 82})
		box.Size(max(30, fitted.Width), max(24, fitted.Height)).Draw(func(d *ui.DrawContext) {
			rect := d.Rect
			if selected {
				rect.X, rect.Y = rect.X+2, rect.Y+2
				rect.Width, rect.Height = max(1, rect.Width-4), max(1, rect.Height-4)
			}
			d.Canvas.DrawBitmap(bitmap, fitDraftBitmap(bitmap, rect))
		})
	} else {
		box.PadX(5).Gap(4).Children(func() {
			drawFileIcon(u.theme, fileTypeIcon(file), 18, 13)
			ui.Text(file.Name).MinWidth(0).FontSize(textSize(12)).Ellipsis()
			if attachment.size != "" {
				ui.Text(attachment.size).Shrink(0).FontSize(textSize(11)).Muted()
			}
			ui.Spacer().Width(14).Shrink(0)
		})
	}
	if draft.selectedFile() == right-1 {
		u.mentionEditor = box
	}
	if (box.DoubleClicked() && image) || (box.Clicked() && file.Video()) {
		if file.Video() {
			u.selectDraftFile(draft, right-1)
		} else {
			u.selectDraftText(draft, right)
			draft.texts[right].editor.MoveTo(0, false)
		}
		u.openMediaViewer(imageViewerState{fileID: file.ID, conversationID: u.selected, fromDraft: true, images: []domain.File{file}})
	} else if box.Clicked() {
		u.selectDraftFile(draft, right-1)
	}
}

func fitDraftBitmap(bitmap gfx.Bitmap, rect gfx.Rect) gfx.Rect {
	scale := min(rect.Width/float32(bitmap.Width), rect.Height/float32(bitmap.Height))
	width, height := float32(bitmap.Width)*scale, float32(bitmap.Height)*scale
	return gfx.Rect{X: rect.X + (rect.Width-width)/2, Y: rect.Y + (rect.Height-height)/2, Width: width, Height: height}
}
