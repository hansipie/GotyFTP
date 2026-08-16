//go:build linux

package keys

import "golang.org/x/sys/unix"

// Terminal attribute ioctls, which differ between Linux and the BSDs.
const (
	tcGetAttr = unix.TCGETS
	tcSetAttr = unix.TCSETS
)
