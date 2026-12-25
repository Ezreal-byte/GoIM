package desktop

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"goim/internal/domain"
)

func TestClassicThemeKeepsBluePrimaryAndDistinctDarkSwitchTrack(t *testing.T) {
	light := themeForSettings(domain.Settings{Theme: "light"})
	if light.Primary != gfx.LightThemeBlue().Primary || light.PrimaryForeground != gfx.LightThemeBlue().PrimaryForeground {
		t.Fatalf("classic light primary = %+v / %+v, want LightThemeBlue", light.Primary, light.PrimaryForeground)
	}
	dark := themeForSettings(domain.Settings{Theme: "dark"})
	if dark.Primary != gfx.DarkThemeBlue().Primary || dark.PrimaryForeground != gfx.DarkThemeBlue().PrimaryForeground {
		t.Fatalf("classic dark primary = %+v / %+v, want DarkThemeBlue", dark.Primary, dark.PrimaryForeground)
	}
	on := components.SwitchRecipe(dark, gfx.State{}, 1)
	if on.Track == on.Thumb || (on.Track.Red > 0.8 && on.Track.Green > 0.8 && on.Track.Blue > 0.8) {
		t.Fatalf("dark classic switch on-track collapsed into white thumb: track=%+v thumb=%+v", on.Track, on.Thumb)
	}
}

func TestTitlebarThemePopoverSwitchesModesAndSchemes(t *testing.T) {
	state := shellTestState(t)
	h := newShellTestHarnessAtSize(t, state, 1280, 760)
	h.clickID(h.ui.ids.navMessages)
	h.settle()

	for _, mode := range []string{"light", "dark"} {
		for i, scheme := range domain.ColorSchemes() {
			h.clickID(h.ui.ids.titleTheme)
			h.settle()
			if !h.ui.themePopoverOpen {
				t.Fatalf("theme popover did not open for %s/%s", mode, scheme)
			}
			if mode == "dark" {
				h.clickID(h.ui.ids.themeModeDark)
			} else {
				h.clickID(h.ui.ids.themeModeLight)
			}
			h.settle()
			if !h.ui.themePopoverOpen {
				t.Fatalf("theme popover closed unexpectedly when toggling mode %q", mode)
			}
			h.clickID(h.ui.ids.themeTiles[i])
			h.settle()
			if h.ui.themePopoverOpen {
				t.Fatalf("theme popover did not close after picking %s/%s", mode, scheme)
			}
			if h.ui.state.Settings.Theme != mode || h.ui.state.Settings.ColorScheme != scheme {
				t.Fatalf("got %s/%s, want %s/%s", h.ui.state.Settings.Theme, h.ui.state.Settings.ColorScheme, mode, scheme)
			}
			requireShellLayout(t, h.snapshot())
		}
	}

	// Escape must dismiss the theme popover before touching an underlying drawer.
	h.clickID(h.ui.ids.chatHeaderFile)
	h.settle()
	if h.ui.drawer != "files" {
		t.Fatal("expected files drawer open")
	}
	h.clickID(h.ui.ids.titleTheme)
	h.settle()
	if !h.ui.themePopoverOpen {
		t.Fatal("expected theme popover open")
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if h.ui.themePopoverOpen || h.ui.drawer != "files" {
		t.Fatalf("Escape with theme popover: popover=%v drawer=%q", h.ui.themePopoverOpen, h.ui.drawer)
	}
}

func TestWindowControlsFallbackAndLargeEnglishLayouts(t *testing.T) {
	style := windowControlsFor(palette{
		icon:     ui.RGB(200, 210, 220),
		hover:    ui.RGBA(255, 255, 255, 0.12),
		selected: ui.RGBA(255, 255, 255, 0.20),
	})
	if style.Foreground.Alpha == 0 || style.Hover.Alpha == 0 || style.Pressed.Alpha == 0 {
		t.Fatalf("window controls lost alpha on partial palette: %+v", style)
	}

	state := shellTestState(t)
	state.Settings.Language = "en"
	state.Settings.InterfaceFontSize = domain.InterfaceFontSizeMaximum
	state.Settings.ColorScheme = "cobalt"
	h := newShellTestHarnessAtSize(t, state, 1280, 820)
	h.clickID(h.ui.ids.navMessages)
	h.clickID(h.ui.convRowIDs["conv-group"])
	h.clickID(h.ui.ids.chatHeaderFile)
	h.settle()
	requireShellLayout(t, h.snapshot())

	h.clickID(h.ui.ids.profileAvatar)
	h.clickID(h.ui.ids.profileBuiltinButton)
	h.settle()
	requireShellLayout(t, h.snapshot())
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	h.clickID(h.ui.ids.navSettings)
	h.clickID(h.ui.panels.ids.settingsCategories.At(int(panelSettingsAppearance)))
	h.settle()
	requireShellLayout(t, h.snapshot())
}

func TestAppearanceScreenshotQA(t *testing.T) {
	dir := os.Getenv("GOIM_QA_SCREENSHOTS")
	if dir == "" {
		t.Skip("set GOIM_QA_SCREENSHOTS to capture the appearance matrix")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"light", "dark"} {
		for _, scheme := range domain.ColorSchemes() {
			t.Run(scheme+"-"+mode, func(t *testing.T) {
				state := shellTestState(t)
				state.Settings.ColorScheme, state.Settings.Theme = scheme, mode
				shell, session := openShellQA(t, state, 1200, 780)
				shellQAClick(t, session, shell.convRowIDs["conv-group"])
				if err := session.Expect("layout", "clean"); err != nil {
					t.Fatal(err)
				}
				shellQAShot(t, session, dir, scheme+"-"+mode+".png")
				if (scheme == "cobalt" && mode == "light") || (scheme == "crimson" && mode == "dark") {
					shellQAClick(t, session, shell.ids.titleTheme)
					if err := session.Expect("layout", "clean"); err != nil {
						t.Fatal(err)
					}
					shellQAShot(t, session, dir, "popover-"+scheme+"-"+mode+".png")
				}
			})
		}
	}
	const wallpaper = "wallpaper.png"
	src := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := range 16 {
		for x := range 16 {
			src.SetRGBA(x, y, color.RGBA{R: 32, G: 118, B: 143, A: 255})
		}
	}
	path := filepath.Join(t.TempDir(), wallpaper)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, src); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	state := shellTestState(t)
	state.Settings.Background, state.Settings.BackgroundTransparency = path, 0
	shell, session := openShellQA(t, state, 1100, 760)
	shellQAClick(t, session, shell.convRowIDs["conv-group"])
	shellQAShot(t, session, dir, wallpaper)
	screenshot, err := os.Open(filepath.Join(dir, wallpaper))
	if err != nil {
		t.Fatal(err)
	}
	defer screenshot.Close()
	img, err := png.Decode(screenshot)
	if err != nil {
		t.Fatal(err)
	}
	r := shellQAHit(t, session, shell.ids.chatEditorField).Bounds
	got := color.RGBAModel.Convert(img.At(int(r.X+r.Width/2), int(r.Y+r.Height/2))).(color.RGBA)
	if got != src.RGBAAt(0, 0) {
		t.Fatalf("wallpaper in the editor = %v, want %v", got, src.RGBAAt(0, 0))
	}
	// A full-opacity wallpaper makes a square corner or a missing gutter visible.
	chrome := img.At(2, 2)
	left, top := int(shell.railExtent()), int(shell.lastBody.Y)
	right, bottom := int(shell.lastChat.Right())-1, int(shell.lastChat.Bottom())-1
	for _, pt := range []image.Point{
		{2, top - 1}, {2, top}, {left, top}, {right, top}, {left, bottom}, {right, bottom},
		{img.Bounds().Max.X - 2, (top + bottom) / 2}, {(left + right) / 2, img.Bounds().Max.Y - 2},
	} {
		if img.At(pt.X, pt.Y) != chrome {
			t.Errorf("workspace chrome at %v = %v, want %v", pt, img.At(pt.X, pt.Y), chrome)
		}
	}
	shellQAClick(t, session, shell.ids.navSettings)
	shellQAClick(t, session, shell.panels.ids.settingsCategories.At(int(panelSettingsAppearance)))
	shellQAShot(t, session, dir, "appearance-settings.png")

	darkState := shellTestState(t)
	darkState.Settings.Theme = "dark"
	darkShell, darkSession := openShellQA(t, darkState, 1100, 760)
	shellQAClick(t, darkSession, darkShell.ids.navSettings)
	shellQAClick(t, darkSession, darkShell.panels.ids.settingsCategories.At(int(panelSettingsAppearance)))
	shellQAShot(t, darkSession, dir, "appearance-settings-dark.png")
}
