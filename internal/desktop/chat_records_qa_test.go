//go:build vivahead

package desktop

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	vivaheadless "github.com/vivaui/viva/headless"

	"goim/internal/domain"
)

func TestRecordBubbleScreenshotsQA(t *testing.T) {
	outDir := os.Getenv("GOIM_RECORD_SHOT_DIR")
	if outDir == "" {
		t.Skip("set GOIM_RECORD_SHOT_DIR to render record bubble screenshots")
	}
	if err := os.MkdirAll(outDir, 0755); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	base := shellTestState(t)
	base.RemoteDesktopAvailable = true
	base.Peers[0].Name = "林晓"
	base.Peers[0].Online = true
	base.Peers[0].VoiceSupported = true
	base.Peers[0].VideoSupported = true
	base.Peers[0].RemoteDesktopSupported = true
	base.Peers[0].RemoteDesktopAssistSupported = true
	base.Conversations[1].Title = "林晓"
	base.Messages = []domain.Message{
		{
			ID: "msg-1", ConversationID: "conv-alice", SenderID: "peer-a",
			Kind: "text", Text: "刚才服务器日志已经拉下来了，方便语音看一眼吗？", CreatedAt: now.Add(-6 * time.Minute), Status: "delivered",
		},
		{
			ID: "voice-in-declined", ConversationID: "conv-alice", SenderID: "self",
			Kind: "system", Text: "语音通话 · 通话已拒绝", CreatedAt: now.Add(-5 * time.Minute), Status: "delivered",
			Voice: &domain.VoiceRecord{Direction: domain.VoiceCallIncoming, Reason: "declined"},
		},
		{
			ID: "msg-2", ConversationID: "conv-alice", SenderID: "self",
			Kind: "text", Text: "刚开完会，现在给你打视频顺便连下你电脑排查。", CreatedAt: now.Add(-4 * time.Minute), Status: "sent",
		},
		{
			ID: "voice-out-connected", ConversationID: "conv-alice", SenderID: "self",
			Kind: "system", Text: "视频通话 · 通话时长 03:18", CreatedAt: now.Add(-3 * time.Minute), Status: "delivered",
			Voice: &domain.VoiceRecord{Video: true, Direction: domain.VoiceCallOutgoing, Reason: "ended", Connected: true, DurationSeconds: 198},
		},
		{
			ID: "rd-in-connected", ConversationID: "conv-alice", SenderID: "self",
			Kind: "system", Text: "远程桌面 · 协助已结束 · 00:08", CreatedAt: now.Add(-2 * time.Minute), Status: "delivered",
			RemoteDesktop: &domain.RemoteDesktopRecord{Incoming: true, Host: true, Reason: "ended", Connected: true, DurationSeconds: 8},
		},
		{
			ID: "rd-out-connected", ConversationID: "conv-alice", SenderID: "self",
			Kind: "system", Text: "远程桌面 · 协助已结束 · 02:45", CreatedAt: now.Add(-time.Minute), Status: "delivered",
			RemoteDesktop: &domain.RemoteDesktopRecord{Incoming: false, Host: false, Reason: "ended", Connected: true, DurationSeconds: 165},
		},
	}

	for _, theme := range []string{"light", "dark"} {
		st := base
		st.Settings.Theme = theme
		backend := newShellTestBackend(st)
		shell := New(backend)
		shell.selected = "conv-alice"
		shell.refresh()
		cfg := shell.Config()
		cfg.Width, cfg.Height = 1280, 820
		sess, err := vivaheadless.Open(cfg, nil, vivaheadless.Options{Scale: 1})
		if err != nil {
			shell.Close()
			t.Fatal(err)
		}
		shell.invalidator.Invalidate()
		_ = sess.Wait(200 * time.Millisecond)
		if err := sess.Expect("layout", "clean"); err != nil {
			sess.Close()
			shell.Close()
			t.Fatalf("[%s] layout error: %v", theme, err)
		}
		out := filepath.Join(outDir, "record-bubbles-"+theme+".png")
		if err := sess.Screenshot(out); err != nil {
			sess.Close()
			shell.Close()
			t.Fatal(err)
		}
		sess.Close()
		shell.Close()
	}
}
