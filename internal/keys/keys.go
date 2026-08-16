// Package keys provides non-blocking keyboard polling during transfers.
//
// It replaces RustyFTP's use of `crossterm::event`: ESC cancels the current
// transfer and Ctrl+B moves it to the background. Begin puts the terminal in
// "cbreak" mode (no line buffering, no echo, output post-processing kept so
// that "\n" still behaves) and the returned function restores the previous
// state. Check is a non-blocking poll and returns None when nothing is pending.
package keys

// Action is a key action detected during a transfer.
type Action int

const (
	// None means no relevant key was pressed.
	None Action = iota
	// Cancel is the ESC key.
	Cancel
	// Background is Ctrl+B: move the transfer to the background.
	Background
)

func (a Action) String() string {
	switch a {
	case Cancel:
		return "Cancel"
	case Background:
		return "Background"
	default:
		return "None"
	}
}

const (
	keyESC  = 0x1b
	keyCtrB = 0x02
)

// classify maps raw input bytes to an action, giving Cancel priority.
func classify(buf []byte) Action {
	action := None
	for _, b := range buf {
		switch b {
		case keyESC:
			return Cancel
		case keyCtrB:
			action = Background
		}
	}
	return action
}

// Begin switches the terminal to cbreak mode and returns a restore function.
// It is safe to call the restore function more than once.
func Begin() func() { return begin() }

// Check polls for a pending key press without blocking.
// It returns None unless Begin is currently active.
func Check() Action { return check() }
