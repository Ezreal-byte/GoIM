package desktop

import (
	"context"
	"math"
	"time"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"

	"goim/internal/domain"
	"goim/internal/i18n"
)

// nudgeIcon is a compact vibrating-window glyph for the direct-chat toolbar.
var nudgeIcon = gfx.Icon{
	ViewBox: 24, Stroke: 2, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		// Inner window frame
		gfx.MoveTo(8, 5), gfx.LineTo(16, 5),
		gfx.CubicTo(17.1, 5, 18, 5.9, 18, 7),
		gfx.LineTo(18, 17),
		gfx.CubicTo(18, 18.1, 17.1, 19, 16, 19),
		gfx.LineTo(8, 19),
		gfx.CubicTo(6.9, 19, 6, 18.1, 6, 17),
		gfx.LineTo(6, 7),
		gfx.CubicTo(6, 5.9, 6.9, 5, 8, 5),
		// Left vibration wave
		gfx.MoveTo(3, 8.5), gfx.LineTo(2, 10.5), gfx.LineTo(3, 12.5), gfx.LineTo(2, 14.5), gfx.LineTo(3, 15.5),
		// Right vibration wave
		gfx.MoveTo(21, 8.5), gfx.LineTo(22, 10.5), gfx.LineTo(21, 12.5), gfx.LineTo(22, 14.5), gfx.LineTo(21, 15.5),
	},
}

func (u *UI) sendNudge(conversationID, peerID string) {
	u.submit(domain.Command{
		Kind:           domain.SendNudge,
		ConversationID: conversationID,
		PeerID:         peerID,
		OnResult: func(err error) {
			if err != nil {
				u.invalidator.Post(func() {
					u.showToast(i18n.T("窗口抖动"), i18n.T(err.Error()), components.ToastWarning)
				})
			}
		},
	})
}

type nudgeWindowTarget interface {
	Frame() (gfx.Rect, bool)
	SetPosition(x, y int) error
	Hidden() bool
	Minimized() bool
	Maximized() bool
	Fullscreen() bool
	RequestAttention() error
}

// 8-step damped window oscillation over 320ms (40ms per step), strictly ending at (0, 0).
var nudgeShakeOffsets = [][2]int{
	{9, 0},
	{-9, 0},
	{7, -3},
	{-7, 3},
	{4, 0},
	{-4, 0},
	{2, 0},
	{0, 0},
}

const defaultNudgeStepInterval = 40 * time.Millisecond

func (r *desktopRuntime) stopWindowShake() {
	r.nudgeMu.Lock()
	cancel := r.nudgeCancel
	r.nudgeCancel = nil
	r.nudgeActive = false
	r.nudgeTarget = nil
	r.nudgeMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (r *desktopRuntime) handleNudgeEvent(s domain.State, locked bool) {
	ev := s.NudgeEvent
	if ev.Sequence == 0 || ev.Sequence <= r.lastNudgeSeq {
		return
	}
	r.lastNudgeSeq = ev.Sequence
	if locked {
		return
	}
	conv := s.Conversation(ev.ConversationID)
	if conv.Muted || conv.Hidden {
		return
	}
	if s.Settings.Sound && !s.VoiceCall.Live() {
		r.playMessageChime(s.Settings)
	}
	var target nudgeWindowTarget = r.window
	if detached := r.conversationWindows[ev.ConversationID]; detached != nil && detached.window != nil {
		target = detached.window
	}
	r.shakeOrAttention(target)
}

func (r *desktopRuntime) shakeOrAttention(target nudgeWindowTarget) {
	if target == nil {
		return
	}
	if target.Hidden() || target.Minimized() || target.Maximized() || target.Fullscreen() {
		_ = target.RequestAttention()
		return
	}

	var baseX, baseY int
	r.nudgeMu.Lock()
	reuseBase := r.nudgeActive && r.nudgeTarget == target
	if reuseBase {
		baseX, baseY = r.nudgeBaseX, r.nudgeBaseY
	}
	prevCancel := r.nudgeCancel
	r.nudgeCancel = nil
	r.nudgeActive = false
	r.nudgeTarget = nil
	r.nudgeMu.Unlock()
	if prevCancel != nil {
		prevCancel()
	}

	if !reuseBase {
		origin, ok := target.Frame()
		if !ok {
			_ = target.RequestAttention()
			return
		}
		baseX = int(math.Round(float64(origin.X)))
		baseY = int(math.Round(float64(origin.Y)))
	}

	firstX := baseX + nudgeShakeOffsets[0][0]
	firstY := baseY + nudgeShakeOffsets[0][1]
	if err := target.SetPosition(firstX, firstY); err != nil {
		_ = target.RequestAttention()
		return
	}

	parent := r.screenshotContext
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	r.nudgeMu.Lock()
	r.nudgeGeneration++
	gen := r.nudgeGeneration
	r.nudgeCancel = cancel
	r.nudgeActive = true
	r.nudgeTarget = target
	r.nudgeBaseX = baseX
	r.nudgeBaseY = baseY
	r.nudgeMu.Unlock()

	interval := r.nudgeStepInterval
	if interval <= 0 {
		interval = defaultNudgeStepInterval
	}

	go func() {
		defer func() {
			cancel()
			r.nudgeMu.Lock()
			if r.nudgeGeneration == gen {
				r.nudgeActive = false
				r.nudgeTarget = nil
				r.nudgeCancel = nil
			}
			r.nudgeMu.Unlock()
		}()
		timer := time.NewTimer(interval)
		defer timer.Stop()
		prevX, prevY := firstX, firstY
		for _, offset := range nudgeShakeOffsets[1:] {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
			if target.Hidden() || target.Minimized() || target.Maximized() || target.Fullscreen() {
				return
			}
			if cur, ok := target.Frame(); ok {
				dx := math.Abs(float64(cur.X) - float64(prevX))
				dy := math.Abs(float64(cur.Y) - float64(prevY))
				if dx > 24 || dy > 24 {
					// User dragged the window during shake: stop immediately without pulling it back.
					return
				}
			}
			nextX := baseX + offset[0]
			nextY := baseY + offset[1]
			if err := target.SetPosition(nextX, nextY); err != nil {
				return
			}
			prevX, prevY = nextX, nextY
			timer.Reset(interval)
		}
	}()
}
