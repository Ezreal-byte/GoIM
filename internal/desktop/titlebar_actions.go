package desktop

import (
	"slices"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
	"goim/internal/i18n"
)

const titlebarActionDragThreshold = float32(6)

type titlebarActionHit struct {
	key    string
	id     gfx.ID
	icon   gfx.Icon
	bounds ui.Rect
}

type titlebarActionDrop struct {
	valid  bool
	before string // empty means place after the last visible action
	marker ui.Rect
}

type titlebarActionDragState struct {
	hits          [7]titlebarActionHit
	count         int
	strip         ui.Rect
	pressed       bool
	active        bool
	cancelled     bool
	dragged       titlebarActionHit
	start         gfx.Point
	at            gfx.Point
	drop          titlebarActionDrop
	orderOverride []string
	orderSeq      uint64
	orderPending  int
}

func (u *UI) effectiveTitlebarActionOrder() []string {
	saved := domain.NormalizeTitlebarActionOrder(u.state.Settings.TitlebarActionOrder)
	if len(u.titlebarDrag.orderOverride) > 0 {
		if u.titlebarDrag.orderPending == 0 && slices.Equal(saved, u.titlebarDrag.orderOverride) {
			u.titlebarDrag.orderOverride = nil
			return saved
		}
		return u.titlebarDrag.orderOverride
	}
	return saved
}

type titlebarActionResult struct {
	themeBox        ui.Box
	themeClicked    bool
	connectClicked  bool
	createClicked   bool
	lockClicked     bool
	settingsClicked bool
	pinClicked      bool
	githubClicked   bool
}

type titlebarActionSlot struct {
	key  string
	id   gfx.ID
	icon gfx.Icon
	box  ui.Box
}

func (u *UI) drawTitlebarActions(locked bool, slots *[7]titlebarActionSlot) (count int, res titlebarActionResult) {
	order := u.effectiveTitlebarActionOrder()
	draggingKey := ""
	if u.titlebarDrag.active {
		draggingKey = u.titlebarDrag.dragged.key
	}
	suppressClicks := u.titlebarDrag.active || u.titlebarDrag.cancelled
	for _, key := range order {
		var id gfx.ID
		var icon gfx.Icon
		var label string
		var active bool
		switch key {
		case domain.TitlebarActionConnect:
			if locked {
				continue
			}
			id, icon, label = u.ids.titleConnect, u.iconUserPlus, i18n.T("手动连接")
		case domain.TitlebarActionCreate:
			if locked {
				continue
			}
			id, icon, label = u.ids.titleCreate, u.iconPlus, i18n.T("创建群聊")
		case domain.TitlebarActionTheme:
			if locked {
				continue
			}
			id, icon, label, active = u.ids.titleTheme, paletteIcon, i18n.T("切换主题"), u.themePopoverOpen
		case domain.TitlebarActionLock:
			if locked {
				continue
			}
			id, icon, label = u.ids.navLock, u.iconLock, i18n.T("锁定应用")
		case domain.TitlebarActionSettings:
			if locked {
				continue
			}
			id, icon, label, active = u.ids.navSettings, u.iconSettings, i18n.T("设置"), u.section == sectionSettings
		case domain.TitlebarActionPin:
			label = i18n.T("窗口置顶")
			if u.mainPinned {
				label = i18n.T("取消窗口置顶")
			}
			id, icon, active = u.ids.mainPin, u.iconPin, u.mainPinned
		case domain.TitlebarActionGitHub:
			if u.state.Settings.HideTitleGitHub {
				continue
			}
			id, icon, label = u.ids.titleGitHub, AboutGithub, i18n.T("GoIM 项目主页")
		default:
			continue
		}
		box := u.titleIconButton(id, icon, label, active)
		if draggingKey == key {
			box.Opacity(0.4)
		}
		if count < len(slots) {
			slots[count] = titlebarActionSlot{key: key, id: id, icon: icon, box: box}
			count++
		}
		clicked := !suppressClicks && box.Clicked()
		switch key {
		case domain.TitlebarActionConnect:
			res.connectClicked = clicked
		case domain.TitlebarActionCreate:
			res.createClicked = clicked
		case domain.TitlebarActionTheme:
			res.themeBox = box
			res.themeClicked = clicked
		case domain.TitlebarActionLock:
			res.lockClicked = clicked
		case domain.TitlebarActionSettings:
			res.settingsClicked = clicked
		case domain.TitlebarActionPin:
			res.pinClicked = clicked
		case domain.TitlebarActionGitHub:
			res.githubClicked = clicked
		}
	}
	return count, res
}

func (u *UI) recordTitlebarActionSlots(slots []titlebarActionSlot) {
	d := &u.titlebarDrag
	d.count = 0
	d.strip = ui.Rect{}
	for _, slot := range slots {
		if !slot.box.Valid() || d.count >= len(d.hits) {
			continue
		}
		r := slot.box.Rect()
		d.hits[d.count] = titlebarActionHit{
			key:    slot.key,
			id:     slot.id,
			icon:   slot.icon,
			bounds: r,
		}
		if d.count == 0 {
			d.strip = r
		} else {
			left := min(d.strip.X, r.X)
			top := min(d.strip.Y, r.Y)
			right := max(d.strip.Right(), r.Right())
			bottom := max(d.strip.Bottom(), r.Bottom())
			d.strip = ui.Rect{X: left, Y: top, Width: right - left, Height: bottom - top}
		}
		d.count++
	}
}

func (u *UI) titlebarDropAt(at gfx.Point) titlebarActionDrop {
	d := &u.titlebarDrag
	if d.count < 2 || d.strip.Width <= 0 || d.strip.Height <= 0 {
		return titlebarActionDrop{}
	}
	zone := ui.Rect{
		X:      d.strip.X - 24,
		Y:      max(0, d.strip.Y-12),
		Width:  d.strip.Width + 48,
		Height: d.strip.Height + 36,
	}
	if !pointInside(at.X, at.Y, zone) {
		return titlebarActionDrop{}
	}
	drop := titlebarActionDrop{valid: true}
	position := d.strip.X - 2
	for _, hit := range d.hits[:d.count] {
		if hit.key == d.dragged.key {
			continue
		}
		if at.X < hit.bounds.X+hit.bounds.Width/2 {
			drop.before = hit.key
			position = hit.bounds.X - 3
			break
		}
		position = hit.bounds.Right() + 1
	}
	drop.marker = ui.Rect{
		X:      position,
		Y:      d.strip.Y + 4,
		Width:  2,
		Height: max(12, d.strip.Height-8),
	}
	return drop
}

func (u *UI) commitTitlebarActionReorder(dragged, before string) {
	current := u.effectiveTitlebarActionOrder()
	var next []string
	if before == "" {
		// Place after the last currently visible action (not dragged) so hidden actions stay put.
		lastVisible := ""
		for i := u.titlebarDrag.count - 1; i >= 0; i-- {
			if k := u.titlebarDrag.hits[i].key; k != dragged {
				lastVisible = k
				break
			}
		}
		next = moveTitlebarActionAfter(current, dragged, lastVisible)
	} else {
		next = domain.MoveTitlebarAction(current, dragged, before)
	}
	if slices.Equal(current, next) {
		return
	}
	u.titlebarDrag.orderSeq++
	seq := u.titlebarDrag.orderSeq
	u.titlebarDrag.orderPending++
	u.titlebarDrag.orderOverride = slices.Clone(next)
	u.submit(domain.Command{
		Kind:    domain.SetSetting,
		Setting: "titlebar_action_order",
		IDs:     slices.Clone(next),
		OnResult: func(err error) {
			u.postUI(func() {
				if u.titlebarDrag.orderPending > 0 {
					u.titlebarDrag.orderPending--
				}
				if err != nil && u.titlebarDrag.orderSeq == seq {
					u.titlebarDrag.orderOverride = nil
				}
			})
		},
	})
}

func moveTitlebarActionAfter(order []string, dragged, after string) []string {
	if after == "" {
		return domain.MoveTitlebarAction(order, dragged, "")
	}
	normalized := domain.NormalizeTitlebarActionOrder(order)
	without := make([]string, 0, len(normalized))
	for _, key := range normalized {
		if key != dragged {
			without = append(without, key)
		}
	}
	out := make([]string, 0, len(normalized))
	inserted := false
	for _, key := range without {
		out = append(out, key)
		if key == after {
			out = append(out, dragged)
			inserted = true
		}
	}
	if !inserted {
		out = append(out, dragged)
	}
	return out
}

func (u *UI) resetTitlebarActionDrag() bool {
	d := &u.titlebarDrag
	if !d.pressed && !d.active && !d.cancelled {
		return false
	}
	d.pressed, d.active, d.cancelled = false, false, false
	d.drop = titlebarActionDrop{}
	d.dragged = titlebarActionHit{}
	return true
}

func (u *UI) titlebarActionPointer(event gfx.PointerEvent) (gfx.EventResult, bool) {
	d := &u.titlebarDrag
	if u.detachedWindow || u.lockConcealsShell() || u.modalOpen() || u.voiceVisible() {
		u.resetTitlebarActionDrag()
		return gfx.EventResult{}, false
	}
	switch event.Kind {
	case gfx.PointerDown:
		if event.Button != gfx.PointerButtonPrimary {
			if d.pressed && d.active {
				d.active = false
				d.cancelled = true
				d.drop = titlebarActionDrop{}
				return gfx.EventResult{Handled: true, Repaint: true}, true
			}
			return gfx.EventResult{}, false
		}
		u.resetTitlebarActionDrag()
		if d.count < 2 {
			return gfx.EventResult{}, false
		}
		for _, hit := range d.hits[:d.count] {
			if event.Target == hit.id {
				d.pressed = true
				d.dragged = hit
				d.start = gfx.Point{X: event.X, Y: event.Y}
				d.at = d.start
				break
			}
		}
		return gfx.EventResult{}, false
	case gfx.PointerMove:
		if !d.pressed {
			return gfx.EventResult{}, false
		}
		if d.cancelled {
			return gfx.EventResult{Handled: true}, true
		}
		d.at = gfx.Point{X: event.X, Y: event.Y}
		dx, dy := event.X-d.start.X, event.Y-d.start.Y
		if !d.active && dx*dx+dy*dy < titlebarActionDragThreshold*titlebarActionDragThreshold {
			return gfx.EventResult{}, false
		}
		d.active = true
		u.themePopoverOpen = false
		u.themePopoverRect = ui.Rect{}
		d.drop = u.titlebarDropAt(d.at)
		return gfx.EventResult{Handled: true, Repaint: true}, true
	case gfx.PointerExit:
		if u.resetTitlebarActionDrag() {
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
		return gfx.EventResult{}, false
	case gfx.PointerUp:
		if !d.pressed || event.Button != gfx.PointerButtonPrimary {
			return gfx.EventResult{}, false
		}
		wasActive := d.active
		wasCancelled := d.cancelled
		dragged := d.dragged
		u.resetTitlebarActionDrag()
		if wasCancelled {
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
		if !wasActive {
			return gfx.EventResult{}, false
		}
		d.dragged = dragged
		drop := u.titlebarDropAt(gfx.Point{X: event.X, Y: event.Y})
		d.dragged = titlebarActionHit{}
		if drop.valid {
			u.commitTitlebarActionReorder(dragged.key, drop.before)
		}
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	return gfx.EventResult{}, false
}

func (u *UI) cancelTitlebarActionDrag() bool {
	if !u.titlebarDrag.pressed || u.titlebarDrag.cancelled {
		return false
	}
	u.titlebarDrag.active = false
	u.titlebarDrag.cancelled = true
	u.titlebarDrag.drop = titlebarActionDrop{}
	return true
}

func (u *UI) drawTitlebarDragOverlay(canvas *gfx.Canvas, viewport ui.Rect) {
	d := &u.titlebarDrag
	if !d.active || u.detachedWindow || u.lockConcealsShell() {
		return
	}
	canvas.PushLayer(68)
	defer canvas.PopLayer()
	if d.strip.Width > 0 && d.strip.Height > 0 {
		stripHighlight := ui.Rect{
			X:      d.strip.X - 4,
			Y:      d.strip.Y - 2,
			Width:  d.strip.Width + 8,
			Height: d.strip.Height + 4,
		}
		alpha := float32(0.08)
		if d.drop.valid {
			alpha = 0.14
		}
		canvas.Rounded(stripHighlight, 8, u.theme.Primary.WithAlpha(alpha))
	}
	if d.drop.valid && d.drop.marker.Height > 0 {
		canvas.Rounded(d.drop.marker, 1, u.theme.Primary)
	}
	ghost := ui.Rect{
		X:      min(max(viewport.X+4, d.at.X-16), max(viewport.X+4, viewport.Right()-36)),
		Y:      min(max(viewport.Y+4, d.at.Y-16), max(viewport.Y+4, viewport.Bottom()-36)),
		Width:  32,
		Height: 32,
	}
	canvas.Rounded(ui.Rect{X: ghost.X, Y: ghost.Y + 2, Width: ghost.Width, Height: ghost.Height}, 8, gfx.RGBA(0, 0, 0, 0.18))
	canvas.RoundedBorder(ghost, 8, 1.5, u.theme.Primary, u.theme.Popover)
	canvas.DrawIcon(d.dragged.icon, ghost.Inset(gfx.All(8)), u.theme.Foreground)
}
