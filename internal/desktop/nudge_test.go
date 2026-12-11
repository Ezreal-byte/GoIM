package desktop

import (
	"sync"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"goim/internal/domain"
)

type fakeNudgeWindow struct {
	mu          sync.Mutex
	frame       gfx.Rect
	hasFrame    bool
	hidden      bool
	minimized   bool
	maximized   bool
	fullscreen  bool
	setPosErr   error
	positions   [][2]int
	attentioned int
}

func (w *fakeNudgeWindow) Frame() (gfx.Rect, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.frame, w.hasFrame
}

func (w *fakeNudgeWindow) SetPosition(x, y int) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.setPosErr != nil {
		return w.setPosErr
	}
	w.positions = append(w.positions, [2]int{x, y})
	w.frame.X = float32(x)
	w.frame.Y = float32(y)
	return nil
}

func (w *fakeNudgeWindow) Hidden() bool     { w.mu.Lock(); defer w.mu.Unlock(); return w.hidden }
func (w *fakeNudgeWindow) Minimized() bool  { w.mu.Lock(); defer w.mu.Unlock(); return w.minimized }
func (w *fakeNudgeWindow) Maximized() bool  { w.mu.Lock(); defer w.mu.Unlock(); return w.maximized }
func (w *fakeNudgeWindow) Fullscreen() bool { w.mu.Lock(); defer w.mu.Unlock(); return w.fullscreen }
func (w *fakeNudgeWindow) RequestAttention() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.attentioned++
	return nil
}

func TestWindowShakeTrajectoryAndFallbacks(t *testing.T) {
	t.Run("normal visible window completes damped shake and restores origin", func(t *testing.T) {
		target := &fakeNudgeWindow{
			frame:    gfx.Rect{X: 200, Y: 150, Width: 960, Height: 640},
			hasFrame: true,
		}
		r := &desktopRuntime{nudgeStepInterval: 2 * time.Millisecond}
		defer r.stopWindowShake()
		r.shakeOrAttention(target)

		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			target.mu.Lock()
			count := len(target.positions)
			target.mu.Unlock()
			if count == len(nudgeShakeOffsets) {
				break
			}
			time.Sleep(2 * time.Millisecond)
		}
		target.mu.Lock()
		got := append([][2]int(nil), target.positions...)
		att := target.attentioned
		target.mu.Unlock()
		if att != 0 {
			t.Fatalf("unexpected fallback RequestAttention count = %d", att)
		}
		if len(got) != len(nudgeShakeOffsets) {
			t.Fatalf("shake steps = %d, want %d (%v)", len(got), len(nudgeShakeOffsets), got)
		}
		for i, off := range nudgeShakeOffsets {
			want := [2]int{200 + off[0], 150 + off[1]}
			if got[i] != want {
				t.Fatalf("step %d = %v, want %v", i, got[i], want)
			}
		}
	})

	for _, tc := range []struct {
		name   string
		mutate func(*fakeNudgeWindow)
	}{
		{"maximized", func(w *fakeNudgeWindow) { w.maximized = true }},
		{"fullscreen", func(w *fakeNudgeWindow) { w.fullscreen = true }},
		{"minimized", func(w *fakeNudgeWindow) { w.minimized = true }},
		{"hidden", func(w *fakeNudgeWindow) { w.hidden = true }},
		{"wayland_unsupported", func(w *fakeNudgeWindow) { w.setPosErr = app.ErrUnsupported }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := &fakeNudgeWindow{frame: gfx.Rect{X: 100, Y: 100, Width: 800, Height: 600}, hasFrame: true}
			tc.mutate(target)
			r := &desktopRuntime{nudgeStepInterval: time.Millisecond}
			defer r.stopWindowShake()
			r.shakeOrAttention(target)
			if len(target.positions) != 0 || target.attentioned != 1 {
				t.Fatalf("fallback failed: positions=%v attention=%d", target.positions, target.attentioned)
			}
		})
	}
}

func TestNudgeToolbarButtonSubmitsSendNudge(t *testing.T) {
	state := voiceUIState(t, domain.VoiceCall{})
	state.Peers[0].Online = true
	state.Peers[0].NudgeSupported = true
	state.Conversations[1].Opened = true
	h := newShellTestHarness(t, state)
	h.ui.selected = "conv-alice"
	h.ui.invalidator.Invalidate()
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}

	btn, ok := h.findHit(h.ui.ids.chatHeaderNudge)
	if !ok {
		t.Fatal("nudge button is missing for supported direct chat")
	}
	h.clickHit(btn)
	cmd := h.lastCommand()
	if cmd.Kind != domain.SendNudge || cmd.ConversationID != "conv-alice" || cmd.PeerID != state.Peers[0].ID {
		t.Fatalf("unexpected nudge command: %+v", cmd)
	}
}

func TestWindowShakeBackToBackPreservesTrueOrigin(t *testing.T) {
	target := &fakeNudgeWindow{
		frame:    gfx.Rect{X: 300, Y: 220, Width: 960, Height: 640},
		hasFrame: true,
	}
	r := &desktopRuntime{nudgeStepInterval: 10 * time.Millisecond}
	defer r.stopWindowShake()

	// Start first shake (immediately moves to 309, 220), then immediately trigger second shake mid-flight.
	r.shakeOrAttention(target)
	r.shakeOrAttention(target)

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		r.nudgeMu.Lock()
		active := r.nudgeActive
		r.nudgeMu.Unlock()
		if !active {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	final, _ := target.Frame()
	if final.X != 300 || final.Y != 220 {
		t.Fatalf("back-to-back shake drifted from true origin: got (%v, %v), want (300, 220)", final.X, final.Y)
	}
}
