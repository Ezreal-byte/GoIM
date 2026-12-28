package desktop

import (
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"

	"goim/internal/domain"
	"goim/internal/i18n"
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
		Mobile:     "13800138000",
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
			for _, want := range []string{"成员资料", "Alice", "星河科技", "基础架构部", "138****8000", "设备信息", "发消息", "语音通话", "视频通话", "远程桌面"} {
				if !h.hasText(want) {
					t.Fatalf("[%s] profile popover missing %q", theme, want)
				}
			}
			requireShellLayout(t, h.snapshot())

			// Toggle reveal mobile -> full number visible
			h.clickID(h.ui.ids.memberProfileCard.revealMobile)
			if !h.hasText("13800138000") {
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

func TestGIFAvatarProfilePopoverPaintsRoundedFrame(t *testing.T) {
	gifPath := writeTestGIFAvatar(t, 40, 24)
	state := shellTestState(t)
	state.Peers[0].Avatar = gifPath
	h := newShellTestHarness(t, state)
	h.ui.selected = "conv-group"
	h.ui.refresh()
	h.wake()
	h.waitFor(func() bool {
		return len(h.ui.gifCache[gifPath].frames) == 2
	})
	h.clickID(h.ui.messageAvatarIDs["message-1"])
	h.settle()

	for _, painted := range h.snapshot().Images {
		if painted.Bounds.Width != 54 || painted.Bounds.Height != 54 {
			continue
		}
		matchesGIF := false
		for _, frame := range h.ui.gifCache[gifPath].frames {
			if painted.Bitmap.ID == frame.bitmap.ID {
				matchesGIF = true
				break
			}
		}
		if matchesGIF {
			if painted.Radius != 27 {
				t.Fatalf("profile popover GIF avatar radius = %v, want 27", painted.Radius)
			}
			return
		}
	}
	t.Fatal("profile popover did not paint the GIF avatar at 54x54")
}

func TestProfilePopoverSelfNoPanicLockResetAndEnglishLayout(t *testing.T) {
	st := shellTestState(t)
	st.SessionStartedAt = time.Now().Add(-15 * time.Minute)
	st.PriorOnlineSeconds = 3600
	st.Self.Details = domain.ProfileDetails{
		Company:    "Starlight Technologies",
		Department: "Core Infrastructure",
		Email:      "me@starlight.local",
		Mobile:     "13800138000",
		Phone:      "010-88886666",
	}
	st.Peers[0].Details = st.Self.Details
	st.Peers[0].Version = "v0.3.8"

	// 1. Opening self profile popover with SessionStartedAt set MUST NOT panic (Critical #1).
	h := newShellTestHarness(t, st)
	h.ui.openMemberProfile(st.Self.ID, h.ui.lastBody)
	h.wake()
	snap := h.snapshot()
	requireShellLayout(t, snap)
	if !h.hasText("编辑资料") || !h.hasText("在线时长") {
		t.Fatal("self profile popover missing edit action or online duration")
	}
	// Focus trap must be active while popover is open (Medium #6).
	if h.ui.ids.memberProfileScope.IsZero() {
		t.Fatal("memberProfileScope not initialized")
	}

	// 2. Opening peer popover, revealing mobile, then locking closes popover and clears revealed flag (Critical #3).
	h.ui.openMemberProfile("peer-a", h.ui.lastBody)
	h.wake()
	h.clickID(h.ui.ids.memberProfileCard.revealMobile)
	if !h.ui.memberProfileRevealMobile {
		t.Fatal("expected mobile revealed before lock")
	}
	stLocked := st
	stLocked.Locked = true
	stLocked.Revision++
	h.publish(stLocked)
	if h.ui.memberProfile != "" || h.ui.memberProfileRevealMobile {
		t.Fatalf("locking must close profile popover and reset reveal flag: id=%q reveal=%v",
			h.ui.memberProfile, h.ui.memberProfileRevealMobile)
	}

	// 3. English locale layout check (Medium #8).
	prevLang := i18n.Language()
	t.Cleanup(func() { i18n.SetLanguage(prevLang) })
	stEN := st
	stEN.Settings.Language = "en"
	stEN.Settings.InterfaceFontSize = 16
	hEN := newShellTestHarness(t, stEN)
	hEN.ui.selected = "conv-group"
	hEN.ui.refresh()
	hEN.wake()
	hEN.clickID(hEN.ui.messageAvatarIDs["message-1"])
	if !hEN.hasText("Company") || !hEN.hasText("Phone") || !hEN.hasText("Remote desktop") {
		t.Fatal("English profile popover missing translated labels")
	}
	requireShellLayout(t, hEN.snapshot())
}
