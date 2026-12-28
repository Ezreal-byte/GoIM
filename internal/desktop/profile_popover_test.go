package desktop

import (
	"testing"

	"github.com/vivaui/viva/gfx"

	"goim/internal/domain"
)

func TestGroupAvatarLeftClickPopoverActionsAndPrivacy(t *testing.T) {
	baseState := shellTestState(t)
	baseState.RemoteDesktopAvailable = true
	baseState.Peers[0].VoiceSupported = true
	baseState.Peers[0].VideoSupported = true
	baseState.Peers[0].RemoteDesktopSupported = true
	baseState.Peers[0].Signature = "专注研发与系统稳定性"
	baseState.Peers[0].Version = "v0.3.8"
	baseState.Peers[0].Details = domain.ProfileDetails{
		Company:    "星河科技",
		Department: "基础架构部",
		Email:      "alice@example.com",
		Mobile:     "13800135678",
	}

	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			st := baseState
			st.Settings.Theme = theme
			h := newShellTestHarness(t, st)
			h.ui.selected = "conv-group"
			h.ui.refresh()
			h.wake()

			// Left-click peer-a's avatar on message-1 in group chat!
			h.clickID(h.ui.messageAvatarIDs["message-1"])
			if h.ui.memberProfile != "peer-a" || h.ui.memberProfileAnchor.Width <= 0 {
				t.Fatalf("[%s] left-clicking group avatar did not open anchored profile popover: id=%q anchor=%+v",
					theme, h.ui.memberProfile, h.ui.memberProfileAnchor)
			}
			for _, want := range []string{"成员资料", "Alice", "星河科技", "基础架构部", "138****5678", "设备信息", "发消息", "语音通话", "视频通话", "远程桌面"} {
				if !h.hasText(want) {
					t.Fatalf("[%s] profile popover missing %q", theme, want)
				}
			}
			requireShellLayout(t, h.snapshot())

			// Toggle reveal mobile -> full number visible
			h.clickID(h.ui.ids.memberProfileCard.revealMobile)
			if !h.hasText("13800135678") {
				t.Fatalf("[%s] revealing mobile did not display full number", theme)
			}
			// Copy email -> placed in clipboard
			h.clickID(h.ui.ids.memberProfileCard.copyEmail)
			if got := h.driver.Clipboard(); got != "alice@example.com" {
				t.Fatalf("[%s] clipboard = %q, want alice@example.com", theme, got)
			}

			// Click Remote Desktop -> submits StartRemoteDesktop & closes popover!
			h.clickID(h.ui.ids.memberProfileCard.remote)
			if cmd := h.lastCommand(); cmd.Kind != domain.StartRemoteDesktop || cmd.PeerID != "peer-a" {
				t.Fatalf("[%s] remote desktop command = %+v", theme, cmd)
			}
			if h.ui.memberProfile != "" || h.ui.memberProfileRevealMobile {
				t.Fatalf("[%s] popover did not reset after remote desktop click", theme)
			}

			// Re-open -> click Voice Call
			h.clickID(h.ui.messageAvatarIDs["message-1"])
			h.clickID(h.ui.ids.memberProfileCard.voice)
			if cmd := h.lastCommand(); cmd.Kind != domain.StartVoiceCall || cmd.PeerID != "peer-a" {
				t.Fatalf("[%s] voice call command = %+v", theme, cmd)
			}

			// Re-open -> click Video Call
			h.clickID(h.ui.messageAvatarIDs["message-1"])
			h.clickID(h.ui.ids.memberProfileCard.video)
			if cmd := h.lastCommand(); cmd.Kind != domain.StartVideoCall || cmd.PeerID != "peer-a" {
				t.Fatalf("[%s] video call command = %+v", theme, cmd)
			}

			// Re-open -> Escape dismisses cleanly
			h.clickID(h.ui.messageAvatarIDs["message-1"])
			if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
				t.Fatal(err)
			}
			if h.ui.memberProfile != "" {
				t.Fatalf("[%s] Escape did not close profile popover", theme)
			}

			// Re-open -> click Direct Chat ("发消息") -> switches directly to peer-a's existing 1v1 chat
			h.clickID(h.ui.messageAvatarIDs["message-1"])
			h.clickID(h.ui.ids.memberProfileTalk)
			if h.ui.section != sectionMessages || h.ui.selected != "conv-alice" || h.ui.memberProfile != "" {
				t.Fatalf("[%s] direct chat click opened section=%s selected=%s popover=%q",
					theme, h.ui.section, h.ui.selected, h.ui.memberProfile)
			}
		})
	}
}

func TestProfilePopoverDisablesUnsupportedRemoteDesktopAndCalls(t *testing.T) {
	st := shellTestState(t)
	st.RemoteDesktopAvailable = true
	st.Peers[0].Online = true
	st.Peers[0].VoiceSupported = false
	st.Peers[0].VideoSupported = false
	st.Peers[0].RemoteDesktopSupported = false
	h := newShellTestHarness(t, st)
	h.ui.selected = "conv-group"
	h.ui.refresh()
	h.wake()
	h.clickID(h.ui.messageAvatarIDs["message-1"])

	for _, id := range []gfx.ID{h.ui.ids.memberProfileCard.voice, h.ui.ids.memberProfileCard.video, h.ui.ids.memberProfileCard.remote} {
		hit, ok := h.findHit(id)
		if !ok || !hit.Disabled {
			t.Fatalf("expected unsupported action %v to be disabled, got ok=%v hit=%+v", id, ok, hit)
		}
	}
	if hit, ok := h.findHit(h.ui.ids.memberProfileTalk); !ok || hit.Disabled {
		t.Fatalf("expected direct chat action enabled, got ok=%v hit=%+v", ok, hit)
	}
}
