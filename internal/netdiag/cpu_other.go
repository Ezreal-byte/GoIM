//go:build !linux && !darwin && !windows

package netdiag

import "time"

func processTime() time.Duration { return -1 }
