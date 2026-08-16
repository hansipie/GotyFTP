//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package keys

import (
	"os"
	"sync"

	"golang.org/x/sys/unix"
)

var (
	mu      sync.Mutex
	saved   *unix.Termios
	active  bool
	stdinFD = int(os.Stdin.Fd())
)

func begin() func() {
	mu.Lock()
	defer mu.Unlock()

	if active {
		return func() {}
	}

	prev, err := unix.IoctlGetTermios(stdinFD, tcGetAttr)
	if err != nil {
		// Not a terminal (piped input, test harness): nothing to poll.
		return func() {}
	}

	raw := *prev
	// cbreak: characters are delivered immediately and are not echoed, but
	// output post-processing and signal generation stay enabled so that
	// regular printing and Ctrl+C keep working during a transfer.
	raw.Lflag &^= unix.ICANON | unix.ECHO
	raw.Cc[unix.VMIN] = 0
	raw.Cc[unix.VTIME] = 0

	if err := unix.IoctlSetTermios(stdinFD, tcSetAttr, &raw); err != nil {
		return func() {}
	}

	saved, active = prev, true

	var once sync.Once
	return func() {
		once.Do(func() {
			mu.Lock()
			defer mu.Unlock()
			if saved != nil {
				_ = unix.IoctlSetTermios(stdinFD, tcSetAttr, saved)
			}
			saved, active = nil, false
		})
	}
}

func check() Action {
	mu.Lock()
	defer mu.Unlock()

	if !active {
		return None
	}

	// With VMIN=0/VTIME=0 the read returns immediately with whatever is
	// buffered, so this never blocks.
	var buf [32]byte
	n, err := unix.Read(stdinFD, buf[:])
	if err != nil || n <= 0 {
		return None
	}
	return classify(buf[:n])
}
