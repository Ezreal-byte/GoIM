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
	id    string
	label string
	light themeVariant
	dark  themeVariant
}

var themePresets = [5]themePreset{
	{
		id:    "classic",
		label: "经典",
		light: themeVariant{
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
			own:            ui.RGB(239, 246, 255),
			bubbleBorder:   ui.RGBA(9, 9, 11, 0.06),
			fileCard:       ui.RGB(255, 255, 255),
			fileBorder:     ui.RGB(228, 228, 231),
			success:        ui.RGB(22, 163, 74),
			danger:         ui.RGB(220, 38, 38),
		},
		dark: themeVariant{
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
			own:            ui.RGB(29, 53, 87),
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
		light: themeVariant{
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
			own:            ui.RGB(219, 234, 254),
			bubbleBorder:   ui.RGBA(15, 23, 42, 0.06),
			fileCard:       ui.RGB(255, 255, 255),
			fileBorder:     ui.RGB(226, 232, 240),
			success:        ui.RGB(22, 163, 74),
			danger:         ui.RGB(220, 38, 38),
		},
		dark: themeVariant{
			dark:           true,
			swatchLeft:     ui.RGB(6, 13, 27),
			swatchRight:    ui.RGB(59, 130, 246),
			checkColor:     ui.RGB(255, 255, 255),
			rail:           ui.RGB(6, 13, 27),
			railText:       ui.RGB(148, 163, 184),
			railTextActive: ui.RGB(248, 250, 252),
			railActiveBg:   ui.RGB(23, 37, 64),
			railHoverBg:    ui.RGB(18, 30, 52),
			chromeBorder:   ui.RGB(30, 46, 74),
			sidebar:        ui.RGB(11, 19, 36),
			chat:           ui.RGB(15, 23, 42),
			surface:        ui.RGB(20, 31, 54),
			surface2:       ui.RGB(28, 42, 70),
			border:         ui.RGB(34, 51, 84),
			borderStrong:   ui.RGB(51, 74, 117),
			hover:          ui.RGB(24, 38, 66),
			selected:       ui.RGB(30, 48, 82),
			selectedText:   ui.RGB(96, 165, 250),
			ink:            ui.RGB(241, 245, 249),
			mutedInk:       ui.RGB(148, 163, 184),
			tertiaryInk:    ui.RGB(116, 134, 158),
			primary:        ui.RGB(59, 130, 246),
			primaryFg:      ui.RGB(255, 255, 255),
			incoming:       ui.RGB(24, 37, 62),
			own:            ui.RGB(29, 58, 110),
			bubbleBorder:   ui.RGBA(148, 163, 184, 0.14),
			fileCard:       ui.RGB(21, 33, 56),
			fileBorder:     ui.RGB(38, 57, 92),
			success:        ui.RGB(34, 197, 94),
			danger:         ui.RGB(248, 113, 113),
		},
	},
	{
		id:    "pine",
		label: "青松绿",
		light: themeVariant{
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
			own:            ui.RGB(220, 242, 231),
			bubbleBorder:   ui.RGBA(16, 36, 29, 0.06),
			fileCard:       ui.RGB(255, 255, 255),
			fileBorder:     ui.RGB(217, 230, 222),
			success:        ui.RGB(21, 128, 61),
			danger:         ui.RGB(220, 38, 38),
		},
		dark: themeVariant{
			dark:           true,
			swatchLeft:     ui.RGB(8, 20, 16),
			swatchRight:    ui.RGB(16, 185, 129),
			checkColor:     ui.RGB(255, 255, 255),
			rail:           ui.RGB(8, 20, 16),
			railText:       ui.RGB(142, 179, 164),
			railTextActive: ui.RGB(232, 248, 240),
			railActiveBg:   ui.RGB(22, 48, 39),
			railHoverBg:    ui.RGB(17, 38, 31),
			chromeBorder:   ui.RGB(28, 56, 46),
			sidebar:        ui.RGB(13, 28, 22),
			chat:           ui.RGB(16, 34, 27),
			surface:        ui.RGB(21, 43, 35),
			surface2:       ui.RGB(28, 55, 45),
			border:         ui.RGB(32, 62, 51),
			borderStrong:   ui.RGB(48, 86, 72),
			hover:          ui.RGB(24, 50, 41),
			selected:       ui.RGB(29, 61, 49),
			selectedText:   ui.RGB(52, 211, 153),
			ink:            ui.RGB(232, 245, 239),
			mutedInk:       ui.RGB(152, 184, 171),
			tertiaryInk:    ui.RGB(115, 148, 134),
			primary:        ui.RGB(16, 185, 129),
			primaryFg:      ui.RGB(6, 28, 21),
			incoming:       ui.RGB(24, 48, 39),
			own:            ui.RGB(22, 70, 55),
			bubbleBorder:   ui.RGBA(167, 243, 208, 0.12),
			fileCard:       ui.RGB(21, 43, 35),
			fileBorder:     ui.RGB(36, 70, 58),
			success:        ui.RGB(52, 211, 153),
			danger:         ui.RGB(248, 113, 113),
		},
	},
	{
		id:    "crimson",
		label: "中国红",
		light: themeVariant{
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
			own:            ui.RGB(252, 232, 233),
			bubbleBorder:   ui.RGBA(159, 29, 38, 0.07),
			fileCard:       ui.RGB(255, 255, 255),
			fileBorder:     ui.RGB(239, 223, 223),
			success:        ui.RGB(22, 163, 74),
			danger:         ui.RGB(197, 48, 56),
		},
		dark: themeVariant{
			dark:           true,
			swatchLeft:     ui.RGB(136, 19, 29),
			swatchRight:    ui.RGB(220, 38, 38),
			checkColor:     ui.RGB(255, 255, 255),
			rail:           ui.RGB(136, 19, 29),
			railText:       ui.RGB(254, 205, 211),
			railTextActive: ui.RGB(255, 255, 255),
			railActiveBg:   ui.RGB(166, 28, 40),
			railHoverBg:    ui.RGB(153, 25, 36),
			chromeBorder:   ui.RGBA(254, 205, 211, 0.28),
			sidebar:        ui.RGB(20, 13, 15),
			chat:           ui.RGB(18, 14, 16),
			surface:        ui.RGB(28, 20, 23),
			surface2:       ui.RGB(38, 27, 31),
			border:         ui.RGB(54, 34, 39),
			borderStrong:   ui.RGB(79, 48, 56),
			hover:          ui.RGB(38, 26, 30),
			selected:       ui.RGB(56, 26, 33),
			selectedText:   ui.RGB(251, 113, 133),
			ink:            ui.RGB(250, 250, 250),
			mutedInk:       ui.RGB(184, 163, 167),
			tertiaryInk:    ui.RGB(140, 118, 122),
			primary:        ui.RGB(220, 38, 38),
			primaryFg:      ui.RGB(255, 255, 255),
			incoming:       ui.RGB(34, 25, 28),
			own:            ui.RGB(82, 26, 35),
			bubbleBorder:   ui.RGBA(253, 164, 175, 0.14),
			fileCard:       ui.RGB(28, 20, 23),
			fileBorder:     ui.RGB(59, 37, 43),
			success:        ui.RGB(52, 211, 153),
			danger:         ui.RGB(251, 113, 133),
		},
	},
	{
		id:    "warm",
		label: "暖玉纸",
		light: themeVariant{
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
			own:            ui.RGB(245, 230, 211),
			bubbleBorder:   ui.RGBA(28, 25, 23, 0.06),
			fileCard:       ui.RGB(255, 254, 251),
			fileBorder:     ui.RGB(231, 226, 217),
			success:        ui.RGB(21, 128, 61),
			danger:         ui.RGB(220, 38, 38),
		},
		dark: themeVariant{
			dark:           true,
			swatchLeft:     ui.RGB(20, 17, 14),
			swatchRight:    ui.RGB(217, 119, 6),
			checkColor:     ui.RGB(255, 255, 255),
			rail:           ui.RGB(20, 17, 14),
			railText:       ui.RGB(178, 168, 156),
			railTextActive: ui.RGB(250, 246, 240),
			railActiveBg:   ui.RGB(48, 41, 34),
			railHoverBg:    ui.RGB(38, 33, 27),
			chromeBorder:   ui.RGB(56, 48, 40),
			sidebar:        ui.RGB(28, 24, 20),
			chat:           ui.RGB(33, 28, 23),
			surface:        ui.RGB(42, 36, 30),
			surface2:       ui.RGB(54, 46, 38),
			border:         ui.RGB(62, 53, 44),
			borderStrong:   ui.RGB(87, 75, 62),
			hover:          ui.RGB(48, 41, 34),
			selected:       ui.RGB(60, 49, 38),
			selectedText:   ui.RGB(251, 191, 36),
			ink:            ui.RGB(247, 242, 235),
			mutedInk:       ui.RGB(184, 173, 160),
			tertiaryInk:    ui.RGB(145, 134, 122),
			primary:        ui.RGB(217, 119, 6),
			primaryFg:      ui.RGB(255, 255, 255),
			incoming:       ui.RGB(46, 40, 33),
			own:            ui.RGB(74, 52, 28),
			bubbleBorder:   ui.RGBA(253, 230, 138, 0.12),
			fileCard:       ui.RGB(42, 36, 30),
			fileBorder:     ui.RGB(68, 58, 48),
			success:        ui.RGB(52, 211, 153),
			danger:         ui.RGB(248, 113, 113),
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
	preset := presetForID(scheme)
	if dark {
		return preset.dark
	}
	return preset.light
}

func effectiveThemeScheme(settings domain.Settings) string {
	if domain.ValidColorScheme(settings.ColorScheme) {
		return settings.ColorScheme
	}
	return "classic"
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
		secondaryText:  v.tertiaryInk,
		mutedAvatar:    v.surface2,
		avatarText:     v.ink,
		incoming:       v.incoming,
		own:            v.own,
		bubbleBorder:   v.bubbleBorder,
		fileCard:       v.fileCard,
		fileBorder:     v.fileBorder,
		invite:         v.surface,
		success:        v.success,
		danger:         v.danger,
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

func drawThemePresetGrid(activeScheme string, dark bool, colors palette, theme ui.Theme, tileIDs []gfx.ID, onPick func(string)) {
	ui.Row().FillWidth().Gap(6).Children(func() {
		for idx, preset := range themePresets {
			variant := preset.light
			if dark {
				variant = preset.dark
			}
			active := activeScheme == preset.id
			bg := colors.fileCard
			border := colors.border
			if active {
				bg = colors.mutedAvatar
				border = theme.Primary
			}
			var id gfx.ID
			if idx < len(tileIDs) {
				id = tileIDs[idx]
			}
			label := i18n.T(preset.label)
			tile := ui.Column().Grow(1).Basis(0).PadSides(9, 4, 8, 4).Radius(8).
				Items(ui.Center).Justify(ui.Center).Gap(6).
				Background(bg).Border(1, border).
				Hover(ui.Look{}.Background(colors.hover)).
				HitWith(id, label, gfx.HitOptions{Role: gfx.RoleButton, Selected: active}).
				Children(func() {
					drawThemeSwatch(variant, active, 28)
					ui.Text(label).FontSize(textSize(11)).Weight(gfx.WeightMedium).Color(theme.Foreground).Ellipsis()
				})
			if tile.Clicked() {
				onPick(preset.id)
			}
		}
	})
}

func (u *UI) applyThemeMode(mode string) {
	if mode != "light" && mode != "dark" {
		return
	}
	u.state.Settings.Theme = mode
	u.theme = themeForSettings(u.state.Settings)
	u.palette = paletteFor(u.theme, u.state.Settings.ColorScheme)
	u.textMenu = localizedTextMenuLabels()
	u.submit(domain.Command{Kind: domain.SetSetting, Setting: "theme", Value: mode})
}

func (u *UI) applyThemeScheme(scheme string) {
	if !domain.ValidColorScheme(scheme) {
		return
	}
	u.state.Settings.ColorScheme = scheme
	u.theme = themeForSettings(u.state.Settings)
	u.palette = paletteFor(u.theme, u.state.Settings.ColorScheme)
	u.textMenu = localizedTextMenuLabels()
	u.submit(domain.Command{Kind: domain.SetSetting, Setting: "color_scheme", Value: scheme})
}

func (u *UI) drawThemePopover(canvas *gfx.Canvas, viewport ui.Rect) {
	if !u.themePopoverOpen || u.lockConcealsShell() {
		return
	}
	width := min(viewport.Width-20, max(float32(332), u.theme.Metrics.ScaledText(332)))
	modeHeight := max(float32(30), u.theme.Metrics.ScaledText(16)+14)
	tileHeight := max(float32(72), 48+u.theme.Metrics.ScaledText(16))
	height := max(float32(142), 24+modeHeight+10+tileHeight)
	x := u.themeAnchor.Right() - width
	if u.themeAnchor.Width <= 0 {
		x = viewport.Right() - width - 16
	}
	x = min(max(10, x), max(10, viewport.Right()-width-10))
	y := titlebarHeight + 6
	if u.themeAnchor.Bottom() > 0 {
		y = u.themeAnchor.Bottom() + 6
	}
	if y+height > viewport.Bottom()-10 {
		height = max(124, viewport.Bottom()-10-y)
	}
	rect := ui.Rect{X: x, Y: y, Width: width, Height: height}
	canvas.PushLayer(70)
	defer canvas.PopLayer()
	canvas.Hit(u.ids.themePopoverDismiss, viewport)
	canvas.Rounded(ui.Rect{X: rect.X, Y: rect.Y + 4, Width: rect.Width, Height: rect.Height}, 11, gfx.RGBA(0, 0, 0, 0.16))
	canvas.Rounded(rect, 10, u.theme.Popover)
	canvas.RoundedOutline(rect, 10, 1, u.palette.border)

	dark := u.isDark()
	activeScheme := effectiveThemeScheme(u.state.Settings)
	var pickedMode, pickedScheme string
	u.dialogPage.Draw(canvas, rect, func() {
		ui.Column().Fill().Pad(12).Gap(10).Children(func() {
			ui.Row().FillWidth().Height(modeHeight).Items(ui.Center).Gap(8).Children(func() {
				ui.Text(i18n.T("外观主题")).FontSize(textSize(12)).Weight(gfx.WeightSemibold).Muted().Grow(1)
				ui.Row().Height(modeHeight).Pad(3).Radius(8).Background(u.palette.mutedAvatar).Gap(3).Children(func() {
					modes := [2]struct {
						id    gfx.ID
						value string
						label string
						icon  gfx.Icon
					}{
						{u.ids.themeModeLight, "light", i18n.T("明亮"), u.iconSun},
						{u.ids.themeModeDark, "dark", i18n.T("暗黑"), u.iconMoon},
					}
					for _, item := range modes {
						active := (item.value == "dark") == dark
						bg := ui.Color{}
						border := ui.Color{}
						fg := u.palette.secondaryText
						weight := gfx.WeightMedium
						if active {
							bg = u.palette.chat
							border = u.palette.border
							fg = u.theme.Foreground
							weight = gfx.WeightSemibold
						}
						btn := ui.Row().Height(modeHeight-6).PadX(10).Radius(6).Items(ui.Center).Gap(5).
							Background(bg).Border(1, border).Hover(ui.Look{}.Background(u.palette.hover)).
							HitWith(item.id, item.label, gfx.HitOptions{Role: gfx.RoleButton, Selected: active}).
							Children(func() {
								ui.Icon(item.icon).Size(13, 13).Color(fg)
								ui.Text(item.label).FontSize(textSize(11.5)).Weight(weight).Color(fg)
							})
						if btn.Clicked() {
							pickedMode = item.value
						}
					}
				})
			})
			drawThemePresetGrid(activeScheme, dark, u.palette, u.theme, u.ids.themeTiles[:], func(id string) {
				pickedScheme = id
			})
		})
	})
	if pickedMode != "" {
		u.applyThemeMode(pickedMode)
		return
	}
	if pickedScheme != "" {
		u.themePopoverOpen = false
		u.applyThemeScheme(pickedScheme)
		return
	}
	if canvas.Clicked(u.ids.themePopoverDismiss) {
		u.themePopoverOpen = false
	}
}

func isDarkThemeSetting(name string) bool {
	return strings.EqualFold(name, "dark")
}
