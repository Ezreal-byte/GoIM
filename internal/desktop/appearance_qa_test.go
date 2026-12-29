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

	h.clickID(h.ui.ids.titleTheme)
	h.settle()
	if !h.ui.themePopoverOpen {
		t.Fatal("theme popover did not open")
	}
	if h.hasText("主题风格") {
		t.Fatal("theme popover should not render 主题风格 heading")
	}

	// Verify all four popover paddings around the 3x2 tile grid match.
	popRect := h.ui.themePopoverRect
	if popRect.Width <= 0 || popRect.Height <= 0 {
		t.Fatalf("theme popover rect not recorded: %+v", popRect)
	}
	var gridLeft, gridTop, gridRight, gridBottom float32
	for i, id := range h.ui.ids.themeTiles {
		hit, ok := h.findHit(id)
		if !ok {
			t.Fatalf("missing theme tile hit %d", i)
		}
		if i == 0 {
			gridLeft, gridTop, gridRight, gridBottom = hit.Bounds.X, hit.Bounds.Y, hit.Bounds.Right(), hit.Bounds.Bottom()
		} else {
			gridLeft = min(gridLeft, hit.Bounds.X)
			gridTop = min(gridTop, hit.Bounds.Y)
			gridRight = max(gridRight, hit.Bounds.Right())
			gridBottom = max(gridBottom, hit.Bounds.Bottom())
		}
	}
	padLeft := gridLeft - popRect.X
	padRight := popRect.Right() - gridRight
	padTop := gridTop - popRect.Y
	padBottom := popRect.Bottom() - gridBottom
	for name, diff := range map[string]float32{
		"right-left": padRight - padLeft,
		"top-left":   padTop - padLeft,
		"bottom-top": padBottom - padTop,
	} {
		if diff < -1 || diff > 1 {
			t.Fatalf("unequal theme popover padding (%s): top=%.2f right=%.2f bottom=%.2f left=%.2f (rect=%+v)", name, padTop, padRight, padBottom, padLeft, popRect)
		}
	}

	// Switching themes keeps the popover open until the user clicks elsewhere.
	for i, scheme := range domain.ColorSchemes() {
		h.clickID(h.ui.ids.themeTiles[i])
		h.settle()
		if !h.ui.themePopoverOpen {
			t.Fatalf("theme popover should stay open after picking %s", scheme)
		}
		wantMode := "light"
		if scheme == "dark" {
			wantMode = "dark"
		}
		if h.ui.state.Settings.Theme != wantMode || h.ui.state.Settings.ColorScheme != scheme {
			t.Fatalf("got %s/%s, want %s/%s", h.ui.state.Settings.Theme, h.ui.state.Settings.ColorScheme, wantMode, scheme)
		}
		requireShellLayout(t, h.snapshot())
	}

	// Clicking inside the popover's padding must keep it open.
	if err := h.driver.Click(popRect.X+4, popRect.Y+4); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !h.ui.themePopoverOpen {
		t.Fatal("clicking inside theme popover padding should not close it")
	}

	// Clicking outside the popover closes it.
	if err := h.driver.Click(popRect.X-24, popRect.Y+24); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if h.ui.themePopoverOpen {
		t.Fatal("clicking outside theme popover did not close it")
	}

	// Right-clicking outside the popover must also close it (never leave it stuck above a context menu).
	h.clickID(h.ui.ids.titleTheme)
	h.settle()
	if !h.ui.themePopoverOpen {
		t.Fatal("expected theme popover open before right-click")
	}
	if err := h.driver.ClickButton(popRect.X-24, popRect.Y+24, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if h.ui.themePopoverOpen {
		t.Fatal("right-clicking outside theme popover did not close it")
	}

	// Clicking the theme button again while open closes it without reopening.
	h.clickID(h.ui.ids.titleTheme)
	h.settle()
	if !h.ui.themePopoverOpen {
		t.Fatal("expected theme popover to reopen")
	}
	if err := h.driver.Click(h.ui.themeAnchor.X+h.ui.themeAnchor.Width/2, h.ui.themeAnchor.Y+h.ui.themeAnchor.Height/2); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if h.ui.themePopoverOpen {
		t.Fatal("clicking theme anchor button while open did not close popover")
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
	for _, scheme := range domain.ColorSchemes() {
		t.Run(scheme, func(t *testing.T) {
			state := shellTestState(t)
			state.Settings.ColorScheme = scheme
			if scheme == "dark" {
				state.Settings.Theme = "dark"
			} else {
				state.Settings.Theme = "light"
			}
			shell, session := openShellQA(t, state, 1200, 780)
			shellQAClick(t, session, shell.convRowIDs["conv-group"])
			if err := session.Expect("layout", "clean"); err != nil {
				t.Fatal(err)
			}
			shellQAShot(t, session, dir, scheme+".png")
			if scheme == "cobalt" || scheme == "dark" {
				shellQAClick(t, session, shell.ids.titleTheme)
				if err := session.Expect("layout", "clean"); err != nil {
					t.Fatal(err)
				}
				shellQAShot(t, session, dir, "popover-"+scheme+".png")
			}
		})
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
