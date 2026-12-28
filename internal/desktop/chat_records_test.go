package desktop

import (
	"testing"
	"time"

	"goim/internal/domain"
)

func TestVoiceAndRemoteDesktopRecordBubblesAlignmentAndActions(t *testing.T) {
	now := time.Now()
	base := shellTestState(t)
	base.RemoteDesktopAvailable = true
	base.Peers[0].Online = true
	base.Peers[0].VoiceSupported = true
	base.Peers[0].VideoSupported = true
	base.Peers[0].RemoteDesktopSupported = true
	base.Peers[0].RemoteDesktopAssistSupported = true
	base.Messages = []domain.Message{
		{
			ID: "text-before", ConversationID: "conv-alice", SenderID: "peer-a",
			Kind: "text", Text: "方便语音沟通一下吗？", CreatedAt: now.Add(-5 * time.Minute), Status: "delivered",
		},
		{
			ID: "voice-in-declined", ConversationID: "conv-alice", SenderID: "self",
			Kind: "system", Text: "语音通话 · 通话已拒绝", CreatedAt: now.Add(-4 * time.Minute), Status: "delivered",
			Voice: &domain.VoiceRecord{Direction: domain.VoiceCallIncoming, Reason: "declined"},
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
			ID: "rd-out-help", ConversationID: "conv-alice", SenderID: "self",
			Kind: "system", Text: "远程桌面 · 对方已拒绝", CreatedAt: now.Add(-time.Minute), Status: "delivered",
			RemoteDesktop: &domain.RemoteDesktopRecord{Incoming: false, Host: true, RequestedHelp: true, Reason: "declined"},
		},
	}

	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			st := base
			st.Settings.Theme = theme
			h := newShellTestHarness(t, st)
			h.ui.selected = "conv-alice"
			h.ui.refresh()
			h.wake()

			snap := h.snapshot()
			requireShellLayout(t, snap)

			inVoice, ok1 := h.findHit(h.ui.messageIDs["voice-in-declined"])
			outVoice, ok2 := h.findHit(h.ui.messageIDs["voice-out-connected"])
			inRD, ok3 := h.findHit(h.ui.messageIDs["rd-in-connected"])
			outRD, ok4 := h.findHit(h.ui.messageIDs["rd-out-help"])
			if !ok1 || !ok2 || !ok3 || !ok4 {
				t.Fatalf("[%s] missing record bubbles: ok=%v,%v,%v,%v", theme, ok1, ok2, ok3, ok4)
			}

			// Incoming bubbles must sit on the left; outgoing bubbles must sit on the right.
			if inVoice.Bounds.X >= outVoice.Bounds.X {
				t.Fatalf("[%s] expected incoming voice (%v) left of outgoing voice (%v)", theme, inVoice.Bounds, outVoice.Bounds)
			}
			if inRD.Bounds.X >= outRD.Bounds.X {
				t.Fatalf("[%s] expected incoming RD (%v) left of outgoing RD (%v)", theme, inRD.Bounds, outRD.Bounds)
			}

			// Clicking voice bubble redials voice; clicking video bubble redials video.
			h.clickID(h.ui.messageIDs["voice-in-declined"])
			if cmd := h.lastCommand(); cmd.Kind != domain.StartVoiceCall || cmd.PeerID != "peer-a" {
				t.Fatalf("[%s] voice bubble redial = %+v", theme, cmd)
			}
			h.clickID(h.ui.messageIDs["voice-out-connected"])
			if cmd := h.lastCommand(); cmd.Kind != domain.StartVideoCall || cmd.PeerID != "peer-a" {
				t.Fatalf("[%s] video bubble redial = %+v", theme, cmd)
			}

			// Clicking RD bubbles triggers StartRemoteDesktop / RequestRemoteAssistance.
			h.clickID(h.ui.messageIDs["rd-in-connected"])
			if cmd := h.lastCommand(); cmd.Kind != domain.StartRemoteDesktop || cmd.PeerID != "peer-a" {
				t.Fatalf("[%s] rd incoming bubble action = %+v", theme, cmd)
			}
			h.clickID(h.ui.messageIDs["rd-out-help"])
			if cmd := h.lastCommand(); cmd.Kind != domain.RequestRemoteAssistance || cmd.PeerID != "peer-a" {
				t.Fatalf("[%s] rd requested-help bubble action = %+v", theme, cmd)
			}
		})
	}
}
