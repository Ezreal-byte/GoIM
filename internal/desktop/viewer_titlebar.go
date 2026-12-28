package desktop

import (
	"math"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"goim/internal/i18n"
)

const viewerTitlebarHeight = 40

type viewerMenuIDs struct {
	trigger, scope, dismiss, fit, actual, rotateLeft, copy, save gfx.ID
}

func newViewerMenuIDs(tree *gfx.Tree, dialog gfx.Scope) viewerMenuIDs {
	return viewerMenuIDs{
		trigger:    tree.ID(dialog, "image-viewer-more"),
		scope:      tree.ID(dialog, "image-viewer-menu"),
		dismiss:    tree.ID(dialog, "image-viewer-menu-dismiss"),
		fit:        tree.ID(dialog, "image-viewer-menu-fit"),
		actual:     tree.ID(dialog, "image-viewer-menu-actual"),
		copy:       tree.ID(dialog, "image-viewer-menu-copy"),
		save:       tree.ID(dialog, "viewer-menu-save"),
		rotateLeft: tree.ID(dialog, "image-viewer-menu-rotate-left"),
	}
}

func (u *UI) imageViewerConfig() app.Config {
	theme := themeForSettings(u.state.Settings)
	colors := paletteFor(theme, u.state.Settings.ColorScheme)
	return app.Config{
		Tree: &u.tree, Title: i18n.T("GoIM · 媒体查看"), Class: "GoIM.Desktop", Icon: windowIcon(),
		Width: 920, Height: 680, MinWidth: 640, MinHeight: 310,
		WindowMode: app.WindowCustomTitlebar, TitlebarHeight: viewerTitlebarHeight,
		ClearColor: colorToApp(colors.chat),
		WindowControls: func() app.WindowControlsStyle {
			return windowControlsFor(paletteFor(themeForSettings(u.state.Settings), u.state.Settings.ColorScheme))
		},
		Paint: func(c *gfx.Canvas, size ui.Size) {
			u.drawImageViewer(c, ui.Rect{Width: size.Width, Height: size.Height}, true)
		},
		OnKey: u.imageViewerKey, OnScroll: u.imageViewerWheel,
		OnFullscreen: func(active bool) { u.surface.viewer.fullscreen = active },
		OnDeactivate: func() gfx.EventResult {
			if u.surface.viewer.videoScrubbing || u.surface.viewer.drag {
				u.surface.viewer.videoScrubbing = false
				u.surface.viewer.drag = false
				return gfx.EventResult{Repaint: true}
			}
			return gfx.EventResult{}
		},
	}
}

func (u *UI) drawViewerTitlebar(c *gfx.Canvas, bar, viewport ui.Rect, theme ui.Theme, ids chatSurfaceIDs,
	state *imageViewerState, index, total int, path string) {
	colors := paletteFor(theme, u.state.Settings.ColorScheme)
	c.Fill(bar, colors.rail)
	c.Fill(ui.Rect{X: bar.X, Y: bar.Bottom() - 1, Width: bar.Width, Height: 1}, colors.chromeBorder)

	leading, trailing := c.TitlebarInsets()
	if state.fullscreen {
		leading, trailing = 0, 0
	}
	right := bar.Right() - trailing
	more := ui.Rect{X: right - 40, Y: bar.Y + 4, Width: 34, Height: bar.Height - 8}
	divider := func(x float32) {
		c.Fill(ui.Rect{X: x, Y: bar.Y + 11, Width: 1, Height: bar.Height - 22}, colors.chromeBorder)
	}
	if trailing > 0 {
		divider(right - 18)
		more.X = right - 63
	}

	x := bar.X + leading + 6
	// Groups preserve the reference spacing at ordinary sizes. Fit the slots
	// when the OS constrains the window below its requested minimum.
	const groupSpace = float32(13)
	step := min(float32(40), max((more.X-x-4*groupSpace-6)/9, 0))
	button := func(id gfx.ID, label string, icon gfx.Icon, transform gfx.IconTransform, disabled, selected bool) bool {
		bounds := ui.Rect{X: x + 3, Y: bar.Y + 4, Width: max(step-6, 0), Height: bar.Height - 8}
		x += step
		return viewerTitleButton(c, theme, colors, bounds, id, label, icon, transform, disabled, selected)
	}
	group := func() { divider(x + 6); x += groupSpace }

	if button(ids.viewerPin, i18n.T("置顶图片窗口"), viewerPinIcon, gfx.IconTransform{}, false, state.pinned) && u.pinViewer != nil {
		if u.pinViewer(!state.pinned) {
			state.pinned = !state.pinned
		}
	}
	group()
	if button(ids.viewerPrevious, i18n.T("上一张图片（←）"), viewerBackIcon, gfx.IconTransform{}, index == 0, false) {
		u.navigateImageViewer(-1)
	}
	if button(ids.viewerNext, i18n.T("下一张图片（→）"), viewerBackIcon, gfx.IconTransform{Rotate: float32(math.Pi)}, index+1 >= total, false) {
		u.navigateImageViewer(1)
	}
	group()
	if !u.viewerFile().Video() {
		if button(ids.viewerZoomIn, i18n.T("放大图片"), viewerZoomInIcon, gfx.IconTransform{}, false, false) {
			u.zoomImageViewer(1.25)
		}
		if button(ids.viewerZoomOut, i18n.T("缩小图片"), viewerZoomOutIcon, gfx.IconTransform{}, false, false) {
			u.zoomImageViewer(0.8)
		}
		actual := !state.fit && state.zoom == 1
		sizeAction := i18n.T("实际大小 1:1")
		if actual {
			sizeAction = i18n.T("适应窗口")
		}
		if button(ids.viewerActual, sizeAction, viewerActualIcon, gfx.IconTransform{}, false, actual) {
			if actual {
				u.fitImageViewer()
			} else {
				u.showImageViewerActualSize()
			}
		}
		group()
		if button(ids.viewerRotate, i18n.T("顺时针旋转图片"), viewerRotateIcon, gfx.IconTransform{}, false, false) {
			u.rotateImageViewer(1)
		}
		group()
	}
	if button(ids.viewerFullscreen, i18n.T("切换全屏"), viewerFullscreenIcon, gfx.IconTransform{}, false, state.fullscreen) && u.fullscreenViewer != nil {
		if u.fullscreenViewer(!state.fullscreen) {
			state.fullscreen = !state.fullscreen
		}
	}
	saveLabel := "保存原图"
	if u.viewerFile().Video() {
		saveLabel = "视频另存为"
	}
	if button(ids.viewerSave, i18n.T(saveLabel), viewerSaveIcon, gfx.IconTransform{}, path == "", false) && u.saveViewer != nil {
		u.saveViewer(path)
	}

	if !state.menuOpen && !state.fullscreen && more.X > x {
		c.MoveRegion(ui.Rect{X: x, Y: bar.Y, Width: more.X - x, Height: bar.Height})
	}
	if viewerTitleButton(c, theme, colors, more, ids.viewerMenu.trigger, i18n.T("媒体查看选项"), MoreHorizontal, gfx.IconTransform{}, false, state.menuOpen) {
		state.menuAtPointer = false
		state.menuOpen = !state.menuOpen
	}
	if state.menuOpen {
		u.drawViewerOptions(c, viewport, more, theme, ids.viewerMenu, state)
	}
}

func viewerTitleButton(c *gfx.Canvas, theme ui.Theme, colors palette, bounds ui.Rect, id gfx.ID, label string,
	icon gfx.Icon, transform gfx.IconTransform, disabled, selected bool) bool {
	if bounds.Width <= 0 || bounds.Height <= 0 {
		return false
	}
	tint := colors.railText
	switch {
	case disabled:
		tint = tint.Mix(colors.rail, 0.55)
	case c.Pressed() == id:
		c.Rounded(bounds, 5, colors.railActiveBg)
		tint = colors.railTextActive
	case selected:
		c.Rounded(bounds, 5, colors.railActiveBg)
		tint = colors.railTextActive
	case c.Hovered() == id:
		c.Rounded(bounds, 5, colors.railHoverBg)
		tint = colors.railTextActive
	}
	if c.FocusVisible() == id {
		c.RoundedOutline(bounds, 5, 1, theme.Ring)
	}
	edge := min(18, bounds.Width-2, bounds.Height-2)
	if edge > 0 {
		c.DrawIconTransformed(icon, ui.Rect{X: bounds.X + (bounds.Width-edge)/2, Y: bounds.Y + (bounds.Height-edge)/2, Width: edge, Height: edge}, tint, transform)
	}
	c.HitWithOptions(id, bounds, label, gfx.HitOptions{
		Role: gfx.RoleButton, Hint: label, Disabled: disabled, Selected: selected,
	})
	return !disabled && c.Clicked(id)
}

func (u *UI) drawViewerOptions(c *gfx.Canvas, viewport, anchor ui.Rect, theme ui.Theme, ids viewerMenuIDs, state *imageViewerState) {
	video := u.viewerFile().Video()
	height := float32(172)
	if video {
		height = 44
	}
	align := components.OverlayAlignEnd
	if state.menuAtPointer {
		anchor = state.menuAt
		align = components.OverlayAlignStart
	}
	bounds, side := components.PlaceOverlay(anchor, ui.Size{Width: 218, Height: height}, viewport, components.OverlayPlacement{Align: align, SideOffset: 4, Margin: 6})
	menu := components.BeginContextMenu(c, theme, bounds, components.ContextMenuOptions{
		Layer: 83, Scope: ids.scope, DismissID: ids.dismiss, Side: side, Viewport: viewport,
	})
	copyReady := !video && bitmapReady(state.original) && state.originalPath == u.viewerPath() && state.originalTurn == state.rotation && !u.viewerCopying.Load()
	if !video {
		menu.AddItem(components.ContextMenuItem{ID: ids.copy, Label: i18n.T("复制"), Icon: Copy, Disabled: !copyReady})
		menu.AddItem(components.ContextMenuItem{ID: ids.fit, Label: i18n.T("适应窗口")})
		menu.AddItem(components.ContextMenuItem{ID: ids.actual, Label: i18n.T("实际大小 1:1")})
		menu.AddItem(components.ContextMenuItem{ID: ids.rotateLeft, Label: i18n.T("逆时针旋转图片")})
	}
	label := "保存原图"
	if video {
		label = "视频另存为"
	}
	menu.AddItem(components.ContextMenuItem{ID: ids.save, Label: i18n.T(label), Disabled: u.viewerPath() == "" || u.saveViewer == nil})
	menu.End()
	switch {
	case c.Clicked(ids.copy) && copyReady:
		u.copyViewerToClipboard(state.original)
	case c.Clicked(ids.save):
		if u.saveViewer != nil {
			u.saveViewer(u.viewerPath())
		}
	case c.Clicked(ids.fit):
		u.fitImageViewer()
	case c.Clicked(ids.actual):
		u.showImageViewerActualSize()
	case c.Clicked(ids.rotateLeft):
		u.rotateImageViewer(-1)
	case c.Clicked(ids.dismiss):
	default:
		return
	}
	state.menuOpen = false
	c.RequestFocus(ids.trigger)
}

func viewerLineIcon(commands ...gfx.PathCommand) gfx.Icon {
	return gfx.Icon{ViewBox: 24, Stroke: 1.55, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: commands}
}

func viewerMagnifier(plus bool) gfx.Icon {
	commands := []gfx.PathCommand{
		gfx.MoveTo(18, 10), gfx.CubicTo(18, 14.4, 14.4, 18, 10, 18), gfx.CubicTo(5.6, 18, 2, 14.4, 2, 10),
		gfx.CubicTo(2, 5.6, 5.6, 2, 10, 2), gfx.CubicTo(14.4, 2, 18, 5.6, 18, 10), gfx.ClosePath(),
		gfx.MoveTo(16, 16), gfx.LineTo(22, 22), gfx.MoveTo(6.5, 10), gfx.LineTo(13.5, 10),
	}
	if plus {
		commands = append(commands, gfx.MoveTo(10, 6.5), gfx.LineTo(10, 13.5))
	}
	return viewerLineIcon(commands...)
}

var (
	viewerPinIcon     = viewerLineIcon(Pin.Commands...)
	viewerBackIcon    = viewerLineIcon(gfx.MoveTo(21, 12), gfx.LineTo(3, 12), gfx.MoveTo(10.5, 4.5), gfx.LineTo(3, 12), gfx.LineTo(10.5, 19.5))
	viewerZoomInIcon  = viewerMagnifier(true)
	viewerZoomOutIcon = viewerMagnifier(false)
	viewerActualIcon  = viewerLineIcon(
		gfx.MoveTo(1, 3), gfx.LineTo(23, 3), gfx.LineTo(23, 21), gfx.LineTo(1, 21), gfx.ClosePath(),
		gfx.MoveTo(7, 9), gfx.LineTo(7, 15), gfx.MoveTo(12, 10), gfx.LineTo(12, 10.4),
		gfx.MoveTo(12, 13.6), gfx.LineTo(12, 14), gfx.MoveTo(17, 9), gfx.LineTo(17, 15))
	viewerRotateIcon = viewerLineIcon(
		gfx.MoveTo(6, 8), gfx.LineTo(22, 8), gfx.LineTo(22, 20), gfx.LineTo(6, 20), gfx.ClosePath(),
		gfx.MoveTo(1, 8), gfx.CubicTo(1, 4.8, 3, 2.5, 8.5, 2.5), gfx.LineTo(10, 2.5),
		gfx.MoveTo(7.4, 0.4), gfx.LineTo(10.4, 2.5), gfx.LineTo(7.4, 5))
	viewerFullscreenIcon = viewerLineIcon(
		gfx.MoveTo(8, 2), gfx.LineTo(2, 2), gfx.LineTo(2, 8), gfx.MoveTo(16, 2), gfx.LineTo(22, 2), gfx.LineTo(22, 8),
		gfx.MoveTo(2, 16), gfx.LineTo(2, 22), gfx.LineTo(8, 22), gfx.MoveTo(16, 22), gfx.LineTo(22, 22), gfx.LineTo(22, 16),
		gfx.MoveTo(7, 17), gfx.LineTo(17, 7), gfx.MoveTo(13, 7), gfx.LineTo(17, 7), gfx.LineTo(17, 11),
		gfx.MoveTo(7, 13), gfx.LineTo(7, 17), gfx.LineTo(11, 17))
	viewerSaveIcon = viewerLineIcon(
		gfx.MoveTo(7, 5), gfx.LineTo(4.2, 5), gfx.QuadTo(3, 5, 3, 6.2), gfx.LineTo(3, 20),
		gfx.QuadTo(3, 21.4, 4.4, 21.4), gfx.LineTo(19.6, 21.4), gfx.QuadTo(21, 21.4, 21, 20), gfx.LineTo(21, 6.2),
		gfx.QuadTo(21, 5, 19.8, 5), gfx.LineTo(17, 5),
		gfx.MoveTo(12, 1), gfx.LineTo(12, 16), gfx.MoveTo(7.5, 11.5), gfx.LineTo(12, 16), gfx.LineTo(16.5, 11.5))
)
