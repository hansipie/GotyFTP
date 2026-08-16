package common

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseCommandLine(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"ls -l test", []string{"ls", "-l", "test"}},
		{`get "my file.txt"`, []string{"get", "my file.txt"}},
		{`rename "old name.txt" "new name.txt"`, []string{"rename", "old name.txt", "new name.txt"}},
		{"", []string{}},
		{"  ls   -l  ", []string{"ls", "-l"}},
		{"cd\t/path/to/dir", []string{"cd", "/path/to/dir"}},
		{`put "path with  multiple   spaces.txt"`, []string{"put", "path with  multiple   spaces.txt"}},
	}
	for _, tc := range cases {
		if got := ParseCommandLine(tc.in); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("ParseCommandLine(%q) = %#v, want %#v", tc.in, got, tc.want)
		}
	}
}

func TestFormatPromptShortPath(t *testing.T) {
	if got := FormatPrompt("ftp", "/home/user"); got != "ftp:/home/user> " {
		t.Errorf("FormatPrompt = %q", got)
	}
	if got := FormatPrompt("sftp", "/"); got != "sftp:/> " {
		t.Errorf("FormatPrompt = %q", got)
	}
}

func TestFormatPromptLongPath(t *testing.T) {
	long := "/very/long/path/to/some/directory/with/many/subdirectories"
	got := FormatPrompt("ftp", long)

	if !strings.HasPrefix(got, "ftp:/...") {
		t.Errorf("FormatPrompt = %q, want a truncated path", got)
	}
	if !strings.HasSuffix(got, "> ") {
		t.Errorf("FormatPrompt = %q, want it to end with \"> \"", got)
	}
	if len(got) > 50 {
		t.Errorf("FormatPrompt = %q (%d bytes), want at most 50", got, len(got))
	}
	if !strings.Contains(got, "subdirectories") {
		t.Errorf("FormatPrompt = %q, want the last component preserved", got)
	}
}

func TestFormatPromptDifferentProtocols(t *testing.T) {
	if !strings.HasPrefix(FormatPrompt("ftp", "/home"), "ftp:") {
		t.Error("the ftp prompt should start with ftp:")
	}
	if !strings.HasPrefix(FormatPrompt("sftp", "/home"), "sftp:") {
		t.Error("the sftp prompt should start with sftp:")
	}
}

func TestSuggestSimilarCommand(t *testing.T) {
	cases := []struct {
		input   string
		cmds    []string
		want    string
		wantAny bool
	}{
		{"lss", []string{"ls", "cd", "pwd", "get", "put"}, "ls", true},
		{"mkdi", []string{"ls", "cd", "pwd", "get", "put", "mkdir"}, "mkdir", true},
		{"del", []string{"get", "put", "delete", "rename"}, "delete", true},
		{"xyz123", []string{"ls", "cd", "pwd"}, "", false},
	}
	for _, tc := range cases {
		got, ok := SuggestSimilarCommand(tc.input, tc.cmds)
		if ok != tc.wantAny || got != tc.want {
			t.Errorf("SuggestSimilarCommand(%q) = %q, %v; want %q, %v", tc.input, got, ok, tc.want, tc.wantAny)
		}
	}
}

func TestTruncateRunes(t *testing.T) {
	if got := TruncateRunes("short", 30); got != "short" {
		t.Errorf("TruncateRunes kept = %q", got)
	}
	long := strings.Repeat("a", 40)
	got := TruncateRunes(long, 30)
	if len([]rune(got)) != 30 || !strings.HasSuffix(got, "...") {
		t.Errorf("TruncateRunes = %q (%d runes)", got, len([]rune(got)))
	}
	// Multi-byte names must not be cut mid-rune.
	if got := TruncateRunes(strings.Repeat("é", 40), 10); len([]rune(got)) != 10 {
		t.Errorf("TruncateRunes on multibyte = %q", got)
	}
}

func TestCheckBackground(t *testing.T) {
	if bg, n := CheckBackground([]string{"get", "f.txt", "&"}); !bg || n != 2 {
		t.Errorf("CheckBackground = %v, %d; want true, 2", bg, n)
	}
	if bg, n := CheckBackground([]string{"get", "f.txt"}); bg || n != 2 {
		t.Errorf("CheckBackground = %v, %d; want false, 2", bg, n)
	}
	if bg, n := CheckBackground(nil); bg || n != 0 {
		t.Errorf("CheckBackground(nil) = %v, %d; want false, 0", bg, n)
	}
}

func TestCollectLocalFilesRecursive(t *testing.T) {
	root := t.TempDir()

	mustWrite(t, filepath.Join(root, "a.txt"), "a")
	mustWrite(t, filepath.Join(root, "b.pdf"), "b")
	if err := os.MkdirAll(filepath.Join(root, "sub", "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(root, "sub", "c.txt"), "c")
	mustWrite(t, filepath.Join(root, "sub", "deep", "d.txt"), "d")

	files, err := CollectLocalFilesRecursive(root, "*.txt")
	if err != nil {
		t.Fatalf("CollectLocalFilesRecursive: %v", err)
	}

	var relPaths []string
	for _, f := range files {
		relPaths = append(relPaths, filepath.ToSlash(f.RelPath))
	}
	want := []string{"a.txt", "sub/c.txt", "sub/deep/d.txt"}
	if !reflect.DeepEqual(relPaths, want) {
		t.Errorf("relative paths = %v, want %v", relPaths, want)
	}

	for _, f := range files {
		if _, err := os.Stat(f.FullPath); err != nil {
			t.Errorf("full path %q is not readable: %v", f.FullPath, err)
		}
	}
}

func TestCollectLocalFilesRecursiveMissingDir(t *testing.T) {
	if _, err := CollectLocalFilesRecursive(filepath.Join(t.TempDir(), "nope"), "*"); err == nil {
		t.Error("expected an error for a missing directory")
	}
}

func TestHistoryPathHonorsConfigDir(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GOTYFTP_HOME", dir)

	if got := HistoryPath(); got != filepath.Join(dir, "history") {
		t.Errorf("HistoryPath = %q, want it inside %q", got, dir)
	}
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
