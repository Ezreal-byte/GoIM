//go:build linux || darwin

package netdiag

import (
	"time"

	"golang.org/x/sys/unix"
)

func processTime() time.Duration {
	var u unix.Rusage
	if unix.Getrusage(unix.RUSAGE_SELF, &u) != nil {
		return -1
	}
	return time.Duration(u.Utime.Nano() + u.Stime.Nano())
}
