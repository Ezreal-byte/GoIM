package desktop

import (
	"errors"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/app/systemauth"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	vivaheadless "github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
	"goim/internal/domain"
	"goim/internal/i18n"
)

func TestLockScreenTracksThemeAndSharesTitlebar(t *testing.T) {
	state := shellMinimalState(t)
	state.Settings.HasLockPassword = true
	h := newShellTestHarness(t, state)
	u := h.ui
	pinBefore, ok := h.findHit(u.ids.mainPin)
	if !ok {
		t.Fatal("the main titlebar has no pin action")
	}

	state.Locked = true
	for _, scheme := range domain.ColorSchemes() {
		state.Settings.ColorScheme = scheme
		if scheme == "dark" {
			state.Settings.Theme = "dark"
		} else {
			state.Settings.Theme = "light"
		}
		state.Revision++
		h.publish(state)
		h.settle()

		want := themeForSettings(state.Settings)
		lock := &u.lockUI
		if lock.theme.Background != paletteFor(want, scheme).chat ||
			lock.theme.Foreground != want.Foreground ||
			lock.theme.Primary != want.Primary || lock.theme.PrimaryForeground != want.PrimaryForeground {
			t.Fatalf("lock colors did not follow %s", scheme)
		}
		pin, ok := h.findHit(u.ids.mainPin)
		if !ok || pin.Bounds != pinBefore.Bounds || !h.hasHit(u.ids.titleLAN) {
			t.Fatal("the shared titlebar did not stay in place")
		}
		if h.hasHit(u.ids.navMessages) || h.hasHit(u.ids.navSettings) {
			t.Fatal("the locked workspace exposed navigation")
		}
		field, ok := h.findHit(lock.focus)
		if !ok || field.Bounds.Y < titlebarHeight || !h.hasText("GoIM 已锁定") {
			t.Fatal("the lock form was not below the titlebar")
		}
		snapshot := h.snapshot()
		for _, label := range snapshot.Texts {
			if label.Value == "GoIM" {
				t.Fatal("the locked titlebar repeated the GoIM wordmark")
			}
		}
		requireShellLayout(t, snapshot)
	}
}

func TestLockSystemUnlockButtonUsesPrimaryFillAcrossAllThemes(t *testing.T) {
	shotDir := os.Getenv("GOIM_LOCK_QA_SCREENSHOTS")
	if shotDir != "" {
		if err := os.MkdirAll(shotDir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, scheme := range domain.ColorSchemes() {
		t.Run(scheme, func(t *testing.T) {
			state := shellMinimalState(t)
			state.Locked = true
			state.Settings.HasLockPassword = true
			state.Settings.SystemUnlock = true
			state.Settings.ColorScheme = scheme
			if scheme == "dark" {
				state.Settings.Theme = "dark"
			} else {
				state.Settings.Theme = "light"
			}
			want := themeForSettings(state.Settings)
			look := lockButtonLook(want, components.ButtonDefault, gfx.State{})
			if !look.Filled || look.Background != want.Primary || look.Foreground != want.PrimaryForeground {
				t.Fatalf("%s lockButtonLook = %+v, want filled Primary (%+v) / PrimaryForeground (%+v)", scheme, look, want.Primary, want.PrimaryForeground)
			}
			cancelLook := remoteDesktopCancelLook(want, components.ButtonDefault, gfx.State{})
			if !cancelLook.Filled || cancelLook.Background != ui.RGB(201, 47, 56) || cancelLook.Foreground != ui.RGB(255, 255, 255) {
				t.Fatalf("%s remoteDesktopCancelLook = %+v, want filled red/white", scheme, cancelLook)
			}

			shell, session := openShellQA(t, state, 1200, 760)
			shell.lockUI.method = systemauth.VerificationWindowsHello
			if err := session.Driver().Paint(); err != nil {
				t.Fatal(err)
			}
			hit := shellQAHit(t, session, shell.lockUI.systemButton)
			snap := session.Snapshot()
			wantLabel := i18n.T("使用 Windows Hello 解锁")
			foundLabel := false
			for _, txt := range snap.Texts {
				if txt.Value == wantLabel && txt.Bounds.X >= hit.Bounds.X && txt.Bounds.Right() <= hit.Bounds.Right() {
					if txt.Style.Color != want.PrimaryForeground {
						t.Fatalf("%s system unlock label color = %+v, want PrimaryForeground %+v", scheme, txt.Style.Color, want.PrimaryForeground)
					}
					foundLabel = true
					break
				}
			}
			if !foundLabel {
				t.Fatalf("%s missing system unlock label inside button bounds %+v", scheme, hit.Bounds)
			}

			img, err := session.Image()
			if errors.Is(err, vivaheadless.ErrNoRenderer) {
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if shotDir != "" {
				if err := session.Screenshot(filepath.Join(shotDir, "lock-"+scheme+".png")); err != nil {
					t.Fatal(err)
				}
			}
			wantFill := color.RGBA{
				R: uint8(want.Primary.Red*255 + 0.5),
				G: uint8(want.Primary.Green*255 + 0.5),
				B: uint8(want.Primary.Blue*255 + 0.5),
				A: 255,
			}
			// Corner inset inside the button must be filled with theme.Primary, not white background.
			sample := color.RGBAModel.Convert(img.At(int(hit.Bounds.X+16), int(hit.Bounds.Y+hit.Bounds.Height/2))).(color.RGBA)
			if absDiffU8(sample.R, wantFill.R) > 3 || absDiffU8(sample.G, wantFill.G) > 3 || absDiffU8(sample.B, wantFill.B) > 3 {
				t.Fatalf("%s system unlock button fill = %v, want Primary %v", scheme, sample, wantFill)
			}
			// Center band of the button must contain contrasting foreground pixels for icon/label.
			contrastPixels := 0
			for y := int(hit.Bounds.Y + 8); y < int(hit.Bounds.Bottom()-8); y++ {
				for x := int(hit.Bounds.X + 24); x < int(hit.Bounds.Right()-24); x++ {
					px := color.RGBAModel.Convert(img.At(x, y)).(color.RGBA)
					if absDiffU8(px.R, wantFill.R)+absDiffU8(px.G, wantFill.G)+absDiffU8(px.B, wantFill.B) > 120 {
						contrastPixels++
					}
				}
			}
			if contrastPixels < 80 {
				t.Fatalf("%s system unlock button rendered only %d high-contrast foreground pixels", scheme, contrastPixels)
			}
		})
	}
}

func absDiffU8(a, b uint8) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}
