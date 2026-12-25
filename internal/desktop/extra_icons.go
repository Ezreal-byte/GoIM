package desktop

import "github.com/vivaui/viva/gfx"

// ChevronUp is a compiled vector icon (Lucide chevron-up).
var ChevronUp = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  2.0,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(18.0, 15.0),
		gfx.LineTo(12.0, 9.0),
		gfx.LineTo(6.0, 15.0),
	},
}

// Heart is a compiled vector icon (Lucide heart).
var Heart = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  2.0,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(19.0, 14.0),
		gfx.CubicTo(20.49, 12.54, 22.0, 10.79, 22.0, 8.5),
		gfx.CubicTo(22.0, 5.42, 19.58, 3.0, 16.5, 3.0),
		gfx.CubicTo(14.74, 3.0, 13.5, 3.5, 12.0, 5.0),
		gfx.CubicTo(10.5, 3.5, 9.26, 3.0, 7.5, 3.0),
		gfx.CubicTo(4.42, 3.0, 2.0, 5.42, 2.0, 8.5),
		gfx.CubicTo(2.0, 10.79, 3.5, 12.54, 5.0, 14.0),
		gfx.LineTo(12.0, 21.0),
		gfx.LineTo(19.0, 14.0),
		gfx.ClosePath(),
	},
}

// ArrowUpToLine is a compiled vector icon (Lucide arrow-up-to-line).
var ArrowUpToLine = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  2.0,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(5.0, 3.0),
		gfx.LineTo(19.0, 3.0),
		gfx.MoveTo(18.0, 13.0),
		gfx.LineTo(12.0, 7.0),
		gfx.LineTo(6.0, 13.0),
		gfx.MoveTo(12.0, 7.0),
		gfx.LineTo(12.0, 21.0),
	},
}
