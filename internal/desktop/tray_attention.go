package desktop

import (
	"runtime"
	"time"

	"github.com/vivaui/viva/app"
)

const attentionInterval = 500 * time.Millisecond

var taskbarFlashSupported = func() bool { return runtime.GOOS == "windows" }

func init() {
	if runtime.GOOS == "windows" {
		searchableSettings = append(searchableSettings, settingSearchItem{
			panelSettingsNotifications,
			"任务栏闪动",
			"闪烁 通知 提醒 托盘 taskbar flash blink attention",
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
// loop, and there is no timer or repaint once the burst ends.
func (r *desktopRuntime) tickAttention(now time.Time) {
	if r.flashDue.IsZero() || now.Before(r.flashDue) {
		return
	}
	if !now.Before(r.flashUntil) {
		r.stopTrayAttention()
		return
	}
	r.flashOn = !r.flashOn
	icon := r.trayNormal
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
	if r.flashOn && r.tray != nil {
		_ = r.tray.SetIcon(r.trayNormal)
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
	r.captureMainWindowHandle()
	if flashNativeTaskbarWindow(r.mainWindowHandle) {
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
	if !isNativeWindowValid(entry.windowHandle) {
		entry.windowHandle = findNativeWindowHandle(entry.window, title)
	}
	if flashNativeTaskbarWindow(entry.windowHandle) {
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
