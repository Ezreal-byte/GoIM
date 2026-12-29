package desktop

import (
	"fmt"
	"math"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/video"
	"goim/internal/i18n"
)

const videoControlsHeight = float32(72)

var videoPlaybackRates = [...]float64{0.75, 1.0, 1.25, 1.5, 2.0, 3.0}

func effectiveVideoRate(rate float64) float64 {
	if rate <= 0 {
		return 1.0
	}
	return rate
}

func formatVideoDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	total := int(d / time.Second)
	hours := total / 3600
	minutes := (total % 3600) / 60
	seconds := total % 60
	if hours > 0 {
		return fmt.Sprintf("%d:%02d:%02d", hours, minutes, seconds)
	}
	return fmt.Sprintf("%02d:%02d", minutes, seconds)
}

func formatVideoRate(rate float64) string {
	rate = effectiveVideoRate(rate)
	switch {
	case math.Abs(rate-0.75) < 0.01:
		return "0.75x"
	case math.Abs(rate-1.25) < 0.01:
		return "1.25x"
	default:
		return fmt.Sprintf("%.1fx", rate)
	}
}

func (u *UI) stopViewerVideo() {
	u.viewerVideoGen++
	s := &u.surface.viewer
	if s.video != nil {
		_ = s.video.Close()
		s.video = nil
	}
	s.videoPending = false
	s.videoRateMenuOpen = false
	s.videoScrubbing = false
	s.videoScrubPos = 0
}

func (u *UI) startViewerVideo(at time.Duration) {
	u.stopViewerVideo()
	s := &u.surface.viewer
	s.videoError = ""
	if s.videoRate <= 0 {
		s.videoRate = 1.0
	}
	path := u.viewerPath()
	if path == "" {
		return
	}
	s.videoPending = true
	generation := u.viewerVideoGen
	// Opening a decoder can create native resources and callbacks. Do it
	// in the wake phase, outside the page's paint.
	u.postUI(func() {
		if generation != u.viewerVideoGen || !u.surface.viewer.open {
			return
		}
		s := &u.surface.viewer
		s.videoPending = false
		p, err := video.Open(path)
		if err != nil {
			s.videoError = err.Error()
		} else {
			s.video = p
			p.SetVolume(float64(u.state.Settings.VoiceSpeakerVolume) / 100)
			p.SetMuted(s.videoMuted)
			p.SetRate(effectiveVideoRate(s.videoRate))
			if at > 0 {
				p.Seek(at)
			}
			p.Play()
		}
		u.invalidator.Invalidate()
		if u.wakeViewer != nil {
			u.wakeViewer()
		}
	})
}

func (u *UI) toggleViewerVideo() {
	p := u.surface.viewer.video
	if p == nil {
		if !u.surface.viewer.videoPending {
			u.startViewerVideo(0)
		}
		return
	}
	if p.Playing() {
		p.Pause()
	} else {
		p.Play()
	}
}

func (u *UI) seekViewerVideo(target time.Duration) {
	p := u.surface.viewer.video
	if p == nil {
		return
	}
	if target < 0 {
		target = 0
	}
	if dur := p.Duration(); dur > 0 && target > dur {
		target = dur
	}
	p.Seek(target)
}

func (u *UI) setViewerVideoRate(rate float64) {
	s := &u.surface.viewer
	rate = effectiveVideoRate(rate)
	s.videoRate = rate
	if s.video != nil {
		s.video.SetRate(rate)
	}
}

func (u *UI) toggleViewerVideoMute() {
	s := &u.surface.viewer
	s.videoMuted = !s.videoMuted
	if s.video != nil {
		s.video.SetMuted(s.videoMuted)
	}
}

func (u *UI) drawViewerVideo(c *gfx.Canvas, stage ui.Rect, theme ui.Theme, muted ui.Color) {
	s := &u.surface.viewer
	area := stage
	area.Height = max(0, area.Height-(videoControlsHeight+2))
	if s.video != nil {
		if err := s.video.Err(); err != nil {
			s.videoError = err.Error()
		}
		if s.videoError == "" {
			u.viewerVideoPage.Draw(c, area, func() { video.View(i18n.T("播放视频"), s.video).Fill() })
			if s.video.State() != video.Loading && s.video.State() != video.Buffering {
				return
			}
		}
	}
	text := s.videoError
	if text == "" {
		text = i18n.T("正在加载视频…")
		if u.viewerPath() == "" {
			text = i18n.T("视频尚未保存到本机")
		}
	}
	c.LabelCenter(text, area, gfx.TextStyle{Size: 14, Color: muted})
}

func (u *UI) drawVideoControls(c *gfx.Canvas, stage, viewport ui.Rect, theme ui.Theme) {
	s := &u.surface.viewer
	ids := u.surface.ids
	scheme := u.state.Settings.ColorScheme
	if theme.Background.Red < 0.5 && scheme != "dark" {
		scheme = "dark"
	}
	colors := paletteFor(theme, scheme)
	bar := ui.Rect{X: stage.X, Y: stage.Bottom() - videoControlsHeight, Width: stage.Width, Height: videoControlsHeight}
	c.Fill(bar, colors.rail)
	c.Fill(ui.Rect{X: bar.X, Y: bar.Y, Width: bar.Width, Height: 1}, colors.chromeBorder)

	var pos, dur time.Duration
	if s.video != nil {
		dur = s.video.Duration()
		pos = s.video.Position()
		if s.video.Playing() || s.video.State() == video.Loading || s.video.State() == video.Buffering {
			c.RequestFrameIn(100 * time.Millisecond)
		}
	}
	if s.videoScrubbing {
		pos = s.videoScrubPos
	}
	if pos < 0 {
		pos = 0
	}
	if dur > 0 && pos > dur {
		pos = dur
	}

	// Interactive seek progress bar across top row of the control bar.
	trackPad := float32(16)
	trackW := max(bar.Width-trackPad*2, 40)
	trackRect := ui.Rect{X: bar.X + trackPad, Y: bar.Y + 4, Width: trackW, Height: 22}
	canSeek := s.video != nil && dur > 0

	if event, ok := c.PointerOn(ids.videoProgress); ok && canSeek {
		seekFromX := func(x float32) time.Duration {
			ratio := float64(x-trackRect.X) / float64(max(trackRect.Width, 1))
			ratio = min(max(ratio, 0), 1)
			return time.Duration(ratio * float64(dur))
		}
		switch event.Kind {
		case gfx.PointerDown:
			if event.Button == gfx.PointerButtonPrimary {
				s.videoRateMenuOpen = false
				s.videoScrubbing = true
				s.videoScrubPos = seekFromX(event.X)
				pos = s.videoScrubPos
				s.video.Seek(pos)
				c.Consume()
				c.RequestFrame()
			}
		case gfx.PointerMove:
			if s.videoScrubbing {
				s.videoScrubPos = seekFromX(event.X)
				pos = s.videoScrubPos
				s.video.Seek(pos)
				c.Consume()
				c.RequestFrame()
			}
		case gfx.PointerUp:
			if s.videoScrubbing {
				s.videoScrubPos = seekFromX(event.X)
				pos = s.videoScrubPos
				s.video.Seek(pos)
				s.videoScrubbing = false
				c.Consume()
				c.RequestFrame()
			}
		}
	} else if !canSeek && s.videoScrubbing {
		s.videoScrubbing = false
	}
	if s.videoScrubbing && c.Pressed() != ids.videoProgress {
		s.videoScrubbing = false
	}

	progress := float32(0)
	if dur > 0 {
		progress = float32(min(max(float64(pos)/float64(dur), 0), 1))
	}
	hoveredProgress := canSeek && (c.Hovered() == ids.videoProgress || s.videoScrubbing)
	trackH := float32(4)
	if hoveredProgress {
		trackH = 5
	}
	trackY := trackRect.Y + (trackRect.Height-trackH)/2
	trackLine := ui.Rect{X: trackRect.X, Y: trackY, Width: trackRect.Width, Height: trackH}
	trackBg := colors.railText.WithAlpha(0.18)
	c.Rounded(trackLine, trackH/2, trackBg)
	fillW := trackLine.Width * progress
	if fillW > 0 {
		c.Rounded(ui.Rect{X: trackLine.X, Y: trackLine.Y, Width: max(fillW, trackH), Height: trackLine.Height}, trackH/2, theme.Primary)
	}
	if canSeek {
		knobSize := float32(10)
		if hoveredProgress {
			knobSize = 13
		}
		knobX := min(max(trackLine.X+fillW-knobSize/2, trackLine.X-knobSize/2), trackLine.Right()-knobSize/2)
		knobY := trackLine.Y + (trackLine.Height-knobSize)/2
		knobRect := ui.Rect{X: knobX, Y: knobY, Width: knobSize, Height: knobSize}
		c.Rounded(knobRect, knobSize/2, ui.RGB(255, 255, 255))
		c.RoundedBorder(knobRect, knobSize/2, 1.5, theme.Primary, ui.Color{})
	}
	if c.FocusVisible() == ids.videoProgress {
		c.RoundedBorder(trackRect, 4, 1, theme.Ring, ui.Color{})
	}
	progressHint := i18n.T("拖动调整播放进度")
	if canSeek {
		progressHint = formatVideoDuration(pos) + " / " + formatVideoDuration(dur) + " · " + progressHint
	}
	c.HitWithOptions(ids.videoProgress, trackRect, i18n.T("播放进度条"), gfx.HitOptions{
		Role:     gfx.RoleButton,
		Hint:     progressHint,
		Disabled: !canSeek,
		Cursor:   gfx.PointerCursorHand,
	})

	// Bottom controls row: Play/Pause, -10s, +10s, cur/total time ... Speed, Mute.
	rowY := bar.Y + 30
	btnH := float32(34)
	controlsX := bar.X + 12
	button := func(id gfx.ID, label string, icon gfx.Icon, rotate float32, disabled, selected bool) bool {
		rect := ui.Rect{X: controlsX, Y: rowY, Width: 36, Height: btnH}
		controlsX += 40
		return viewerTitleButton(c, theme, colors, rect, id, i18n.T(label), icon, gfx.IconTransform{Rotate: rotate}, disabled, selected)
	}
	noVideo := u.viewerPath() == "" || s.videoPending
	label, icon := "播放视频", Play
	if s.video != nil && s.video.Playing() {
		label, icon = "暂停播放", Pause
	}
	if button(ids.videoPlay, label, icon, 0, noVideo, false) {
		u.toggleViewerVideo()
	}
	if button(ids.videoBack, "后退 10 秒", viewerBackIcon, 0, noVideo || s.video == nil, false) && s.video != nil {
		u.seekViewerVideo(s.video.Position() - 10*time.Second)
	}
	if button(ids.videoForward, "前进 10 秒", viewerBackIcon, math.Pi, noVideo || s.video == nil, false) && s.video != nil {
		u.seekViewerVideo(s.video.Position() + 10*time.Second)
	}

	// Right-aligned speed pill & mute toggle.
	rightX := bar.Right() - 12
	muteRect := ui.Rect{X: rightX - 36, Y: rowY, Width: 36, Height: btnH}
	rightX = muteRect.X - 6
	muteLabel, muteIcon := "静音", u.iconVolume
	if s.videoMuted {
		muteLabel, muteIcon = "取消静音", u.iconVolumeX
	}
	if viewerTitleButton(c, theme, colors, muteRect, ids.videoMute, i18n.T(muteLabel), muteIcon, gfx.IconTransform{}, noVideo, s.videoMuted) {
		u.toggleViewerVideoMute()
	}

	rate := effectiveVideoRate(s.videoRate)
	rateLabel := formatVideoRate(rate)
	speedW := float32(58)
	speedRect := ui.Rect{X: rightX - speedW, Y: rowY + 2, Width: speedW, Height: btnH - 4}
	rightX = speedRect.X - 8
	speedActive := s.videoRateMenuOpen || math.Abs(rate-1.0) >= 0.01
	speedBg := ui.Color{}
	speedFg := colors.railText
	switch {
	case noVideo:
		speedFg = speedFg.Mix(colors.rail, 0.55)
	case c.Pressed() == ids.videoSpeed || speedActive:
		speedBg = colors.railActiveBg
		speedFg = colors.railTextActive
	case c.Hovered() == ids.videoSpeed:
		speedBg = colors.railHoverBg
		speedFg = colors.railTextActive
	}
	if speedBg.Alpha > 0 {
		c.Rounded(speedRect, 6, speedBg)
	}
	c.RoundedBorder(speedRect, 6, 1, colors.chromeBorder, ui.Color{})
	c.LabelCenter(rateLabel, speedRect, gfx.TextStyle{
		Size:   theme.Metrics.ScaledText(12),
		Weight: gfx.WeightMedium,
		Color:  speedFg,
	})
	if c.FocusVisible() == ids.videoSpeed {
		c.RoundedBorder(speedRect, 6, 1, theme.Ring, ui.Color{})
	}
	c.HitWithOptions(ids.videoSpeed, speedRect, i18n.T("播放倍速")+" "+rateLabel, gfx.HitOptions{
		Role:     gfx.RoleButton,
		Hint:     i18n.T("播放倍速"),
		Disabled: noVideo,
		Expanded: s.videoRateMenuOpen,
		Selected: speedActive,
		Cursor:   gfx.PointerCursorHand,
	})
	if !noVideo && c.Clicked(ids.videoSpeed) {
		s.videoRateMenuOpen = !s.videoRateMenuOpen
		if s.videoRateMenuOpen {
			s.menuOpen = false
		}
		c.RequestFrame()
	}

	timeX := controlsX + 8
	timeW := max(rightX-timeX, 0)
	if timeW >= 54 {
		timeText := formatVideoDuration(pos) + " / " + formatVideoDuration(dur)
		c.Label(timeText, ui.Rect{X: timeX, Y: rowY, Width: timeW, Height: btnH}, gfx.TextStyle{
			Size:  theme.Metrics.ScaledText(12.5),
			Color: colors.secondaryText,
		})
	}

	if s.videoRateMenuOpen {
		u.drawVideoRateMenu(c, viewport, speedRect, theme, colors)
	}
}

func (u *UI) drawVideoRateMenu(c *gfx.Canvas, viewport, anchor ui.Rect, theme ui.Theme, colors palette) {
	s := &u.surface.viewer
	ids := u.surface.ids
	itemH := float32(30)
	pad := float32(6)
	menuW := float32(84)
	menuH := float32(len(videoPlaybackRates))*itemH + pad*2
	x := min(max(anchor.Right()-menuW, viewport.X+8), viewport.Right()-menuW-8)
	y := anchor.Y - menuH - 6
	if y < viewport.Y+8 {
		y = min(anchor.Bottom()+6, viewport.Bottom()-menuH-8)
	}
	menuRect := ui.Rect{X: x, Y: y, Width: menuW, Height: menuH}

	c.PushLayer(84)
	defer c.PopLayer()
	c.PushFocusScope(ids.videoSpeedScope)
	defer c.PopFocusScope()
	c.TrapFocus(ids.videoSpeedScope)
	c.ReturnFocus(ids.videoSpeedScope)
	c.HitWithOptions(ids.videoSpeedDismiss, viewport, i18n.T("关闭倍速菜单"), gfx.HitOptions{
		Role: gfx.RoleButton, SkipFocus: true, Backdrop: true,
	})
	c.Block(menuRect)
	c.Rounded(ui.Rect{X: menuRect.X, Y: menuRect.Y + 2, Width: menuRect.Width, Height: menuRect.Height}, 9, ui.RGBA(0, 0, 0, 0.16))
	c.Rounded(menuRect, 8, theme.Popover)
	c.RoundedBorder(menuRect, 8, 1, colors.border, ui.Color{})

	currentRate := effectiveVideoRate(s.videoRate)
	var selectedID gfx.ID
	// Render fastest speed (3.0x) at top down to slowest (0.75x) at bottom.
	for row := 0; row < len(videoPlaybackRates); row++ {
		idx := len(videoPlaybackRates) - 1 - row
		rate := videoPlaybackRates[idx]
		id := ids.videoSpeedRates[idx]
		itemRect := ui.Rect{
			X:      menuRect.X + pad,
			Y:      menuRect.Y + pad + float32(row)*itemH,
			Width:  menuRect.Width - pad*2,
			Height: itemH,
		}
		selected := math.Abs(currentRate-rate) < 0.01
		if selected {
			selectedID = id
		}
		fg := theme.Foreground
		weight := gfx.WeightRegular
		if selected {
			c.Rounded(itemRect, 5, theme.Primary.WithAlpha(0.14))
			fg = theme.Primary
			weight = gfx.WeightSemibold
		} else if c.Hovered() == id || c.FocusVisible() == id {
			c.Rounded(itemRect, 5, colors.hover)
		}
		label := formatVideoRate(rate)
		c.LabelCenter(label, itemRect, gfx.TextStyle{
			Size:   theme.Metrics.ScaledText(12.5),
			Weight: weight,
			Color:  fg,
		})
		c.HitWithOptions(id, itemRect, i18n.T("播放倍速")+" "+label, gfx.HitOptions{
			Role:     gfx.RoleButton,
			Selected: selected,
			Cursor:   gfx.PointerCursorHand,
		})
		if c.Clicked(id) {
			u.setViewerVideoRate(rate)
			s.videoRateMenuOpen = false
			c.RequestFrame()
			return
		}
	}
	if !selectedID.IsZero() {
		c.SetInitialFocus(selectedID)
	}
	if c.Clicked(ids.videoSpeedDismiss) {
		s.videoRateMenuOpen = false
		c.RequestFrame()
	}
}
