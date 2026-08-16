// Package verbose provides verbose logging for protocol debugging.
//
// This package mirrors RustyFTP's `verbose` module: a global flag plus a set of
// helpers that print prefixed, colorized messages to stderr when enabled.
package verbose

import (
	"fmt"
	"os"
	"sync/atomic"

	"github.com/hansipie/gotyftp/internal/color"
)

// enabled is the global verbose mode flag.
var enabled atomic.Bool

// Enable turns verbose mode on.
func Enable() { enabled.Store(true) }

// Disable turns verbose mode off.
func Disable() { enabled.Store(false) }

// IsEnabled reports whether verbose mode is on.
func IsEnabled() bool { return enabled.Load() }

const prefix = "[VERBOSE]"

// Log prints a plain verbose message.
func Log(format string, args ...any) {
	if !enabled.Load() {
		return
	}
	fmt.Fprintf(os.Stderr, "%s %s\n", color.Dimmed(prefix), color.Dimmed(fmt.Sprintf(format, args...)))
}

// Cmd prints a command sent to the server.
func Cmd(format string, args ...any) {
	if !enabled.Load() {
		return
	}
	fmt.Fprintf(os.Stderr, "%s %s %s\n", color.Dimmed(prefix), color.Cyan(">>>"), color.Cyan(fmt.Sprintf(format, args...)))
}

// Resp prints a response received from the server.
func Resp(format string, args ...any) {
	if !enabled.Load() {
		return
	}
	fmt.Fprintf(os.Stderr, "%s %s %s\n", color.Dimmed(prefix), color.Yellow("<<<"), color.Yellow(fmt.Sprintf(format, args...)))
}

// Info prints an informational message.
func Info(format string, args ...any) {
	if !enabled.Load() {
		return
	}
	fmt.Fprintf(os.Stderr, "%s %s %s\n", color.Dimmed(prefix), color.Blue("[INFO]"), color.Blue(fmt.Sprintf(format, args...)))
}

// Err prints an error message.
func Err(format string, args ...any) {
	if !enabled.Load() {
		return
	}
	fmt.Fprintf(os.Stderr, "%s %s %s\n", color.Dimmed(prefix), color.Red("[ERROR]"), color.Red(fmt.Sprintf(format, args...)))
}
