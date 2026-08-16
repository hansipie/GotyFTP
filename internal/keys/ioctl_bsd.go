//go:build darwin || freebsd || netbsd || openbsd || dragonfly

package keys

import "golang.org/x/sys/unix"

// Terminal attribute ioctls, which differ between Linux and the BSDs.
const (
	tcGetAttr = unix.TIOCGETA
	tcSetAttr = unix.TIOCSETA
)
