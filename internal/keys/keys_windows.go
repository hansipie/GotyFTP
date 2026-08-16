//go:build windows

package keys

import (
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32             = syscall.NewLazyDLL("kernel32.dll")
	procReadConsoleInput = kernel32.NewProc("ReadConsoleInputW")
)

const (
	enableLineInput   = 0x0002
	enableEchoInput   = 0x0004
	keyEvent          = 0x0001
	vkEscape          = 0x1B
	vkB               = 0x42
	ctrlPressed       = 0x0004 | 0x0008 // LEFT_CTRL_PRESSED | RIGHT_CTRL_PRESSED
	inputRecordEvents = 32
)

// inputRecord mirrors the Win32 INPUT_RECORD structure specialised for
// KEY_EVENT_RECORD, which is all this package cares about.
type inputRecord struct {
	eventType       uint16
	_               uint16
	keyDown         int32
	repeatCount     uint16
	virtualKeyCode  uint16
	virtualScanCode uint16
	unicodeChar     uint16
	controlKeyState uint32
}

var (
	mu       sync.Mutex
	saved    uint32
	active   bool
	stdinHnd windows.Handle
)

func begin() func() {
	mu.Lock()
	defer mu.Unlock()

	if active {
		return func() {}
	}

	h, err := windows.GetStdHandle(windows.STD_INPUT_HANDLE)
	if err != nil {
		return func() {}
	}

	var mode uint32
	if err := windows.GetConsoleMode(h, &mode); err != nil {
		// Not a console (piped input): nothing to poll.
		return func() {}
	}

	// Deliver key presses immediately and stop echoing them. Processed input
	// stays enabled so Ctrl+C keeps generating an interrupt.
	if err := windows.SetConsoleMode(h, mode&^(enableLineInput|enableEchoInput)); err != nil {
		return func() {}
	}

	saved, stdinHnd, active = mode, h, true

	var once sync.Once
	return func() {
		once.Do(func() {
			mu.Lock()
			defer mu.Unlock()
			_ = windows.SetConsoleMode(stdinHnd, saved)
			active = false
		})
	}
}

func check() Action {
	mu.Lock()
	defer mu.Unlock()

	if !active {
		return None
	}

	var pending uint32
	if err := windows.GetNumberOfConsoleInputEvents(stdinHnd, &pending); err != nil || pending == 0 {
		return None
	}
	if pending > inputRecordEvents {
		pending = inputRecordEvents
	}

	records := make([]inputRecord, pending)
	var read uint32
	r1, _, _ := procReadConsoleInput.Call(
		uintptr(stdinHnd),
		uintptr(unsafe.Pointer(&records[0])),
		uintptr(pending),
		uintptr(unsafe.Pointer(&read)),
	)
	if r1 == 0 {
		return None
	}

	action := None
	for _, rec := range records[:read] {
		if rec.eventType != keyEvent || rec.keyDown == 0 {
			continue
		}
		if rec.virtualKeyCode == vkEscape || rec.unicodeChar == keyESC {
			return Cancel
		}
		ctrlHeld := rec.controlKeyState&ctrlPressed != 0
		if rec.unicodeChar == keyCtrB || (ctrlHeld && rec.virtualKeyCode == vkB) {
			action = Background
		}
	}
	return action
}
