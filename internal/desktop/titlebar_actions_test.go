package desktop

import (
	"slices"
	"testing"

	"github.com/vivaui/viva/gfx"

	"goim/internal/domain"
)

func TestTitlebarActionDragReorderAndPersistence(t *testing.T) {
	state := shellTestState(t)
	h := newShellTestHarnessAtSize(t, state, 1440, 820)
	h.settle()

	bounds := func(id gfx.ID) gfx.Rect {
		t.Helper()
		hit, ok := h.findHit(id)
		if !ok {
			t.Fatalf("missing titlebar button %v", id)
		}
		return hit.Bounds
	}
	center := func(r gfx.Rect) (float32, float32) {
		return r.X + r.Width/2, r.Y + r.Height/2
	}

	// Default visual order: connect < create < theme < lock < settings < pin < github.
	connectR := bounds(h.ui.ids.titleConnect)
	settingsR := bounds(h.ui.ids.navSettings)
	githubR := bounds(h.ui.ids.titleGitHub)
	if !(connectR.X < settingsR.X && settingsR.X < githubR.X) {
		t.Fatalf("unexpected default order: connect=%v settings=%v github=%v", connectR, settingsR, githubR)
	}

	// 1. Drag settings before connect (leftward reorder).
	sx, sy := center(settingsR)
	tx, ty := connectR.X+2, connectR.Y+connectR.Height/2
	if err := h.driver.Press(sx, sy, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Move(sx-12, sy); err != nil {
		t.Fatal(err)
	}
	if !h.ui.titlebarDrag.active {
		t.Fatal("titlebar drag did not activate after exceeding threshold")
	}
	if err := h.driver.Move(tx, ty); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Release(tx, ty, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	h.settle()

	if h.ui.section == sectionSettings || h.ui.connectOpen {
		t.Fatalf("dragging titlebar icon should not fire button clicks: section=%q connect=%v", h.ui.section, h.ui.connectOpen)
	}
	wantLeft := []string{
		domain.TitlebarActionSettings,
		domain.TitlebarActionConnect,
		domain.TitlebarActionCreate,
		domain.TitlebarActionTheme,
		domain.TitlebarActionLock,
		domain.TitlebarActionPin,
		domain.TitlebarActionGitHub,
	}
	if !slices.Equal(h.ui.effectiveTitlebarActionOrder(), wantLeft) {
		t.Fatalf("order after left drag = %v, want %v", h.ui.effectiveTitlebarActionOrder(), wantLeft)
	}
	cmd := h.lastCommand()
	if cmd.Kind != domain.SetSetting || cmd.Setting != "titlebar_action_order" || !slices.Equal(cmd.IDs, wantLeft) {
		t.Fatalf("persisted command = %+v, want SetSetting titlebar_action_order %v", cmd, wantLeft)
	}
	if bounds(h.ui.ids.navSettings).X >= bounds(h.ui.ids.titleConnect).X {
		t.Fatalf("visual position did not update: settings=%v connect=%v", bounds(h.ui.ids.navSettings), bounds(h.ui.ids.titleConnect))
	}

	// 2. Drag settings to the far right (after github).
	settingsR = bounds(h.ui.ids.navSettings)
	githubR = bounds(h.ui.ids.titleGitHub)
	sx, sy = center(settingsR)
	tx, ty = githubR.Right()-2, githubR.Y+githubR.Height/2
	if err := h.driver.Press(sx, sy, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Move(tx, ty); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Release(tx, ty, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	h.settle()

	wantRight := []string{
		domain.TitlebarActionConnect,
		domain.TitlebarActionCreate,
		domain.TitlebarActionTheme,
		domain.TitlebarActionLock,
		domain.TitlebarActionPin,
		domain.TitlebarActionGitHub,
		domain.TitlebarActionSettings,
	}
	if !slices.Equal(h.ui.effectiveTitlebarActionOrder(), wantRight) {
		t.Fatalf("order after right drag = %v, want %v", h.ui.effectiveTitlebarActionOrder(), wantRight)
	}
	if bounds(h.ui.ids.navSettings).X <= bounds(h.ui.ids.titleGitHub).X {
		t.Fatalf("settings should now sit right of github: settings=%v github=%v", bounds(h.ui.ids.navSettings), bounds(h.ui.ids.titleGitHub))
	}

	// 3. Escape cancels an active drag without reordering or clicking.
	h.backend.clearCommands()
	themeR := bounds(h.ui.ids.titleTheme)
	connectR = bounds(h.ui.ids.titleConnect)
	sx, sy = center(themeR)
	if err := h.driver.Press(sx, sy, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Move(connectR.X+2, connectR.Y+connectR.Height/2); err != nil {
		t.Fatal(err)
	}
	if !h.ui.titlebarDrag.active {
		t.Fatal("expected drag active before Escape")
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Release(connectR.X+2, connectR.Y+connectR.Height/2, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if h.ui.themePopoverOpen || !slices.Equal(h.ui.effectiveTitlebarActionOrder(), wantRight) || len(h.backend.commandLog()) != 0 {
		t.Fatalf("Escape cancel failed: popover=%v order=%v cmds=%v", h.ui.themePopoverOpen, h.ui.effectiveTitlebarActionOrder(), h.backend.commandLog())
	}

	// 4. Normal click still works cleanly after drag-reorder.
	h.clickID(h.ui.ids.navSettings)
	h.settle()
	if h.ui.section != sectionSettings {
		t.Fatalf("normal click after drag failed: section=%q", h.ui.section)
	}

	// 5. Reordering while GitHub is hidden preserves GitHub's saved position.
	state.Settings.HideTitleGitHub = true
	state.Settings.TitlebarActionOrder = slices.Clone(wantRight)
	state.Revision++
	h.publish(state)
	h.settle()
	if h.hasHit(h.ui.ids.titleGitHub) {
		t.Fatal("github should be hidden")
	}
	connectR = bounds(h.ui.ids.titleConnect)
	settingsR = bounds(h.ui.ids.navSettings)
	sx, sy = center(connectR)
	tx, ty = settingsR.Right()-2, settingsR.Y+settingsR.Height/2
	if err := h.driver.Press(sx, sy, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Move(tx, ty); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Release(tx, ty, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	h.settle()
	wantHidden := []string{
		domain.TitlebarActionCreate,
		domain.TitlebarActionTheme,
		domain.TitlebarActionLock,
		domain.TitlebarActionPin,
		domain.TitlebarActionGitHub,
		domain.TitlebarActionSettings,
		domain.TitlebarActionConnect,
	}
	if !slices.Equal(h.ui.effectiveTitlebarActionOrder(), wantHidden) {
		t.Fatalf("order with hidden github = %v, want %v", h.ui.effectiveTitlebarActionOrder(), wantHidden)
	}

	// 6. PointerExit / Cancel mid-drag fully resets state (never hijacks Move, Escape, or subsequent clicks).
	createR := bounds(h.ui.ids.titleCreate)
	lockR := bounds(h.ui.ids.navLock)
	sx, sy = center(createR)
	if err := h.driver.Press(sx, sy, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Move(lockR.X+2, lockR.Y+lockR.Height/2); err != nil {
		t.Fatal(err)
	}
	if !h.ui.titlebarDrag.active {
		t.Fatal("expected drag active before Cancel")
	}
	// Non-primary release while primary drag is active must not terminate the drag.
	if err := h.driver.Release(lockR.X+2, lockR.Y+lockR.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if !h.ui.titlebarDrag.active {
		t.Fatal("secondary button release should not end primary titlebar drag")
	}
	if err := h.driver.Cancel(); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if h.ui.titlebarDrag.pressed || h.ui.titlebarDrag.active || h.ui.titlebarDrag.cancelled {
		t.Fatalf("PointerCancel did not fully reset drag state: %+v", h.ui.titlebarDrag)
	}
	// After cancel, window deactivation also keeps state clean and clicking theme works immediately.
	h.clickID(h.ui.ids.titleTheme)
	h.settle()
	if !h.ui.themePopoverOpen {
		t.Fatal("clicking theme button after PointerCancel did not open popover")
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if h.ui.themePopoverOpen {
		t.Fatal("Escape after PointerCancel was hijacked instead of closing theme popover")
	}
	requireShellLayout(t, h.snapshot())
}
