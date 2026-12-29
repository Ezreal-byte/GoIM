package desktop

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"goim/internal/domain"
)

func redownloadUIState(dir, transport string) domain.State {
	now := time.Now()
	settings := domain.DefaultSettings(dir)
	settings.LastSection = "messages"
	return domain.State{
		Self:     domain.Peer{ID: "self", Name: "我", Online: true},
		Peers:    []domain.Peer{{ID: "sender", Name: "Alice", Online: true, Transport: transport}},
		Settings: settings, Revision: 1,
		Conversations: []domain.Conversation{{ID: "chat", Kind: "direct", PeerID: "sender", Title: "Alice", UpdatedAt: now}},
		Messages:      []domain.Message{{ID: "file", ConversationID: "chat", SenderID: "sender", Kind: "file", FileID: "file", Text: "项目.txt", CreatedAt: now}},
		Files:         []domain.File{{ID: "file", Name: "项目.txt", Size: 32, SenderID: "sender", ConversationID: "chat", CreatedAt: now}},
		Transfers: []domain.Transfer{{ID: "received", FileID: "file", ConversationID: "chat", PeerID: "sender", Direction: "receive",
			Status: "completed", Name: "项目.txt", Size: 32, Done: 32, Path: filepath.Join(dir, "deleted.txt"), LegacyTransport: transport, UpdatedAt: now}},
	}
}

func TestCompletedChatFileHasRedownloadActionOnlyForGoIM(t *testing.T) {
	for _, transport := range []string{"", domain.TransportNeiwangtong, domain.TransportIPMSG, domain.TransportLocalSend} {
		t.Run("transport="+transport, func(t *testing.T) {
			state := redownloadUIState(t.TempDir(), transport)
			h := newShellTestHarness(t, state)
			h.settle()
			_, shown := h.findHitLabel("重新下载")
			if shown != (transport == "") {
				t.Fatalf("redownload action for %q: %v", transport, shown)
			}
			if shown {
				h.clickLabel("重新下载")
				commands := h.backend.commandLog()
				if len(commands) == 0 || commands[len(commands)-1].Kind != domain.RetryTransfer || commands[len(commands)-1].TransferID != "received" {
					t.Fatalf("wrong repeat-download command: %+v", commands)
				}
				state.Transfers[0].RedownloadPending = true
				state.Revision++
				h.publish(state)
				if _, shown := h.findHitLabel("重新下载"); shown || !h.hasText("接收自 Alice · 正在请求重新下载") {
					t.Fatal("pending download did not replace the repeat action")
				}
			}
			requireShellLayout(t, h.snapshot())
		})
	}
}

func TestChatFileSenderCanStopProvidingDownloads(t *testing.T) {
	state := redownloadUIState(t.TempDir(), "")
	state.Files[0].SenderID, state.Messages[0].SenderID, state.Transfers[0].Direction = "self", "self", "send"
	h := newShellTestHarness(t, state)
	h.settle()
	h.clickID(h.ui.fileButtonIDs["file"])
	h.clickLabel("停止提供下载")
	commands := h.backend.commandLog()
	if len(commands) == 0 || commands[len(commands)-1].Kind != domain.StopFileDownload || commands[len(commands)-1].FileID != "file" {
		t.Fatalf("wrong stop-download command: %+v", commands)
	}
	requireShellLayout(t, h.snapshot())
}

func TestChatFileRedownloadSettingAndTransferAction(t *testing.T) {
	state := redownloadUIState(t.TempDir(), "")
	h := panelTestNewHarness(t, panelModuleSettings, state)
	h.click(h.panels.ids.settingsCategories.At(int(panelSettingsTransfers)))
	h.clickLabelRole("允许接收方重复下载", gfx.RoleSwitch)
	command := h.requireLastCommand()
	if command.Kind != domain.SetSetting || command.Setting != "allow_file_redownload" || command.Bool {
		t.Fatalf("wrong repeat-download setting: %+v", command)
	}
	h.requireLayout()
	h.showModule(panelModuleTransfers)
	h.clickLabelRole(h.panels.transferLabels[panelTransferFinished], gfx.RoleTab)
	h.clickLabelRole("重新下载", gfx.RoleButton)
	command = h.requireLastCommand()
	if command.Kind != domain.RetryTransfer || command.TransferID != "received" {
		t.Fatalf("wrong completed-transfer action: %+v", command)
	}
}

func TestNativeDirectReceiveSettingIsOnByDefault(t *testing.T) {
	state := redownloadUIState(t.TempDir(), "")
	h := panelTestNewHarness(t, panelModuleSettings, state)
	h.click(h.panels.ids.settingsCategories.At(int(panelSettingsTransfers)))
	for _, label := range []string{"允许接收方重复下载", "网页上传需要确认", "自动接收聊天视频", "允许内网通同事直接发送文件"} {
		count := 0
		for _, caption := range h.driver.Snapshot().Texts {
			if caption.Value == label {
				count++
			}
		}
		if _, found := h.findHitLabelRole(label, gfx.RoleSwitch); !found || count != 1 {
			t.Errorf("%q: named switch=%t, visible captions=%d", label, found, count)
		}
	}
	h.clickLabelRole("允许内网通同事直接发送文件", gfx.RoleSwitch)
	command := h.requireLastCommand()
	if command.Kind != domain.SetSetting || command.Setting != "native_direct_receive" || command.Bool {
		t.Fatalf("direct receive switch did not turn off from its default: %+v", command)
	}
}

func TestNativeDirectSendActions(t *testing.T) {
	state := redownloadUIState(t.TempDir(), domain.TransportNeiwangtong)
	state.Files[0].SenderID, state.Messages[0].SenderID = "self", "self"
	transfer := &state.Transfers[0]
	transfer.Direction, transfer.Status, transfer.Done, transfer.Path = "send", "offered", 0, ""
	transfer.RemotePeerID, transfer.RemotePacket, transfer.RemoteFile = "sender", "27", "42"
	harness := newShellTestHarness(t, state)
	harness.settle()
	if _, found := harness.findHitLabel("主动发送"); found {
		t.Fatal("action shown without permission")
	}
	state.Peers[0].NativeDirectReceive = true
	state.Revision++
	harness.publish(state)
	check := func(command domain.Command) {
		t.Helper()
		if command.Kind != domain.RequestDirectSend || command.TransferID != transfer.ID {
			t.Fatalf("wrong action: %+v", command)
		}
	}
	harness.clickLabel("主动发送")
	commands := harness.backend.commandLog()
	if len(commands) == 0 {
		t.Fatal("missing direct send command")
	}
	check(commands[len(commands)-1])
	requireShellLayout(t, harness.snapshot())
	harness.clickID(harness.ui.fileButtonIDs["file"])
	harness.clickLabel("主动发送")
	after := harness.backend.commandLog()
	if len(after) <= len(commands) {
		t.Fatal("file details did not submit a request")
	}
	check(after[len(after)-1])
	panels := panelTestNewHarness(t, panelModuleTransfers, state)
	panels.clickLabelRole("更多传输操作", gfx.RoleButton)
	panels.clickLabelRole("主动发送", gfx.RoleMenuItem)
	check(panels.requireLastCommand())
	panels.requireLayout()
	transfer.Status = "transferring"
	state.Revision++
	harness.publish(state)
	if _, found := harness.findHitLabel("主动发送"); found {
		t.Fatal("action shown after acceptance")
	}
}

func TestRepeatDownloadsCountEachRecipientOnce(t *testing.T) {
	state := redownloadUIState(t.TempDir(), "")
	second := state.Transfers[0]
	second.ID = "received-again"
	state.Transfers = append(state.Transfers, second)
	h := newShellTestHarness(t, state)
	h.settle()
	if !h.hasText("1 人已接收") || h.hasText("2 人已接收") {
		t.Fatal("repeat download was counted as another person")
	}
}

func TestFileDetailDrawerActionButtonAlignment(t *testing.T) {
	dir := t.TempDir()
	localFile := filepath.Join(dir, "nx-soar-doc.zip")
	if err := os.WriteFile(localFile, []byte("archive-content"), 0600); err != nil {
		t.Fatal(err)
	}
	state := redownloadUIState(dir, "")
	state.Settings.ColorScheme = "cobalt"
	state.Files[0].Name = "nx-soar-doc.zip"
	state.Files[0].SenderID = "self"
	state.Files[0].SourcePath = localFile
	state.Messages[0].SenderID = "self"
	state.Messages[0].Text = "nx-soar-doc.zip"
	state.Transfers[0].Direction = "send"
	state.Transfers[0].Status = "cancelled"
	state.Transfers[0].Path = localFile

	h := newShellTestHarnessAtSize(t, state, 1280, 1040)
	h.waitFor(func() bool { return h.ui.fileAvailable["file"] })
	h.settle()
	h.clickID(h.ui.fileButtonIDs["file"])
	h.settle()

	retryHit, ok := h.findHit(h.ui.fileRetryIDs["received"])
	if !ok {
		t.Fatal("missing retry button in file detail drawer")
	}
	openHit, ok := h.findHit(h.ui.ids.fileOpen)
	if !ok {
		t.Fatal("missing open button in file detail drawer")
	}
	revealHit, ok := h.findHit(h.ui.ids.fileReveal)
	if !ok {
		t.Fatal("missing reveal button in file detail drawer")
	}
	stopHit, ok := h.findHit(h.ui.ids.fileStop)
	if !ok {
		t.Fatal("missing stop-download button in file detail drawer")
	}
	if diff := openHit.Bounds.Width - revealHit.Bounds.Width; diff < -1 || diff > 1 {
		t.Fatalf("open/reveal widths not equal: open=%.1f reveal=%.1f", openHit.Bounds.Width, revealHit.Bounds.Width)
	}
	if diff := openHit.Bounds.X - stopHit.Bounds.X; diff < -1 || diff > 1 {
		t.Fatalf("open/stop left edges misaligned: open=%.1f stop=%.1f", openHit.Bounds.X, stopHit.Bounds.X)
	}
	if diff := revealHit.Bounds.Right() - stopHit.Bounds.Right(); diff < -1 || diff > 1 {
		t.Fatalf("reveal/stop right edges misaligned: revealRight=%.1f stopRight=%.1f", revealHit.Bounds.Right(), stopHit.Bounds.Right())
	}
	// Retry button inside transfer card must span the card's inner width (stopHit width minus card padding 28px).
	if retryHit.Bounds.Width < stopHit.Bounds.Width-36 {
		t.Fatalf("retry button should span transfer card width: retry=%.1f stop=%.1f", retryHit.Bounds.Width, stopHit.Bounds.Width)
	}
	requireShellLayout(t, h.snapshot())

	if shotDir := os.Getenv("GOIM_FILE_DETAIL_QA_SCREENSHOTS"); shotDir != "" {
		if err := os.MkdirAll(shotDir, 0755); err != nil {
			t.Fatal(err)
		}
		shell, session := openShellQA(t, state, 1280, 760)
		shellQAClick(t, session, shell.fileButtonIDs["file"])
		shellQAShot(t, session, shotDir, "file-detail-cancelled.png")
	}
}

func BenchmarkChatFileRedownloadPaint(b *testing.B) {
	shell := New(newShellTestBackend(redownloadUIState(b.TempDir(), "")))
	defer shell.Close()
	config := shell.Config()
	config.Width, config.Height = 1440, 960
	driver, err := app.NewDriver(config, nil)
	if err != nil {
		b.Fatal(err)
	}
	defer driver.Close()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		shell.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			b.Fatal(err)
		}
	}
}
