//go:build !windows && !linux && !darwin && !freebsd && !netbsd && !openbsd && !dragonfly

package keys

// On platforms without a supported terminal API, transfers simply cannot be
// interrupted from the keyboard.

func begin() func() { return func() {} }

func check() Action { return None }
