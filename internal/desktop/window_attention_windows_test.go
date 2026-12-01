//go:build windows && !vivahead

package desktop

import (
	"testing"
	"unsafe"
)

func TestWindowsFlashWInfoLayoutAndProcs(t *testing.T) {
	wantSize := uintptr(20)
	if unsafe.Sizeof(uintptr(0)) == 8 {
		wantSize = 32
	}
	if got := unsafe.Sizeof(flashWInfo{}); got != wantSize {
		t.Fatalf("sizeof(flashWInfo) = %d, want %d", got, wantSize)
	}
	if unsafe.Offsetof(flashWInfo{}.Hwnd) != unsafe.Sizeof(uintptr(0)) {
		t.Fatalf("offsetof(flashWInfo.Hwnd) = %d, want %d", unsafe.Offsetof(flashWInfo{}.Hwnd), unsafe.Sizeof(uintptr(0)))
	}
	for _, proc := range []struct {
		name string
		find func() error
	}{
		{"FlashWindowEx", flashWindowEx.Find},
		{"EnumWindows", enumWindows.Find},
		{"IsWindow", isWindowProc.Find},
		{"IsIconic", isIconicProc.Find},
		{"GetClassNameW", getClassNameW.Find},
		{"GetWindowTextW", getWindowTextW.Find},
		{"GetWindowLongW", getWindowLongW.Find},
	} {
		if err := proc.find(); err != nil {
			t.Fatalf("user32 %s unavailable: %v", proc.name, err)
		}
	}
}
