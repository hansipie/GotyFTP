// Package progress renders transfer progress bars on the terminal.
//
// It is the Go counterpart of the `indicatif` crate used by RustyFTP and
// reproduces the same layout:
//
//	{msg} [{bar:40.cyan/blue}] {bytes}/{total_bytes} ({eta}) - ESC to cancel or Ctrl+B to background
//
// Like indicatif, output goes to stderr and is suppressed entirely when stderr
// is not a terminal.
package progress

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/term"

	"github.com/hansipie/gotyftp/internal/color"
)

const (
	barWidth     = 40
	redrawPeriod = 50 * time.Millisecond
)

var spinnerFrames = []string{
	"⠁", "⠉", "⠙", "⠚", "⠒", "⠂", "⠂", "⠒", "⠲", "⠴", "⠤", "⠄",
	"⠄", "⠤", "⠴", "⠲", "⠒", "⠂", "⠂", "⠒", "⠚", "⠙", "⠉", "⠁",
}

// Bar is a progress bar. A Bar with a total of zero renders as a spinner.
// All methods are safe for concurrent use, and a nil *Bar is a no-op.
type Bar struct {
	mu       sync.Mutex
	total    uint64
	pos      uint64
	msg      string
	suffix   string
	started  time.Time
	lastDraw time.Time
	frame    int
	done     bool
	visible  bool
}

// New creates a progress bar for a transfer of total bytes.
func New(total uint64) *Bar {
	return &Bar{
		total:   total,
		started: time.Now(),
		visible: term.IsTerminal(int(os.Stderr.Fd())),
	}
}

// NewSpinner creates a progress bar for a transfer of unknown length.
func NewSpinner() *Bar { return New(0) }

// SetMessage replaces the text shown before the bar.
func (b *Bar) SetMessage(msg string) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.msg = msg
	b.mu.Unlock()
	b.draw(false)
}

// SetSuffix replaces the text shown after the bar.
func (b *Bar) SetSuffix(suffix string) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.suffix = suffix
	b.mu.Unlock()
	b.draw(false)
}

// Inc advances the bar by n bytes.
func (b *Bar) Inc(n uint64) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.pos += n
	b.mu.Unlock()
	b.draw(false)
}

// Position returns the number of bytes accounted for so far.
func (b *Bar) Position() uint64 {
	if b == nil {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.pos
}

// SetPosition sets the number of bytes accounted for so far.
func (b *Bar) SetPosition(n uint64) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.pos = n
	b.mu.Unlock()
	b.draw(false)
}

// FinishWithMessage completes the bar, leaving msg on its own line.
func (b *Bar) FinishWithMessage(msg string) {
	if b == nil {
		return
	}
	b.mu.Lock()
	if b.done {
		b.mu.Unlock()
		return
	}
	b.msg = msg
	if b.total > 0 {
		b.pos = b.total
	}
	b.mu.Unlock()
	b.finish()
}

// AbandonWithMessage stops the bar where it is, leaving msg on its own line.
func (b *Bar) AbandonWithMessage(msg string) {
	if b == nil {
		return
	}
	b.mu.Lock()
	if b.done {
		b.mu.Unlock()
		return
	}
	b.msg = msg
	b.mu.Unlock()
	b.finish()
}

func (b *Bar) finish() {
	b.draw(true)
	b.mu.Lock()
	b.done = true
	visible := b.visible
	b.mu.Unlock()
	if visible {
		fmt.Fprintln(os.Stderr)
	}
}

func (b *Bar) draw(force bool) {
	b.mu.Lock()
	if !b.visible || b.done {
		b.mu.Unlock()
		return
	}
	now := time.Now()
	if !force && now.Sub(b.lastDraw) < redrawPeriod {
		b.mu.Unlock()
		return
	}
	b.lastDraw = now
	line := b.render()
	b.mu.Unlock()

	// \r returns to the start of the line, \x1b[K clears what the previous,
	// possibly longer, render left behind.
	fmt.Fprintf(os.Stderr, "\r%s\x1b[K", line)
}

// render builds the bar line. The caller must hold b.mu.
func (b *Bar) render() string {
	if b.total == 0 {
		frame := spinnerFrames[b.frame%len(spinnerFrames)]
		b.frame++
		return strings.TrimRight(fmt.Sprintf("%s %s %s", frame, b.msg, b.suffix), " ")
	}

	filled := int(float64(b.pos) / float64(b.total) * barWidth)
	if filled > barWidth {
		filled = barWidth
	}

	var bar string
	if filled >= barWidth {
		bar = color.Cyan(strings.Repeat("#", barWidth))
	} else {
		bar = color.Cyan(strings.Repeat("#", filled)+">") + color.Blue(strings.Repeat("-", barWidth-filled-1))
	}

	line := fmt.Sprintf("%s [%s] %s/%s (%s)",
		b.msg, bar, HumanBytes(b.pos), HumanBytes(b.total), HumanDuration(b.eta()))
	if b.suffix != "" {
		line += " " + b.suffix
	}
	return line
}

// eta estimates the remaining time. The caller must hold b.mu.
func (b *Bar) eta() time.Duration {
	if b.pos == 0 || b.pos >= b.total {
		return 0
	}
	elapsed := time.Since(b.started).Seconds()
	if elapsed <= 0 {
		return 0
	}
	speed := float64(b.pos) / elapsed
	if speed <= 0 {
		return 0
	}
	return time.Duration(float64(b.total-b.pos)/speed) * time.Second
}

var byteUnits = []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB"}

// HumanBytes formats a byte count using binary units, like indicatif's
// HumanBytes helper.
func HumanBytes(bytes uint64) string {
	size := float64(bytes)
	unit := 0
	for size >= 1024 && unit < len(byteUnits)-1 {
		size /= 1024
		unit++
	}
	if unit == 0 {
		return fmt.Sprintf("%d %s", bytes, byteUnits[0])
	}
	return fmt.Sprintf("%.2f %s", size, byteUnits[unit])
}

// HumanDuration formats a duration using its largest meaningful unit, like
// indicatif's HumanDuration helper.
func HumanDuration(d time.Duration) string {
	secs := int64(d.Seconds())
	switch {
	case secs < 60:
		return plural(secs, "second")
	case secs < 3600:
		return plural(secs/60, "minute")
	case secs < 86400:
		return plural(secs/3600, "hour")
	default:
		return plural(secs/86400, "day")
	}
}

func plural(n int64, unit string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, unit)
	}
	return fmt.Sprintf("%d %ss", n, unit)
}
