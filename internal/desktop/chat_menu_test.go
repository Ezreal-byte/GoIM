package desktop

import (
	"math"
	"testing"

	"goim/internal/domain"
)

func TestChatHeaderMoreMenuFollowsButtonWhenFilesDrawerOpen(t *testing.T) {
	state := voiceUIState(t, domain.VoiceCall{})
	state.Conversations[1].Opened = true
	h := newShellTestHarness(t, state)
	h.ui.selected = "conv-alice"
	h.ui.invalidator.Invalidate()
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// Open the right-hand "聊天文件" drawer so the chat header shifts left.
	filesBtn, ok := h.findHit(h.ui.ids.chatHeaderFile)
	if !ok {
		t.Fatal("chat header files button is missing")
	}
	h.clickHit(filesBtn)
	if h.ui.drawer != "files" {
		t.Fatalf("drawer = %q, want files", h.ui.drawer)
	}

	moreBtn, ok := h.findHit(h.ui.ids.chatHeaderMore)
	if !ok {
		t.Fatal("chat header more button is missing after opening files drawer")
	}
	h.clickHit(moreBtn)
	if !h.ui.moreOpen {
		t.Fatal("more menu did not open")
	}

	pinItem, ok := h.findHit(h.ui.ids.chatMenuPin)
	if !ok {
		t.Fatal("chat more menu item is missing")
	}
	// The menu must be right-aligned to the shifted more button, not stuck at the far right edge of the files drawer.
	if math.Abs(float64(pinItem.Bounds.Right()-moreBtn.Bounds.Right())) > 24 {
		t.Fatalf("menu drifted away from more button: menu=%+v moreButton=%+v", pinItem.Bounds, moreBtn.Bounds)
	}
	if pinItem.Bounds.Y < moreBtn.Bounds.Bottom() || pinItem.Bounds.Y > moreBtn.Bounds.Bottom()+32 {
		t.Fatalf("menu is not anchored below more button: menu=%+v moreButton=%+v", pinItem.Bounds, moreBtn.Bounds)
	}
}
