//go:build windows && !vivahead

package desktop

import (
	"math"
	"os"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	flashwStop      = 0x00000000
	flashwCaption   = 0x00000001
	flashwTray      = 0x00000002
	flashwAll       = flashwCaption | flashwTray
	flashwTimerNoFG = 0x0000000C

	gwlExStyle     = ^uintptr(19) // -20 (GWL_EXSTYLE)
	wsExToolWindow = 0x00000080
)

type flashWInfo struct {
	Size    uint32
	Hwnd    uintptr
	Flags   uint32
	Count   uint32
	Timeout uint32
}

var (
	flashWindowEx   = attentionUser32.NewProc("FlashWindowEx")
	enumWindows     = attentionUser32.NewProc("EnumWindows")
	isWindowProc    = attentionUser32.NewProc("IsWindow")
	isIconicProc    = attentionUser32.NewProc("IsIconic")
	getClassNameW   = attentionUser32.NewProc("GetClassNameW")
	getWindowTextW  = attentionUser32.NewProc("GetWindowTextW")
	getWindowLongW  = attentionUser32.NewProc("GetWindowLongW")
	enumWindowsOnce sync.Once
	enumWindowsCB   uintptr
)

type windowHandleSearch struct {
	pid        uint32
	title      string
	wantFrame  bool
	frameX     float32
	frameY     float32
	frameW     float32
	frameH     float32
	frameMatch uintptr
	titleMatch uintptr
}

var (
	windowSearchMu     sync.Mutex
	activeWindowSearch *windowHandleSearch
)

func enumWindowsMatch(hwnd, _ uintptr) uintptr {
	search := activeWindowSearch
	if search == nil || hwnd == 0 {
		return 0
	}
	var pid uint32
	windowProcess.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid != search.pid {
		return 1
	}
	if nativeWindowClass(hwnd) != "VivaNativeWindow" {
		return 1
	}
	exStyle, _, _ := getWindowLongW.Call(hwnd, gwlExStyle)
	if exStyle&wsExToolWindow != 0 {
		return 1
	}
	if search.wantFrame {
		iconic, _, _ := isIconicProc.Call(hwnd)
		if iconic == 0 && nativeWindowMatchesFrame(hwnd, search.frameX, search.frameY, search.frameW, search.frameH) {
			search.frameMatch = hwnd
			return 0
		}
	}
	if search.titleMatch == 0 && search.title != "" && nativeWindowTitle(hwnd) == search.title {
		search.titleMatch = hwnd
		if !search.wantFrame {
			return 0
		}
	}
	return 1
}

func nativeWindowClass(hwnd uintptr) string {
	var buf [64]uint16
	n, _, _ := getClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}

func nativeWindowTitle(hwnd uintptr) string {
	var buf [256]uint16
	n, _, _ := getWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}

func nativeWindowMatchesFrame(hwnd uintptr, x, y, width, height float32) bool {
	var client windows.Rect
	if status, _, _ := windowClientRect.Call(hwnd, uintptr(unsafe.Pointer(&client))); status == 0 {
		return false
	}
	origin := nativePoint{}
	if status, _, _ := clientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&origin))); status == 0 {
		return false
	}
	scale := float32(1)
	if windowDPI.Find() == nil {
		if dpi, _, _ := windowDPI.Call(hwnd); dpi > 0 {
			scale = float32(dpi) / 96
		}
	}
	return math.Abs(float64(x-float32(origin.X)/scale)) <= 2 &&
		math.Abs(float64(y-float32(origin.Y)/scale)) <= 2 &&
		math.Abs(float64(width-float32(client.Right-client.Left)/scale)) <= 2 &&
		math.Abs(float64(height-float32(client.Bottom-client.Top)/scale)) <= 2
}

func isNativeWindowValid(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	valid, _, _ := isWindowProc.Call(hwnd)
	if valid == 0 {
		return false
	}
	var pid uint32
	windowProcess.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	return int(pid) == os.Getpid()
}

func findNativeWindowHandle(window windowGeometry, title string) uintptr {
	enumWindowsOnce.Do(func() {
		enumWindowsCB = syscall.NewCallback(enumWindowsMatch)
	})
	search := &windowHandleSearch{
		pid:   uint32(os.Getpid()),
		title: title,
	}
	if window != nil {
		if frame, ok := window.Frame(); ok && frame.Width > 0 && frame.Height > 0 {
			search.wantFrame = true
			search.frameX, search.frameY, search.frameW, search.frameH = frame.X, frame.Y, frame.Width, frame.Height
		}
	}
	windowSearchMu.Lock()
	activeWindowSearch = search
	enumWindows.Call(enumWindowsCB, 0)
	activeWindowSearch = nil
	windowSearchMu.Unlock()
	if search.frameMatch != 0 {
		return search.frameMatch
	}
	return search.titleMatch
}

func flashNativeTaskbarWindow(hwnd uintptr) bool {
	if !isNativeWindowValid(hwnd) || flashWindowEx.Find() != nil {
		return false
	}
	info := flashWInfo{
		Size:  uint32(unsafe.Sizeof(flashWInfo{})),
		Hwnd:  hwnd,
		Flags: flashwAll | flashwTimerNoFG,
	}
	flashWindowEx.Call(uintptr(unsafe.Pointer(&info)))
	return true
}

func stopNativeTaskbarWindowFlash(hwnd uintptr) {
	if !isNativeWindowValid(hwnd) || flashWindowEx.Find() != nil {
		return
	}
	info := flashWInfo{
		Size:  uint32(unsafe.Sizeof(flashWInfo{})),
		Hwnd:  hwnd,
		Flags: flashwStop,
	}
	flashWindowEx.Call(uintptr(unsafe.Pointer(&info)))
}
