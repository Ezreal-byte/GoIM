package desktop

import (
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
	"goim/internal/i18n"
)

// paletteIcon is the Lucide Palette vector icon for the titlebar theme switcher.
var paletteIcon = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  2.0,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(12.0, 2.0),
		gfx.CubicTo(6.5, 2.0, 2.0, 6.5, 2.0, 12.0),
		gfx.CubicTo(2.0, 17.5, 6.5, 22.0, 12.0, 22.0),
		gfx.CubicTo(12.926, 22.0, 13.648, 21.254, 13.648, 20.312),
		gfx.CubicTo(13.648, 19.875, 13.468, 19.477, 13.211, 19.187),
		gfx.CubicTo(12.921, 18.898, 12.773, 18.535, 12.773, 18.062),
		gfx.CubicTo(12.773, 17.156, 13.52, 16.394, 14.441, 16.394),
		gfx.LineTo(16.437, 16.394),
		gfx.CubicTo(19.488, 16.394, 21.992, 13.891, 21.992, 10.84),
		gfx.CubicTo(21.965, 6.012, 17.461, 2.0, 12.0, 2.0),
		gfx.ClosePath(),
		gfx.MoveTo(6.5, 12.5),
		gfx.LineTo(6.51, 12.5),
		gfx.MoveTo(8.5, 7.5),
		gfx.LineTo(8.51, 7.5),
		gfx.MoveTo(13.5, 6.5),
		gfx.LineTo(13.51, 6.5),
		gfx.MoveTo(17.5, 10.5),
		gfx.LineTo(17.51, 10.5),
	},
}

type themeVariant struct {
	dark           bool
	swatchLeft     ui.Color
	swatchRight    ui.Color
	checkColor     ui.Color
	rail           ui.Color
	railText       ui.Color
	railTextActive ui.Color
	railActiveBg   ui.Color
	railHoverBg    ui.Color
	chromeBorder   ui.Color
	sidebar        ui.Color
	chat           ui.Color
	surface        ui.Color
	surface2       ui.Color
	border         ui.Color
	borderStrong   ui.Color
	hover          ui.Color
	selected       ui.Color
	selectedText   ui.Color
	ink            ui.Color
	mutedInk       ui.Color
	tertiaryInk    ui.Color
	primary        ui.Color
	primaryFg      ui.Color
	incoming       ui.Color
	own            ui.Color
	bubbleBorder   ui.Color
	fileCard       ui.Color
	fileBorder     ui.Color
	success        ui.Color
	danger         ui.Color
}

type themePreset struct {
	id      string
	label   string
	variant themeVariant
}

// Six standalone enterprise themes aligned with Synergy IM's flat theme palette:
// 浅色 (light), 深色 (dark), 企业蓝 (cobalt), 青松绿 (pine), 中国红 (crimson), 暖玉纸 (warm).
var themePresets = [6]themePreset{
	{
		id:    "light",
		label: "浅色",
		variant: themeVariant{
			dark:           false,
			swatchLeft:     ui.RGB(255, 255, 255),
			swatchRight:    ui.RGB(228, 228, 231),
			checkColor:     ui.RGB(24, 24, 27),
			rail:           ui.RGB(244, 244, 245),
			railText:       ui.RGB(82, 82, 91),
			railTextActive: ui.RGB(9, 9, 11),
			railActiveBg:   ui.RGB(228, 228, 231),
			railHoverBg:    ui.RGB(235, 235, 238),
			chromeBorder:   ui.RGB(228, 228, 231),
			sidebar:        ui.RGB(250, 250, 250),
			chat:           ui.RGB(255, 255, 255),
			surface:        ui.RGB(255, 255, 255),
			surface2:       ui.RGB(244, 244, 245),
			border:         ui.RGB(228, 228, 231),
			borderStrong:   ui.RGB(212, 212, 216),
			hover:          ui.RGB(242, 242, 244),
			selected:       ui.RGB(228, 228, 231),
			selectedText:   ui.RGB(29, 78, 216),
			ink:            ui.RGB(9, 9, 11),
			mutedInk:       ui.RGB(82, 82, 91),
			tertiaryInk:    ui.RGB(113, 113, 122),
			primary:        gfx.LightThemeBlue().Primary,
			primaryFg:      gfx.LightThemeBlue().PrimaryForeground,
			incoming:       ui.RGB(244, 244, 245),
			own:            ui.RGB(214, 233, 255),
			bubbleBorder:   ui.RGBA(9, 9, 11, 0.06),
			fileCard:       ui.RGB(255, 255, 255),
			fileBorder:     ui.RGB(228, 228, 231),
			success:        ui.RGB(22, 163, 74),
			danger:         ui.RGB(220, 38, 38),
		},
	},
	{
		id:    "dark",
		label: "深色",
		variant: themeVariant{
			dark:           true,
			swatchLeft:     ui.RGB(9, 9, 11),
			swatchRight:    ui.RGB(63, 63, 70),
			checkColor:     ui.RGB(255, 255, 255),
			rail:           ui.RGB(9, 9, 11),
			railText:       ui.RGB(161, 161, 170),
			railTextActive: ui.RGB(250, 250, 250),
			railActiveBg:   ui.RGB(39, 39, 42),
			railHoverBg:    ui.RGB(28, 28, 32),
			chromeBorder:   ui.RGB(39, 39, 42),
			sidebar:        ui.RGB(17, 17, 20),
			chat:           ui.RGB(15, 15, 18),
			surface:        ui.RGB(24, 24, 27),
			surface2:       ui.RGB(32, 32, 36),
			border:         ui.RGB(39, 39, 42),
			borderStrong:   ui.RGB(63, 63, 70),
			hover:          ui.RGB(30, 30, 35),
			selected:       ui.RGB(39, 39, 42),
			selectedText:   ui.RGB(96, 165, 250),
			ink:            ui.RGB(250, 250, 250),
			mutedInk:       ui.RGB(161, 161, 170),
			tertiaryInk:    ui.RGB(113, 113, 122),
			primary:        gfx.DarkThemeBlue().Primary,
			primaryFg:      gfx.DarkThemeBlue().PrimaryForeground,
			incoming:       ui.RGB(28, 28, 33),
			own:            ui.RGB(30, 64, 114),
			bubbleBorder:   ui.RGBA(255, 255, 255, 0.07),
			fileCard:       ui.RGB(24, 24, 27),
			fileBorder:     ui.RGB(45, 45, 52),
			success:        ui.RGB(34, 197, 94),
			danger:         ui.RGB(248, 113, 113),
		},
	},
	{
		id:    "cobalt",
		label: "企业蓝",
		variant: themeVariant{
			dark:           false,
			swatchLeft:     ui.RGB(15, 23, 42),
			swatchRight:    ui.RGB(37, 99, 235),
			checkColor:     ui.RGB(255, 255, 255),
			rail:           ui.RGB(15, 23, 42),
			railText:       ui.RGB(203, 213, 225),
			railTextActive: ui.RGB(255, 255, 255),
			railActiveBg:   ui.RGB(30, 41, 59),
			railHoverBg:    ui.RGB(30, 41, 59),
			chromeBorder:   ui.RGBA(148, 163, 184, 0.28),
			sidebar:        ui.RGB(248, 250, 252),
			chat:           ui.RGB(255, 255, 255),
			surface:        ui.RGB(255, 255, 255),
			surface2:       ui.RGB(241, 245, 249),
			border:         ui.RGB(226, 232, 240),
			borderStrong:   ui.RGB(203, 213, 225),
			hover:          ui.RGB(241, 245, 249),
			selected:       ui.RGB(226, 232, 240),
			selectedText:   ui.RGB(29, 78, 216),
			ink:            ui.RGB(15, 23, 42),
			mutedInk:       ui.RGB(71, 85, 105),
			tertiaryInk:    ui.RGB(100, 116, 139),
			primary:        ui.RGB(37, 99, 235),
			primaryFg:      ui.RGB(255, 255, 255),
			incoming:       ui.RGB(241, 245, 249),
			own:            ui.RGB(209, 229, 255),
			bubbleBorder:   ui.RGBA(15, 23, 42, 0.06),
			fileCard:       ui.RGB(255, 255, 255),
			fileBorder:     ui.RGB(226, 232, 240),
			success:        ui.RGB(22, 163, 74),
			danger:         ui.RGB(220, 38, 38),
		},
	},
	{
		id:    "pine",
		label: "青松绿",
		variant: themeVariant{
			dark:           false,
			swatchLeft:     ui.RGB(236, 242, 238),
			swatchRight:    ui.RGB(15, 118, 110),
			checkColor:     ui.RGB(255, 255, 255),
			rail:           ui.RGB(236, 242, 238),
			railText:       ui.RGB(70, 99, 87),
			railTextActive: ui.RGB(12, 74, 56),
			railActiveBg:   ui.RGB(212, 232, 220),
			railHoverBg:    ui.RGB(220, 236, 226),
			chromeBorder:   ui.RGB(207, 225, 214),
			sidebar:        ui.RGB(246, 250, 247),
			chat:           ui.RGB(255, 255, 255),
			surface:        ui.RGB(255, 255, 255),
			surface2:       ui.RGB(237, 244, 239),
			border:         ui.RGB(217, 230, 222),
			borderStrong:   ui.RGB(192, 214, 201),
			hover:          ui.RGB(237, 244, 239),
			selected:       ui.RGB(220, 236, 226),
			selectedText:   ui.RGB(15, 92, 70),
			ink:            ui.RGB(16, 36, 29),
			mutedInk:       ui.RGB(70, 99, 87),
			tertiaryInk:    ui.RGB(111, 138, 127),
			primary:        ui.RGB(15, 92, 70),
			primaryFg:      ui.RGB(255, 255, 255),
			incoming:       ui.RGB(241, 247, 243),
			own:            ui.RGB(204, 238, 222),
			bubbleBorder:   ui.RGBA(16, 36, 29, 0.06),
			fileCard:       ui.RGB(255, 255, 255),
			fileBorder:     ui.RGB(217, 230, 222),
			success:        ui.RGB(21, 128, 61),
			danger:         ui.RGB(220, 38, 38),
		},
	},
	{
		id:    "crimson",
		label: "中国红",
		variant: themeVariant{
			dark:           false,
			swatchLeft:     ui.RGB(249, 236, 236),
			swatchRight:    ui.RGB(197, 48, 56),
			checkColor:     ui.RGB(255, 255, 255),
			rail:           ui.RGB(249, 236, 236),
			railText:       ui.RGB(122, 68, 72),
			railTextActive: ui.RGB(159, 29, 38),
			railActiveBg:   ui.RGB(242, 213, 215),
			railHoverBg:    ui.RGB(243, 221, 222),
			chromeBorder:   ui.RGB(235, 210, 212),
			sidebar:        ui.RGB(253, 248, 248),
			chat:           ui.RGB(255, 255, 255),
			surface:        ui.RGB(255, 255, 255),
			surface2:       ui.RGB(249, 240, 240),
			border:         ui.RGB(239, 223, 223),
			borderStrong:   ui.RGB(224, 198, 200),
			hover:          ui.RGB(249, 240, 240),
			selected:       ui.RGB(245, 222, 223),
			selectedText:   ui.RGB(180, 35, 44),
			ink:            ui.RGB(36, 20, 22),
			mutedInk:       ui.RGB(95, 67, 70),
			tertiaryInk:    ui.RGB(143, 112, 115),
			primary:        ui.RGB(197, 48, 56),
			primaryFg:      ui.RGB(255, 255, 255),
			incoming:       ui.RGB(247, 239, 239),
			own:            ui.RGB(252, 218, 220),
			bubbleBorder:   ui.RGBA(159, 29, 38, 0.07),
			fileCard:       ui.RGB(255, 255, 255),
			fileBorder:     ui.RGB(239, 223, 223),
			success:        ui.RGB(22, 163, 74),
			danger:         ui.RGB(197, 48, 56),
		},
	},
	{
		id:    "warm",
		label: "暖玉纸",
		variant: themeVariant{
			dark:           false,
			swatchLeft:     ui.RGB(248, 246, 241),
			swatchRight:    ui.RGB(180, 83, 9),
			checkColor:     ui.RGB(255, 255, 255),
			rail:           ui.RGB(240, 236, 228),
			railText:       ui.RGB(87, 83, 78),
			railTextActive: ui.RGB(28, 25, 23),
			railActiveBg:   ui.RGB(228, 221, 209),
			railHoverBg:    ui.RGB(232, 226, 216),
			chromeBorder:   ui.RGB(223, 216, 204),
			sidebar:        ui.RGB(248, 246, 241),
			chat:           ui.RGB(255, 254, 251),
			surface:        ui.RGB(255, 254, 251),
			surface2:       ui.RGB(243, 239, 232),
			border:         ui.RGB(231, 226, 217),
			borderStrong:   ui.RGB(214, 207, 195),
			hover:          ui.RGB(243, 239, 232),
			selected:       ui.RGB(231, 225, 214),
			selectedText:   ui.RGB(146, 64, 14),
			ink:            ui.RGB(28, 25, 23),
			mutedInk:       ui.RGB(87, 83, 78),
			tertiaryInk:    ui.RGB(120, 113, 108),
			primary:        ui.RGB(180, 83, 9),
			primaryFg:      ui.RGB(255, 255, 255),
			incoming:       ui.RGB(245, 241, 234),
			own:            ui.RGB(246, 222, 192),
			bubbleBorder:   ui.RGBA(28, 25, 23, 0.06),
			fileCard:       ui.RGB(255, 254, 251),
			fileBorder:     ui.RGB(231, 226, 217),
			success:        ui.RGB(21, 128, 61),
			danger:         ui.RGB(220, 38, 38),
		},
	},
}

func presetForID(id string) themePreset {
	for _, p := range themePresets {
		if p.id == id {
			return p
		}
	}
	return themePresets[0]
}

func variantFor(scheme string, dark bool) themeVariant {
	if domain.ValidColorScheme(scheme) {
		if scheme == "light" && dark {
			return presetForID("dark").variant
		}
		return presetForID(scheme).variant
	}
	if dark {
		return presetForID("dark").variant
	}
	return presetForID("light").variant
}

func effectiveThemeScheme(settings domain.Settings) string {
	if domain.ValidColorScheme(settings.ColorScheme) {
		if settings.ColorScheme == "light" && isDarkThemeSetting(settings.Theme) {
			return "dark"
		}
		return settings.ColorScheme
	}
	if isDarkThemeSetting(settings.Theme) {
		return "dark"
	}
	return "light"
}

func schemeLabel(scheme string) string {
	return i18n.T(presetForID(scheme).label)
}

func (v themeVariant) apply(t *ui.Theme) {
	t.Background = v.sidebar
	t.Card = v.surface
	t.CardElevated = v.surface2
	t.Popover = v.surface
	t.Foreground = v.ink
	t.CardForeground = v.ink
	t.PopoverForeground = v.ink
	t.MutedForeground = v.mutedInk
	t.Primary = v.primary
	t.PrimaryForeground = v.primaryFg
	t.Ring = v.primary
	t.Selection = v.selected
	t.SelectionForeground = v.ink
	t.Hover = v.hover
	t.Secondary = v.surface2
	t.Muted = v.surface2
	t.Accent = v.hover
	t.SecondaryForeground = v.ink
	t.AccentForeground = v.ink
	t.Border = v.border
	t.Input = v.borderStrong
	t.Success = v.success
	t.Danger = v.danger
}

func (v themeVariant) toPalette() palette {
	successText, dangerText := ui.RGB(16, 99, 49), ui.RGB(167, 22, 35)
	if v.dark {
		successText, dangerText = v.success, v.danger
	}
	return palette{
		rail:           v.rail,
		railText:       v.railText,
		railTextActive: v.railTextActive,
		railActiveBg:   v.railActiveBg,
		railHoverBg:    v.railHoverBg,
		chromeBorder:   v.chromeBorder,
		sidebar:        v.sidebar,
		chat:           v.chat,
		header:         v.chat,
		border:         v.border,
		hover:          v.hover,
		selected:       v.selected,
		selectedText:   v.selectedText,
		icon:           v.mutedInk,
		secondaryText:  v.mutedInk,
		successText:    successText, dangerText: dangerText,
		mutedAvatar:  v.surface2,
		avatarText:   v.ink,
		incoming:     v.incoming,
		own:          v.own,
		bubbleBorder: v.bubbleBorder,
		fileCard:     v.fileCard,
		fileBorder:   v.fileBorder,
		invite:       v.surface,
		success:      v.success,
		danger:       v.danger,
	}
}

func drawThemeSwatch(v themeVariant, active bool, size float32) {
	radius := size / 2
	ui.Stack().Size(size, size).Radius(radius).Clip().
		Background(v.swatchLeft).Border(1, ui.RGBA(128, 128, 128, 0.30)).
		Children(func() {
			ui.Row().Absolute().Left(radius).Top(0).Size(size-radius, size).Background(v.swatchRight)
			if active {
				ui.Row().Absolute().Left(0).Top(0).Size(size, size).Items(ui.Center).Justify(ui.Center).Children(func() {
					ui.Icon(Check).Size(15, 15).Color(v.checkColor)
				})
			}
		})
}

func drawThemePresetTile(preset themePreset, active bool, colors palette, theme ui.Theme, id gfx.ID, onPick func(string)) {
	bg := colors.fileCard
	border := colors.border
	if active {
		bg = colors.mutedAvatar
		border = theme.Primary
	}
	label := i18n.T(preset.label)
	tile := ui.Column().Grow(1).Basis(0).PadSides(9, 4, 8, 4).Radius(8).
		Items(ui.Center).Justify(ui.Center).Gap(6).
		Background(bg).Border(1, border).
		Hover(ui.Look{}.Background(colors.hover)).
		HitWith(id, label, gfx.HitOptions{Role: gfx.RoleButton, Selected: active, Cursor: gfx.PointerCursorHand}).
		Children(func() {
			drawThemeSwatch(preset.variant, active, 28)
			ui.Text(label).FontSize(textSize(11)).Weight(gfx.WeightMedium).Color(theme.Foreground).Ellipsis()
		})
	if tile.Clicked() {
		onPick(preset.id)
	}
}

// drawThemePresetGrid renders the 6 standalone themes in a single 6-column row
// for wide settings pages, or a 3x2 grid when columns == 3 (e.g. titlebar popover).
func drawThemePresetGrid(activeScheme string, columns int, colors palette, theme ui.Theme, tileIDs []gfx.ID, onPick func(string)) {
	if columns <= 0 {
		columns = len(themePresets)
	}
	ui.Column().FillWidth().Gap(6).Children(func() {
		for start := 0; start < len(themePresets); start += columns {
			end := min(start+columns, len(themePresets))
			ui.Row().FillWidth().Gap(6).Children(func() {
				for idx := start; idx < end; idx++ {
					preset := themePresets[idx]
					var id gfx.ID
					if idx < len(tileIDs) {
						id = tileIDs[idx]
					}
					drawThemePresetTile(preset, activeScheme == preset.id, colors, theme, id, onPick)
				}
			})
		}
	})
}

func (u *UI) applyThemeScheme(scheme string) {
	if !domain.ValidColorScheme(scheme) {
		return
	}
	u.state.Settings.ColorScheme = scheme
	if scheme == "dark" {
		u.state.Settings.Theme = "dark"
	} else {
		u.state.Settings.Theme = "light"
	}
	u.theme = themeForSettings(u.state.Settings)
	u.palette = paletteFor(u.theme, effectiveThemeScheme(u.state.Settings))
	u.textMenu = localizedTextMenuLabels()
	u.submit(domain.Command{Kind: domain.SetSetting, Setting: "color_scheme", Value: scheme})
}

func (u *UI) drawThemePopover(canvas *gfx.Canvas, viewport ui.Rect) {
	if !u.themePopoverOpen || u.lockConcealsShell() {
		u.themePopoverRect = ui.Rect{}
		return
	}
	// Synergy IM style: compact 3x2 standalone theme grid, one-click switch, no separate light/dark toggle.
	const popoverPad = float32(11)
	width := min(viewport.Width-20, max(float32(276), u.theme.Metrics.ScaledText(276)))
	x := u.themeAnchor.Right() - width
	if u.themeAnchor.Width <= 0 {
		x = viewport.Right() - width - 16
	}
	x = min(max(10, x), max(10, viewport.Right()-width-10))
	y := titlebarHeight + 6
	if u.themeAnchor.Bottom() > 0 {
		y = u.themeAnchor.Bottom() + 6
	}
	maxHeight := max(float32(120), viewport.Bottom()-10-y)

	canvas.PushLayer(70)
	defer canvas.PopLayer()
	canvas.HitWithOptions(u.ids.themePopoverDismiss, viewport, i18n.T("关闭主题面板"), gfx.HitOptions{
		Role: gfx.RoleButton, SkipFocus: true, Backdrop: true, PassPrimary: true, PassSecondary: true,
	})
	if u.themeAnchor.Width > 0 && u.themeAnchor.Height > 0 {
		canvas.HitWithOptions(u.ids.themePopoverDismiss, u.themeAnchor, i18n.T("关闭主题面板"), gfx.HitOptions{
			Role: gfx.RoleButton, SkipFocus: true, Backdrop: true, PassSecondary: true,
		})
	}

	activeScheme := effectiveThemeScheme(u.state.Settings)
	var pickedScheme string
	var card ui.Box
	u.dialogPage.Draw(canvas, viewport, func() {
		ui.Stack().Fill().Children(func() {
			card = ui.Column().Absolute().Left(x - viewport.X).Top(y - viewport.Y).
				Width(width).MaxHeight(maxHeight).Pad(popoverPad).Radius(10).
				Background(u.theme.Popover).Border(1, u.palette.border).Shadow(gfx.ShadowMD).
				Draw(func(d *ui.DrawContext) {
					d.Canvas.Block(d.Rect)
				}).
				Children(func() {
					drawThemePresetGrid(activeScheme, 3, u.palette, u.theme, u.ids.themeTiles[:], func(id string) {
						pickedScheme = id
					})
				})
		})
	})
	if card.Valid() {
		u.themePopoverRect = card.Rect()
	}
	if pickedScheme != "" {
		u.applyThemeScheme(pickedScheme)
		canvas.RequestFrame()
		return
	}
	dismissed := canvas.Clicked(u.ids.themePopoverDismiss)
	if event, ok := canvas.PointerOn(u.ids.themePopoverDismiss); ok &&
		event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonSecondary {
		dismissed = true
	}
	if dismissed {
		u.themePopoverOpen = false
		u.themePopoverRect = ui.Rect{}
	}
}

func isDarkThemeSetting(name string) bool {
	return strings.EqualFold(name, "dark")
}
