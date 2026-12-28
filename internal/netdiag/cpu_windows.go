package netdiag

import (
	"time"

	"golang.org/x/sys/windows"
)

func processTime() time.Duration {
	var start, end, kernel, user windows.Filetime
	if windows.GetProcessTimes(windows.CurrentProcess(), &start, &end, &kernel, &user) != nil {
		return -1
	}
	ticks := func(t windows.Filetime) uint64 { return uint64(t.HighDateTime)<<32 | uint64(t.LowDateTime) }
	return time.Duration(ticks(kernel)+ticks(user)) * 100
}
