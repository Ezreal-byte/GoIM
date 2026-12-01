//go:build !windows || vivahead

package desktop

func isNativeWindowValid(uintptr) bool { return false }

func findNativeWindowHandle(windowGeometry, string) uintptr { return 0 }

func flashNativeTaskbarWindow(uintptr) bool { return false }

func stopNativeTaskbarWindowFlash(uintptr) {}
