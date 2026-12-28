package desktop

import (
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
	"goim/internal/i18n"
)

// Compiled Lucide vector icons for group robots.

var robotIconBot = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  2.0,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(12.0, 8.0),
		gfx.LineTo(12.0, 4.0),
		gfx.LineTo(8.0, 4.0),
		gfx.MoveTo(6.0, 8.0),
		gfx.LineTo(18.0, 8.0),
		gfx.CubicTo(19.1046, 8.0, 20.0, 8.89543, 20.0, 10.0),
		gfx.LineTo(20.0, 18.0),
		gfx.CubicTo(20.0, 19.1046, 19.1046, 20.0, 18.0, 20.0),
		gfx.LineTo(6.0, 20.0),
		gfx.CubicTo(4.89543, 20.0, 4.0, 19.1046, 4.0, 18.0),
		gfx.LineTo(4.0, 10.0),
		gfx.CubicTo(4.0, 8.89543, 4.89543, 8.0, 6.0, 8.0),
		gfx.ClosePath(),
		gfx.MoveTo(2.0, 14.0),
		gfx.LineTo(4.0, 14.0),
		gfx.MoveTo(20.0, 14.0),
		gfx.LineTo(22.0, 14.0),
		gfx.MoveTo(15.0, 13.0),
		gfx.LineTo(15.0, 15.0),
		gfx.MoveTo(9.0, 13.0),
		gfx.LineTo(9.0, 15.0),
	},
}

var robotIconBell = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  2.0,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(10.268, 21.0),
		gfx.CubicTo(10.6253, 21.6188, 11.2855, 22.0, 12.0, 22.0),
		gfx.CubicTo(12.7145, 22.0, 13.3747, 21.6188, 13.732, 21.0),
		gfx.MoveTo(3.262, 15.326),
		gfx.CubicTo(2.995, 15.619, 2.926, 16.042, 3.086, 16.404),
		gfx.CubicTo(3.246, 16.766, 3.604, 17.0, 4.0, 17.0),
		gfx.LineTo(20.0, 17.0),
		gfx.CubicTo(20.396, 17.0, 20.754, 16.766, 20.914, 16.404),
		gfx.CubicTo(21.074, 16.042, 21.005, 15.619, 20.738, 15.326),
		gfx.CubicTo(19.41, 13.956, 18.0, 12.499, 18.0, 8.0),
		gfx.CubicTo(18.0, 4.686, 15.314, 2.0, 12.0, 2.0),
		gfx.CubicTo(8.686, 2.0, 6.0, 4.686, 6.0, 8.0),
		gfx.CubicTo(6.0, 12.499, 4.59, 13.956, 3.262, 15.326),
		gfx.ClosePath(),
	},
}

var robotIconRocket = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  2.0,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(4.5, 16.5),
		gfx.CubicTo(3.0, 17.76, 2.5, 21.5, 2.5, 21.5),
		gfx.CubicTo(2.5, 21.5, 6.24, 21.0, 7.5, 19.5),
		gfx.CubicTo(8.21, 18.66, 8.2, 17.37, 7.41, 16.59),
		gfx.CubicTo(6.63, 15.8, 5.34, 15.79, 4.5, 16.5),
		gfx.ClosePath(),
		gfx.MoveTo(12.0, 15.0),
		gfx.LineTo(9.0, 12.0),
		gfx.CubicTo(9.53, 10.62, 10.2, 9.3, 11.0, 8.06),
		gfx.CubicTo(13.17, 4.7, 16.5, 2.0, 21.5, 2.5),
		gfx.CubicTo(22.0, 7.5, 19.3, 10.83, 15.94, 13.0),
		gfx.CubicTo(14.7, 13.8, 13.38, 14.47, 12.0, 15.0),
		gfx.ClosePath(),
		gfx.MoveTo(9.0, 12.0),
		gfx.LineTo(4.0, 12.0),
		gfx.CubicTo(4.0, 12.0, 4.55, 8.97, 6.0, 8.0),
		gfx.CubicTo(7.62, 6.92, 11.0, 8.0, 11.0, 8.0),
		gfx.MoveTo(12.0, 15.0),
		gfx.LineTo(12.0, 20.0),
		gfx.CubicTo(12.0, 20.0, 15.03, 19.45, 16.0, 18.0),
		gfx.CubicTo(17.08, 16.38, 16.0, 13.0, 16.0, 13.0),
	},
}

var robotIconActivity = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  2.0,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(22.0, 12.0),
		gfx.LineTo(18.0, 12.0),
		gfx.LineTo(15.0, 21.0),
		gfx.LineTo(9.0, 3.0),
		gfx.LineTo(6.0, 12.0),
		gfx.LineTo(2.0, 12.0),
	},
}

var robotIconTerminal = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  2.0,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(4.0, 17.0),
		gfx.LineTo(10.0, 11.0),
		gfx.LineTo(4.0, 5.0),
		gfx.MoveTo(12.0, 19.0),
		gfx.LineTo(20.0, 19.0),
	},
}

var robotIconKeyRound = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  2.0,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(2.586, 17.414),
		gfx.CubicTo(2.211, 17.789, 2.0, 18.298, 2.0, 18.828),
		gfx.LineTo(2.0, 21.0),
		gfx.CubicTo(2.0, 21.552, 2.448, 22.0, 3.0, 22.0),
		gfx.LineTo(6.0, 22.0),
		gfx.LineTo(6.0, 19.0),
		gfx.LineTo(9.0, 19.0),
		gfx.LineTo(9.0, 16.0),
		gfx.LineTo(11.35, 16.0),
		gfx.LineTo(12.168, 15.182),
		gfx.CubicTo(13.694, 15.966, 15.552, 16.063, 17.248, 15.323),
		gfx.CubicTo(19.997, 14.122, 21.563, 11.158, 20.916, 8.227),
		gfx.CubicTo(20.268, 5.296, 17.619, 3.255, 14.622, 3.384),
		gfx.CubicTo(11.624, 3.513, 9.164, 5.774, 8.774, 8.748),
		gfx.CubicTo(8.567, 10.33, 8.953, 11.883, 9.754, 13.151),
		gfx.LineTo(2.586, 17.414),
		gfx.ClosePath(),
		gfx.MoveTo(16.5, 7.5),
		gfx.LineTo(16.51, 7.5),
	},
}

var robotIconEyeOff = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  2.0,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(10.733, 5.076),
		gfx.CubicTo(11.151, 5.026, 11.574, 5.0, 12.0, 5.0),
		gfx.CubicTo(17.0, 5.0, 20.5, 8.5, 22.0, 12.0),
		gfx.CubicTo(21.39, 13.42, 20.49, 14.79, 19.34, 15.93),
		gfx.MoveTo(14.084, 14.158),
		gfx.CubicTo(13.529, 14.687, 12.785, 15.0, 12.0, 15.0),
		gfx.CubicTo(10.343, 15.0, 9.0, 13.657, 9.0, 12.0),
		gfx.CubicTo(9.0, 11.215, 9.313, 10.471, 9.842, 9.916),
		gfx.MoveTo(17.479, 17.499),
		gfx.CubicTo(15.869, 18.461, 13.997, 19.0, 12.0, 19.0),
		gfx.CubicTo(7.0, 19.0, 3.5, 15.5, 2.0, 12.0),
		gfx.CubicTo(2.976, 9.723, 4.651, 7.721, 6.798, 6.453),
		gfx.MoveTo(2.0, 2.0),
		gfx.LineTo(22.0, 22.0),
	},
}

type robotIconOption struct {
	key   string
	label string
	icon  gfx.Icon
}

var robotIconOptions = [...]robotIconOption{
	{key: "bot", label: "机器人", icon: robotIconBot},
	{key: "bell", label: "通知", icon: robotIconBell},
	{key: "shield", label: "告警", icon: Shield},
	{key: "rocket", label: "发布", icon: robotIconRocket},
	{key: "activity", label: "监控", icon: robotIconActivity},
	{key: "terminal", label: "脚本", icon: robotIconTerminal},
}

func robotAvatarIcon(key string) gfx.Icon {
	norm := domain.NormalizeRobotIcon(key)
	for _, opt := range robotIconOptions {
		if opt.key == norm {
			return opt.icon
		}
	}
	return robotIconBot
}

func robotIconLabel(key string) string {
	norm := domain.NormalizeRobotIcon(key)
	for _, opt := range robotIconOptions {
		if opt.key == norm {
			return i18n.T(opt.label)
		}
	}
	return i18n.T("机器人")
}

func robotHexColor(hexStr string, fallback ui.Color) ui.Color {
	s := strings.TrimSpace(hexStr)
	if len(s) != 7 || s[0] != '#' {
		return fallback
	}
	r, errR := strconv.ParseUint(s[1:3], 16, 8)
	g, errG := strconv.ParseUint(s[3:5], 16, 8)
	b, errB := strconv.ParseUint(s[5:7], 16, 8)
	if errR != nil || errG != nil || errB != nil {
		return fallback
	}
	return ui.RGB(uint8(r), uint8(g), uint8(b))
}

func robotCardThemeColor(theme string, fallback ui.Color) ui.Color {
	switch domain.NormalizeRobotCardTheme(theme) {
	case "info":
		return ui.RGB(37, 99, 235)
	case "success":
		return ui.RGB(22, 163, 74)
	case "warning":
		return ui.RGB(217, 119, 6)
	case "danger":
		return ui.RGB(220, 38, 38)
	default:
		return fallback
	}
}
