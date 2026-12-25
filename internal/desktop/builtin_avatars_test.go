package desktop

import (
	"os"
	"testing"

	"github.com/vivaui/viva/gfx"

	"goim/internal/domain"
)

func TestProfileBuiltinAnimalAvatarsSelectAndSubmit(t *testing.T) {
	if len(builtinAnimalAvatars) != 24 {
		t.Fatalf("expected 24 built-in animal avatars, got %d", len(builtinAnimalAvatars))
	}
	h := newShellTestHarnessAtSize(t, shellTestState(t), 1200, 820)
	h.clickID(h.ui.ids.profileAvatar)
	h.settle()
	if !h.ui.profile.open {
		t.Fatal("profile dialog did not open")
	}
	h.clickID(h.ui.ids.profileBuiltinButton)
	h.settle()
	if !h.ui.profile.builtinOpen {
		t.Fatal("built-in avatar picker did not open")
	}
	requireShellLayout(t, h.snapshot())

	// Pick the panda avatar (index 2).
	h.clickID(h.ui.ids.profileBuiltinTiles[2])
	h.settle()
	if h.ui.profile.builtinOpen {
		t.Fatal("built-in avatar picker should close after selection")
	}
	if h.ui.profile.builtinID != "panda" || h.ui.profile.avatar != "builtin:panda" {
		t.Fatalf("selected builtin avatar = %q / %q", h.ui.profile.builtinID, h.ui.profile.avatar)
	}
	if h.ui.profile.avatarPreview.Width != 256 || len(h.ui.profile.avatarPreview.Pix) != 256*256*4 {
		t.Fatalf("preview bitmap = %dx%d len=%d", h.ui.profile.avatarPreview.Width, h.ui.profile.avatarPreview.Height, len(h.ui.profile.avatarPreview.Pix))
	}
	if !bitmapReady(h.ui.profile.avatarPreviewRound) {
		t.Fatal("round preview bitmap was not prepared")
	}

	// Reopen and verify Escape closes only the sub-dialog.
	h.clickID(h.ui.ids.profileBuiltinButton)
	h.settle()
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if h.ui.profile.builtinOpen || !h.ui.profile.open {
		t.Fatalf("Esc state: builtinOpen=%v profileOpen=%v", h.ui.profile.builtinOpen, h.ui.profile.open)
	}

	// Save submits full 256x256 BGRA pixels so peers receive the avatar.
	h.clickID(h.ui.ids.profileSave)
	h.settle()
	cmd := h.lastCommand()
	if cmd.Kind != domain.SetProfile || cmd.AvatarSize != 256 || len(cmd.AvatarBGRA) != 256*256*4 {
		t.Fatalf("unexpected SetProfile command: kind=%v size=%d len=%d", cmd.Kind, cmd.AvatarSize, len(cmd.AvatarBGRA))
	}
}

func TestProfileBuiltinAnimalAvatarsScreenshotQA(t *testing.T) {
	dir := os.Getenv("GOIM_BUILTIN_AVATAR_QA")
	if dir == "" {
		t.Skip("set GOIM_BUILTIN_AVATAR_QA to capture built-in avatar picker screenshots")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"light", "dark"} {
		state := shellTestState(t)
		state.Settings.Theme = mode
		shell, session := openShellQA(t, state, 1200, 820)
		shellQAClick(t, session, shell.ids.profileAvatar)
		shellQAClick(t, session, shell.ids.profileBuiltinButton)
		if err := session.Expect("layout", "clean"); err != nil {
			t.Fatal(err)
		}
		shellQAShot(t, session, dir, "builtin-avatars-"+mode+".png")
		shellQAClick(t, session, shell.ids.profileBuiltinTiles[5]) // fox
		if err := session.Expect("layout", "clean"); err != nil {
			t.Fatal(err)
		}
		shellQAShot(t, session, dir, "profile-selected-"+mode+".png")
	}
}
