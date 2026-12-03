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

func (u *UI) stopViewerVideo() {
	u.viewerVideoGen++
	s := &u.surface.viewer
	if s.video != nil {
		_ = s.video.Close()
		s.video = nil
	}
	s.videoPending = false
}

func (u *UI) startViewerVideo(at time.Duration) {
	u.stopViewerVideo()
	s := &u.surface.viewer
	s.videoError = ""
	path := u.viewerPath()
	if path == "" {
		return
	}
	s.videoPending = true
	generation := u.viewerVideoGen
	// Opening a decoder can create native resources and callbacks. Do it
	// in the wake phase, outside the page's paint.
	u.invalidator.Post(func() {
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

func (u *UI) drawViewerVideo(c *gfx.Canvas, stage ui.Rect, theme ui.Theme, muted ui.Color) {
	s := &u.surface.viewer
	area := stage
	area.Height = max(0, area.Height-46)
	if s.video != nil {
		if err := s.video.Err(); err != nil {
			s.videoError = err.Error()
		}
		if s.videoError == "" {
			u.viewerVideoPage.Draw(c, area, func(f ui.C) { video.View(f, i18n.T("播放视频"), s.video).Fill() })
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

func (u *UI) drawVideoControls(c *gfx.Canvas, stage ui.Rect, theme ui.Theme) {
	s := &u.surface.viewer
	ids := u.surface.ids
	colors := paletteFor(theme, u.state.Settings.ColorScheme)
	bar := ui.Rect{X: stage.X, Y: stage.Bottom() - 44, Width: stage.Width, Height: 44}
	c.Fill(bar, colors.rail)
	controlsX := bar.X + 12
	button := func(id gfx.ID, label string, icon gfx.Icon, rotate float32) bool {
		rect := ui.Rect{X: controlsX, Y: bar.Y + 5, Width: 38, Height: 34}
		controlsX += 42
		return viewerTitleButton(c, theme, colors, rect, id, i18n.T(label), icon, gfx.IconTransform{Rotate: rotate}, u.viewerPath() == "" || s.videoPending, false)
	}
	label, icon := "播放视频", Play
	if s.video != nil && s.video.Playing() {
		label, icon = "暂停播放", Pause
	}
	if button(ids.videoPlay, label, icon, 0) {
		u.toggleViewerVideo()
	}
	if button(ids.videoBack, "后退 10 秒", viewerBackIcon, 0) && s.video != nil {
		s.video.Seek(max(0, s.video.Position()-10*time.Second))
	}
	if button(ids.videoForward, "前进 10 秒", viewerBackIcon, math.Pi) && s.video != nil {
		s.video.Seek(s.video.Position() + 10*time.Second)
	}
	seconds := 0
	if s.video != nil {
		seconds = int(s.video.Position().Seconds())
	}
	c.Label(fmt.Sprintf("%02d:%02d", seconds/60, seconds%60), ui.Rect{X: controlsX + 8, Y: bar.Y, Width: 88, Height: bar.Height}, gfx.TextStyle{Size: 13, Color: colors.secondaryText})
}
