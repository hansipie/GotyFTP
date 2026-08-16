package pattern

import (
	"reflect"
	"testing"
)

func TestMatchesExact(t *testing.T) {
	if !Matches("file.txt", "file.txt") {
		t.Error("identical names should match")
	}
	if Matches("file.txt", "other.txt") {
		t.Error("different names should not match")
	}
}

func TestMatchesStar(t *testing.T) {
	cases := []struct {
		name, pattern string
		want          bool
	}{
		{"file.txt", "*.txt", true},
		{"document.pdf", "*.pdf", true},
		{"test.backup.txt", "*.txt", true},
		{"file.pdf", "*.txt", false},
		{"file.txt", "file.*", true},
		{"file.pdf", "file.*", true},
		{"test_file_123.txt", "test*123.txt", true},
	}
	for _, tc := range cases {
		if got := Matches(tc.name, tc.pattern); got != tc.want {
			t.Errorf("Matches(%q, %q) = %v, want %v", tc.name, tc.pattern, got, tc.want)
		}
	}
}

func TestMatchesQuestion(t *testing.T) {
	cases := []struct {
		name, pattern string
		want          bool
	}{
		{"file1.txt", "file?.txt", true},
		{"fileA.txt", "file?.txt", true},
		{"file12.txt", "file?.txt", false},
		{"test.txt", "????.txt", true},
		{"tests.txt", "????.txt", false},
	}
	for _, tc := range cases {
		if got := Matches(tc.name, tc.pattern); got != tc.want {
			t.Errorf("Matches(%q, %q) = %v, want %v", tc.name, tc.pattern, got, tc.want)
		}
	}
}

func TestMatchesCombined(t *testing.T) {
	cases := []struct{ name, pattern string }{
		{"test_file_1.txt", "test_*.txt"},
		{"backup_2023_05.tar.gz", "backup_*.tar.gz"},
		{"log_01.txt", "log_??.txt"},
	}
	for _, tc := range cases {
		if !Matches(tc.name, tc.pattern) {
			t.Errorf("Matches(%q, %q) = false, want true", tc.name, tc.pattern)
		}
	}
}

func TestFilter(t *testing.T) {
	files := []string{"file1.txt", "file2.txt", "document.pdf", "image.png", "test.txt"}

	got := Filter(files, "*.txt")
	want := []string{"file1.txt", "file2.txt", "test.txt"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Filter(*.txt) = %v, want %v", got, want)
	}

	got = Filter(files, "file?.txt")
	want = []string{"file1.txt", "file2.txt"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Filter(file?.txt) = %v, want %v", got, want)
	}

	if got := Filter(files, "*.zip"); len(got) != 0 {
		t.Errorf("Filter(*.zip) = %v, want empty", got)
	}
}
