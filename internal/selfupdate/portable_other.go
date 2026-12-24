//go:build !windows

package selfupdate

import "github.com/vivaui/viva/update"

func installWindowsZIP(Offer, string, []string, func()) error {
	return update.ErrUnsupported
}
