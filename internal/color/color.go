// Package color provides ANSI text styling.
//
// It is the Go counterpart of the `owo-colors` crate used by RustyFTP: styles
// are applied unconditionally, exactly like `OwoColorize` does, so output is
// byte-for-byte comparable between the two implementations.
package color

const reset = "\x1b[0m"

func wrap(code, s string) string { return code + s + reset }

// Foreground colors.
func Red(s string) string     { return wrap("\x1b[31m", s) }
func Green(s string) string   { return wrap("\x1b[32m", s) }
func Yellow(s string) string  { return wrap("\x1b[33m", s) }
func Blue(s string) string    { return wrap("\x1b[34m", s) }
func Magenta(s string) string { return wrap("\x1b[35m", s) }
func Cyan(s string) string    { return wrap("\x1b[36m", s) }
func White(s string) string   { return wrap("\x1b[37m", s) }

// Bright foreground colors.
func BrightGreen(s string) string { return wrap("\x1b[92m", s) }
func BrightYellow(s string) string {
	return wrap("\x1b[93m", s)
}
func BrightBlue(s string) string  { return wrap("\x1b[94m", s) }
func BrightCyan(s string) string  { return wrap("\x1b[96m", s) }
func BrightWhite(s string) string { return wrap("\x1b[97m", s) }

// Text attributes.
func Bold(s string) string   { return wrap("\x1b[1m", s) }
func Dimmed(s string) string { return wrap("\x1b[2m", s) }
func Italic(s string) string { return wrap("\x1b[3m", s) }
