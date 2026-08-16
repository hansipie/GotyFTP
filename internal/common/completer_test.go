package common

import (
	"os"
	"path/filepath"
	"testing"
)

// complete runs the completer over a line and returns the full candidates,
// reassembled from the suffixes readline expects.
func complete(c *CommandCompleter, line string) []string {
	suffixes, length := c.Do([]rune(line), len([]rune(line)))
	runes := []rune(line)
	typed := string(runes[len(runes)-length:])

	out := make([]string, 0, len(suffixes))
	for _, suffix := range suffixes {
		out = append(out, typed+string(suffix))
	}
	return out
}

func TestCompleteCommandNames(t *testing.T) {
	c := NewCommandCompleter([]string{"get", "put", "pwd", "ls"}, nil)

	got := complete(c, "p")
	want := map[string]bool{"put": true, "pwd": true}
	if len(got) != 2 {
		t.Fatalf("candidates = %v, want 2", got)
	}
	for _, candidate := range got {
		if !want[candidate] {
			t.Errorf("unexpected candidate %q", candidate)
		}
	}
}

func TestCompleteRemotePaths(t *testing.T) {
	c := NewCommandCompleter([]string{"get"}, []string{"get"})
	c.RemoteFiles().Set([]string{"report.pdf", "readme.md", "notes.txt"})

	got := complete(c, "get re")
	if len(got) != 2 {
		t.Fatalf("candidates = %v, want report.pdf and readme.md", got)
	}
}

func TestCompleteLocalPaths(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"alpha.txt", "beta.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "achild"), 0o755); err != nil {
		t.Fatal(err)
	}

	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(cwd) })
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}

	c := NewCommandCompleter([]string{"put"}, nil)
	got := complete(c, "put a")

	want := map[string]bool{"alpha.txt": true, "achild/": true}
	if len(got) != 2 {
		t.Fatalf("candidates = %v, want %v", got, want)
	}
	for _, candidate := range got {
		if !want[candidate] {
			t.Errorf("unexpected candidate %q", candidate)
		}
	}
}

func TestCompleteUnknownCommandYieldsNothing(t *testing.T) {
	c := NewCommandCompleter([]string{"jobs"}, []string{"get"})
	if got := complete(c, "jobs some"); len(got) != 0 {
		t.Errorf("candidates = %v, want none", got)
	}
}
