package desktop

import (
	"bytes"
	"github.com/vivaui/viva/gfx"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"goim/internal/domain"
)

func TestMessageMenuCopyRecallDeleteAndSave(t *testing.T) {
	state := shellTestState(t)
	data := []byte("original attachment")
	source := filepath.Join(t.TempDir(), "设计素材.zip")
	if err := os.WriteFile(source, data, 0600); err != nil {
		t.Fatal(err)
	}
	state.Files[0].SourcePath = source
	state.Notice = "已保存"
	h := newShellTestHarness(t, state)
	h.waitFor(func() bool { return h.ui.fileAvailable["file-1"] })
	if h.ui.toasts[0].id.IsZero() || !h.hasText("已保存") {
		t.Fatal("generic saved notice did not use the transient toast surface")
	}
	right := func(id gfx.ID) {
		t.Helper()
		hit, ok := h.findHit(id)
		if !ok {
			t.Fatalf("missing message hit %v", id)
		}
		if err := h.driver.ClickButton(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2, gfx.PointerButtonSecondary); err != nil {
			t.Fatal(err)
		}
		if h.ui.shellMenu.kind != shellMenuMessage {
			t.Fatal("right-click did not open the message menu")
		}
	}
	right(h.ui.messageIDs["message-1"])
	if h.hasHit(h.ui.ids.messageMenuRecall) {
		t.Fatal("recall exposed for another sender")
	}
	h.clickID(h.ui.ids.messageMenuCopy)
	if got := h.driver.Clipboard(); got != state.Messages[0].Text {
		t.Fatalf("copied %q", got)
	}
	right(h.ui.messageIDs["message-2"])
	h.clickID(h.ui.ids.messageMenuRecall)
	if cmd := h.lastCommand(); cmd.Kind != domain.RecallMessage || cmd.MessageID != "message-2" {
		t.Fatalf("recall command = %+v", cmd)
	}
	right(h.ui.messageIDs["message-1"])
	h.clickID(h.ui.ids.messageMenuDelete)
	h.clickID(h.ui.ids.confirmRun)
	if cmd := h.lastCommand(); cmd.Kind != domain.DeleteMessage || cmd.MessageID != "message-1" {
		t.Fatalf("delete command = %+v", cmd)
	}

	right(h.ui.fileButtonIDs["file-1"])
	destination := filepath.Join(t.TempDir(), "saved.zip")
	if err := h.driver.QueueSaveFile(destination, nil); err != nil {
		t.Fatal(err)
	}
	h.clickID(h.ui.ids.messageMenuSave)
	h.waitFor(func() bool { saved, err := os.ReadFile(destination); return err == nil && bytes.Equal(saved, data) })
}

func TestPendingAndCompletedFileSaveAsFromContextMenuAndDrawer(t *testing.T) {
	// 1. Incoming pending receive file (waiting & offered):
	//    - Right-clicking directly on the "接收文件" button opens the message context menu
	//      with an enabled "另存为…" item that submits AcceptTransfer with the chosen path.
	//    - Opening the right-side File Details drawer also exposes "另存为" and submits AcceptTransfer.
	state := shellTestState(t)
	state.Settings.ColorScheme = "cobalt"
	state.Files[0].SenderID = "alice"
	state.Files[0].SourcePath = ""
	state.Files[0].Name = "季度汇总表.xlsx"
	state.Messages[2].SenderID = "alice"
	state.Messages[2].Text = "季度汇总表.xlsx"
	state.Transfers = []domain.Transfer{{
		ID:             "tr-pending",
		FileID:         "file-1",
		ConversationID: "group:group-1",
		PeerID:         "alice",
		Direction:      "receive",
		Status:         "waiting",
		Name:           "季度汇总表.xlsx",
		Size:           state.Files[0].Size,
	}}

	h := newShellTestHarnessAtSize(t, state, 1280, 820)
	h.settle()

	acceptHit, ok := h.findHit(h.ui.fileAcceptIDs["tr-pending"])
	if !ok {
		t.Fatal("missing accept button on pending incoming file card")
	}
	if err := h.driver.ClickButton(acceptHit.Bounds.X+acceptHit.Bounds.Width/2, acceptHit.Bounds.Y+acceptHit.Bounds.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if h.ui.shellMenu.kind != shellMenuMessage {
		t.Fatal("right-clicking the accept button did not open the message context menu")
	}
	menuDest := filepath.Join(t.TempDir(), "custom-from-menu.xlsx")
	if err := h.driver.QueueSaveFile(menuDest, nil); err != nil {
		t.Fatal(err)
	}
	h.clickID(h.ui.ids.messageMenuSave)
	h.waitFor(func() bool {
		cmd := h.lastCommand()
		return cmd.Kind == domain.AcceptTransfer && cmd.TransferID == "tr-pending" && len(cmd.Paths) == 1 && cmd.Paths[0] == menuDest
	})

	// Open the right-side File Details drawer and trigger "另存为" for the pending receive transfer.
	h.clickID(h.ui.fileButtonIDs["file-1"])
	h.settle()
	if !h.hasText("文件详情") || !h.hasHit(h.ui.fileSaveIDs["tr-pending"]) {
		t.Fatal("pending file detail drawer missing Save As button")
	}
	drawerDest := filepath.Join(t.TempDir(), "custom-from-drawer.xlsx")
	if err := h.driver.QueueSaveFile(drawerDest, nil); err != nil {
		t.Fatal(err)
	}
	h.clickID(h.ui.fileSaveIDs["tr-pending"])
	h.waitFor(func() bool {
		cmd := h.lastCommand()
		return cmd.Kind == domain.AcceptTransfer && cmd.TransferID == "tr-pending" && len(cmd.Paths) == 1 && cmd.Paths[0] == drawerDest
	})
	requireShellLayout(t, h.snapshot())

	// 2. Completed / local file in right-side File Details drawer also exposes "另存为"
	//    and copies both regular files and directories cleanly.
	localFile := filepath.Join(t.TempDir(), "交付报告.pdf")
	payload := []byte("%PDF-1.4 sample")
	if err := os.WriteFile(localFile, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	completedState := shellTestState(t)
	completedState.Settings.ColorScheme = "cobalt"
	completedState.Files[0].SenderID = "alice"
	completedState.Files[0].Name = "交付报告.pdf"
	completedState.Files[0].SourcePath = localFile
	completedState.Messages[2].SenderID = "alice"
	completedState.Messages[2].Text = "交付报告.pdf"
	completedState.Transfers = []domain.Transfer{{
		ID:             "tr-done",
		FileID:         "file-1",
		ConversationID: "group:group-1",
		PeerID:         "alice",
		Direction:      "receive",
		Status:         "completed",
		Name:           "交付报告.pdf",
		Size:           int64(len(payload)),
		Done:           int64(len(payload)),
		Path:           localFile,
	}}
	hc := newShellTestHarnessAtSize(t, completedState, 1280, 820)
	hc.waitFor(func() bool { return hc.ui.fileAvailable["file-1"] })
	hc.clickID(hc.ui.fileButtonIDs["file-1"])
	hc.settle()
	if !hc.hasHit(hc.ui.ids.fileSave) {
		t.Fatal("completed file detail drawer missing Save As button")
	}
	localSaveDest := filepath.Join(t.TempDir(), "saved-copy.pdf")
	if err := hc.driver.QueueSaveFile(localSaveDest, nil); err != nil {
		t.Fatal(err)
	}
	hc.clickID(hc.ui.ids.fileSave)
	hc.waitFor(func() bool {
		got, err := os.ReadFile(localSaveDest)
		return err == nil && bytes.Equal(got, payload)
	})
	requireShellLayout(t, hc.snapshot())

	// 3. Directory recursive Save As safety checks.
	srcDir := filepath.Join(t.TempDir(), "项目资料")
	if err := os.MkdirAll(filepath.Join(srcDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "sub", "note.txt"), []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := copySavedDirectory(srcDir, filepath.Join(srcDir, "nested")); err == nil {
		t.Fatal("expected copySavedDirectory into child path to fail")
	}
	if err := copySavedDirectory(srcDir, filepath.Join(strings.ToUpper(srcDir), "nested")); err == nil {
		t.Fatal("expected copySavedDirectory into case-variant child path to fail")
	}
	if err := copySavedDirectory(srcDir, srcDir); err != nil {
		t.Fatalf("copySavedDirectory onto self should be a no-op, got %v", err)
	}
	dstDir := filepath.Join(t.TempDir(), "项目资料")
	if err := copySavedDirectory(srcDir, dstDir); err != nil {
		t.Fatalf("copySavedDirectory failed: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(dstDir, "sub", "note.txt")); err != nil || string(got) != "hello" {
		t.Fatalf("copied directory content mismatch: %q, err=%v", string(got), err)
	}

	// 4. Safe filename / DefaultExtension sanitization for cross-platform SaveFile dialogs.
	for _, tc := range []struct {
		name string
		want string
	}{
		{"report.pdf", "pdf"},
		{"archive.tar.gz", "gz"},
		{"archive.v2[final]", ""},
		{"data.a;b", ""},
		{".gitignore", ""},
		{"Makefile", ""},
	} {
		if got := saveDefaultExtension(tc.name); got != tc.want {
			t.Fatalf("saveDefaultExtension(%q) = %q, want %q", tc.name, got, tc.want)
		}
	}
	if got := safeSaveBaseName("..", "/tmp/fallback.txt"); got != "fallback.txt" {
		t.Fatalf("safeSaveBaseName traversal fallback = %q, want fallback.txt", got)
	}

	// 5. Desktop recall menu allows recalling in native NWT groups with online folded GoIM members.
	nwtGroupState := shellTestState(t)
	nwtGroupState.Peers[0].Online = true
	nwtGroupState.Peers[0].Transport = domain.TransportGoIM
	nwtGroupState.Groups[0].Transport = domain.TransportNeiwangtong
	nwtGroupState.Groups[0].Members = []string{nwtGroupState.Self.ID, nwtGroupState.Peers[0].ID}
	hn := newShellTestHarness(t, nwtGroupState)
	msg := domain.Message{ID: "m-nwt", ConversationID: nwtGroupState.Conversations[0].ID, SenderID: nwtGroupState.Self.ID, Kind: "text", Text: "hi", Status: "sent", CreatedAt: time.Now()}
	if !hn.ui.canRecallMessage(nwtGroupState.Conversations[0], domain.Peer{}, msg) {
		t.Fatal("canRecallMessage rejected native NWT group with online folded GoIM member")
	}

	if shotDir := os.Getenv("GOIM_SAVE_AS_QA_SCREENSHOTS"); shotDir != "" {
		if err := os.MkdirAll(shotDir, 0o755); err != nil {
			t.Fatal(err)
		}
		// Shot 1: Right-click context menu on pending receive file ("另存为…")
		shell1, session1 := openShellQA(t, state, 1280, 780)
		shellQARightClick(t, session1, shell1.fileAcceptIDs["tr-pending"])
		shellQAShot(t, session1, shotDir, "01-context-menu-save-as.png")

		// Shot 2: Right-side File Details drawer for pending receive file ("接收文件" + "另存为" + "拒绝")
		shell2, session2 := openShellQA(t, state, 1280, 780)
		shellQAClick(t, session2, shell2.fileButtonIDs["file-1"])
		shellQAShot(t, session2, shotDir, "02-drawer-pending-save-as.png")

		// Shot 3: Right-side File Details drawer for completed file ("打开文件" + "打开文件夹" + "另存为")
		shell3, session3 := openShellQA(t, completedState, 1280, 860)
		shellQAClick(t, session3, shell3.fileButtonIDs["file-1"])
		shellQAShot(t, session3, shotDir, "03-drawer-completed-save-as.png")
	}
}
