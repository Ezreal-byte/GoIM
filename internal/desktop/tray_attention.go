package desktop

import (
	"math"
	"runtime"
	"time"

	"github.com/vivaui/viva/app"

	"goim/internal/brand"
)

const attentionInterval = 500 * time.Millisecond

var taskbarFlashSupported = func() bool {
	return runtime.GOOS == "windows" || runtime.GOOS == "linux"
}

func init() {
	if taskbarFlashSupported() {
		searchableSettings = append(searchableSettings, settingSearchItem{
			panelSettingsNotifications,
			"任务栏闪动",
			"闪烁 通知 提醒 托盘 高亮 taskbar flash blink attention urgency",
		})
	}
}

func attentionIcon(icon app.StatusIcon) app.StatusIcon {
	// Keep the notification area slot clickable even during the dim phase.
	icon.RGBA = append([]byte(nil), icon.RGBA...)
	for i := 3; i < len(icon.RGBA); i += 4 {
		icon.RGBA[i] /= 5
	}
	return icon
}

// unreadBadgeIcon composites a crisp high-contrast red unread indicator dot
// with a thin white halo onto the top-right corner of the tray icon so unread
// status stays clearly visible long after the initial blink finishes.
func unreadBadgeIcon(icon app.StatusIcon) app.StatusIcon {
	// On macOS, template icons are tinted monochrome by AppKit and discard RGB
	// colors, turning a red dot + white halo into a monochrome blob. Build the
	// badged variant over the full-color brand mark with Template: false instead.
	if icon.Template {
		if colorIcon := colorTrayBaseIcon(icon.Size); len(colorIcon.RGBA) > 0 {
			icon = colorIcon
		} else {
			icon.Template = false
		}
	}
	size := icon.Size
	if size <= 0 || len(icon.RGBA) < size*size*4 {
		return icon
	}
	out := icon
	out.Template = false
	out.RGBA = append([]byte(nil), icon.RGBA...)

	// Place the badge near the top-right corner without clipping its halo.
	radius := max(2.2, float64(size)*0.22)
	halo := max(1.0, float64(size)*0.06)
	outer := radius + halo
	cx := float64(size) - outer - 0.5
	cy := outer + 0.5

	for y := 0; y < size; y++ {
		dy := float64(y) + 0.5 - cy
		for x := 0; x < size; x++ {
			dx := float64(x) + 0.5 - cx
			dist := math.Hypot(dx, dy)
			if dist > outer+0.7 {
				continue
			}
			// Smooth anti-aliased edge for the white halo and inner red dot.
			var sr, sg, sb, sa float64
			if dist <= radius-0.5 {
				sr, sg, sb, sa = 239, 68, 68, 1.0
			} else if dist < radius+0.5 {
				t := (radius + 0.5 - dist) // 1 inside red, 0 on halo
				sr = 239*t + 255*(1-t)
				sg = 68*t + 255*(1-t)
				sb = 68*t + 255*(1-t)
				sa = 1.0
			} else if dist <= outer-0.5 {
				sr, sg, sb, sa = 255, 255, 255, 0.96
			} else {
				cov := max(0, min(1, outer+0.5-dist))
				sr, sg, sb, sa = 255, 255, 255, 0.96*cov
			}
			if sa <= 0 {
				continue
			}
			i := (y*size + x) * 4
			da := float64(out.RGBA[i+3]) / 255.0
			outA := sa + da*(1-sa)
			if outA <= 0 {
				continue
			}
			out.RGBA[i] = uint8(min(255, (sr*sa+float64(out.RGBA[i])*da*(1-sa))/outA+0.5))
			out.RGBA[i+1] = uint8(min(255, (sg*sa+float64(out.RGBA[i+1])*da*(1-sa))/outA+0.5))
			out.RGBA[i+2] = uint8(min(255, (sb*sa+float64(out.RGBA[i+2])*da*(1-sa))/outA+0.5))
			out.RGBA[i+3] = uint8(min(255, outA*255+0.5))
		}
	}
	return out
}

func colorTrayBaseIcon(targetSize int) app.StatusIcon {
	if targetSize <= 0 {
		targetSize = 32
	}
	img := brand.Image("goim-64")
	if img == nil {
		return app.StatusIcon{}
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return app.StatusIcon{}
	}
	rgba := make([]byte, targetSize*targetSize*4)
	for y := 0; y < targetSize; y++ {
		sy := b.Min.Y + y*h/targetSize
		for x := 0; x < targetSize; x++ {
			sx := b.Min.X + x*w/targetSize
			r, g, bl, a := img.At(sx, sy).RGBA()
			i := (y*targetSize + x) * 4
			if a == 0 {
				continue
			}
			// Convert premultiplied 16-bit RGBA back to straight 8-bit RGBA for app.StatusIcon.
			rgba[i] = uint8(min(255, (r*255+a/2)/a))
			rgba[i+1] = uint8(min(255, (g*255+a/2)/a))
			rgba[i+2] = uint8(min(255, (bl*255+a/2)/a))
			rgba[i+3] = uint8(a >> 8)
		}
	}
	return app.StatusIcon{Size: targetSize, RGBA: rgba, Template: false}
}

func (r *desktopRuntime) baseTrayIcon() app.StatusIcon {
	if r.trayHasUnread && len(r.trayUnread.RGBA) > 0 {
		return r.trayUnread
	}
	return r.trayNormal
}

// syncTrayUnreadIcon updates the persistent unread red-dot badge on the system
// tray icon. When a blink burst is inactive, the icon immediately reflects
// whether there are visible unread messages.
func (r *desktopRuntime) syncTrayUnreadIcon(hasUnread bool) {
	if hasUnread == r.trayHasUnread {
		return
	}
	r.trayHasUnread = hasUnread
	if r.tray == nil {
		return
	}
	if !r.flashOn {
		_ = r.tray.SetIcon(r.baseTrayIcon())
	}
}

func (r *desktopRuntime) startAttention(now time.Time) {
	if r.tray == nil {
		return
	}
	r.flashUntil = now.Add(12 * time.Second)
	if r.flashDue.IsZero() {
		r.flashDue = now
	}
}

// The timer only posts a wake. Viva requires status item changes on its event
// loop, and there is no timer or repaint once the burst ends. After the 12s
// burst finishes, the tray settles on the persistent unread red-dot icon if
// unread messages remain, rather than reverting to the plain idle icon.
func (r *desktopRuntime) tickAttention(now time.Time) {
	if r.flashDue.IsZero() || now.Before(r.flashDue) {
		return
	}
	if !now.Before(r.flashUntil) {
		r.stopTrayAttention()
		return
	}
	r.flashOn = !r.flashOn
	icon := r.baseTrayIcon()
	if r.flashOn {
		icon = r.trayFlash
	}
	if r.tray != nil {
		_ = r.tray.SetIcon(icon)
	}
	r.flashDue = now.Add(attentionInterval)
	r.flashTimer = time.AfterFunc(attentionInterval, func() {
		r.post(func() { r.tickAttention(time.Now()) })
	})
}

func (r *desktopRuntime) stopTrayAttention() {
	if r.flashTimer != nil {
		r.flashTimer.Stop()
		r.flashTimer = nil
	}
	if r.tray != nil {
		_ = r.tray.SetIcon(r.baseTrayIcon())
	}
	r.flashOn = false
	r.flashDue = time.Time{}
	r.flashUntil = time.Time{}
}

func (r *desktopRuntime) stopAttention() {
	r.stopTrayAttention()
	r.stopTaskbarFlash()
}

func (r *desktopRuntime) captureMainWindowHandle() {
	if r.window == nil || isNativeWindowValid(r.mainWindowHandle) {
		return
	}
	r.mainWindowHandle = findNativeWindowHandle(r.window, "GoIM")
}

func (r *desktopRuntime) flashMainTaskbar() {
	if r.window == nil || r.window.Hidden() {
		return
	}
	if r.flashTaskbarHook != nil {
		r.taskbarFlashing = true
		r.flashTaskbarHook("main", r.window, "GoIM")
		return
	}
	if !taskbarFlashSupported() {
		return
	}
	r.captureMainWindowHandle()
	if flashNativeTaskbarWindow(r.mainWindowHandle) {
		r.taskbarFlashing = true
		return
	}
	// On Linux (X11/UKUI/GTK), Viva provides native window attention
	// (_NET_WM_STATE_DEMANDS_ATTENTION / urgency hint) without popping up
	// the window or stealing keyboard focus.
	if err := r.window.RequestAttention(); err == nil {
		r.taskbarFlashing = true
	}
}

func (r *desktopRuntime) flashDetachedTaskbar(entry *detachedConversationWindow) {
	if entry == nil || entry.window == nil || entry.window.Hidden() {
		return
	}
	title := entry.ui.detachedTitle()
	if r.flashTaskbarHook != nil {
		entry.taskbarFlashing = true
		r.flashTaskbarHook(entry.id, entry.window, title)
		return
	}
	if !taskbarFlashSupported() {
		return
	}
	if !isNativeWindowValid(entry.windowHandle) {
		entry.windowHandle = findNativeWindowHandle(entry.window, title)
	}
	if flashNativeTaskbarWindow(entry.windowHandle) {
		entry.taskbarFlashing = true
		return
	}
	if err := entry.window.RequestAttention(); err == nil {
		entry.taskbarFlashing = true
	}
}

func (r *desktopRuntime) stopDetachedTaskbarFlash(entry *detachedConversationWindow) {
	if entry == nil || !entry.taskbarFlashing {
		return
	}
	entry.taskbarFlashing = false
	if r.stopTaskbarFlashHook != nil {
		r.stopTaskbarFlashHook(entry.id, entry.window, entry.ui.detachedTitle())
		return
	}
	stopNativeTaskbarWindowFlash(entry.windowHandle)
}

func (r *desktopRuntime) stopTaskbarFlash() {
	if r.taskbarFlashing {
		r.taskbarFlashing = false
		if r.stopTaskbarFlashHook != nil {
			r.stopTaskbarFlashHook("main", r.window, "GoIM")
		} else {
			stopNativeTaskbarWindowFlash(r.mainWindowHandle)
		}
	}
	for _, entry := range r.conversationWindows {
		r.stopDetachedTaskbarFlash(entry)
	}
}
