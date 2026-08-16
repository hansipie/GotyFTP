package progress

import (
	"testing"
	"time"
)

func TestHumanBytes(t *testing.T) {
	cases := []struct {
		bytes uint64
		want  string
	}{
		{0, "0 B"},
		{512, "512 B"},
		{1024, "1.00 KiB"},
		{1536, "1.50 KiB"},
		{1048576, "1.00 MiB"},
		{1073741824, "1.00 GiB"},
	}
	for _, tc := range cases {
		if got := HumanBytes(tc.bytes); got != tc.want {
			t.Errorf("HumanBytes(%d) = %q, want %q", tc.bytes, got, tc.want)
		}
	}
}

func TestHumanDuration(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{0, "0 seconds"},
		{time.Second, "1 second"},
		{45 * time.Second, "45 seconds"},
		{90 * time.Second, "1 minute"},
		{2 * time.Hour, "2 hours"},
		{50 * time.Hour, "2 days"},
	}
	for _, tc := range cases {
		if got := HumanDuration(tc.d); got != tc.want {
			t.Errorf("HumanDuration(%v) = %q, want %q", tc.d, got, tc.want)
		}
	}
}

// A bar that is not attached to a terminal must stay silent, but still track
// its position so callers can report byte counts.
func TestBarTracksPositionWhenHidden(t *testing.T) {
	bar := New(1000)
	bar.Inc(250)
	bar.Inc(250)

	if got := bar.Position(); got != 500 {
		t.Errorf("Position = %d, want 500", got)
	}

	bar.FinishWithMessage("done")
	if got := bar.Position(); got != 1000 {
		t.Errorf("Position after finish = %d, want 1000", got)
	}
}

func TestNilBarIsSafe(t *testing.T) {
	var bar *Bar
	bar.Inc(10)
	bar.SetMessage("x")
	bar.SetSuffix("y")
	bar.SetPosition(5)
	bar.FinishWithMessage("done")
	bar.AbandonWithMessage("stopped")
	if got := bar.Position(); got != 0 {
		t.Errorf("Position on a nil bar = %d, want 0", got)
	}
}

func TestETAIsZeroBeforeProgress(t *testing.T) {
	bar := New(1000)
	bar.mu.Lock()
	defer bar.mu.Unlock()
	if got := bar.eta(); got != 0 {
		t.Errorf("eta = %v, want 0", got)
	}
}
