package listing

import (
	"testing"
	"time"
)

func TestParseFTPLineStandardFile(t *testing.T) {
	entry, ok := ParseFTPLine("-rw-r--r--   1 user group  1234 Jan 15 2024 testfile.txt")
	if !ok {
		t.Fatal("expected the line to parse")
	}

	if entry.Name != "testfile.txt" {
		t.Errorf("Name = %q, want testfile.txt", entry.Name)
	}
	if entry.IsDir {
		t.Error("IsDir = true, want false")
	}
	if entry.Size != 1234 {
		t.Errorf("Size = %d, want 1234", entry.Size)
	}
	if entry.Permissions != "-rw-r--r--" {
		t.Errorf("Permissions = %q", entry.Permissions)
	}
	if entry.Owner != "user" || entry.Group != "group" {
		t.Errorf("Owner/Group = %q/%q, want user/group", entry.Owner, entry.Group)
	}
	if !entry.HasModified {
		t.Error("HasModified = false, want true")
	}
}

func TestParseFTPLineDirectory(t *testing.T) {
	entry, ok := ParseFTPLine("drwxr-xr-x   2 admin staff  4096 Dec 25 12:00 mydir")
	if !ok {
		t.Fatal("expected the line to parse")
	}

	if entry.Name != "mydir" || !entry.IsDir || entry.Size != 4096 {
		t.Errorf("unexpected entry: %+v", entry)
	}
	if entry.Owner != "admin" || entry.Group != "staff" {
		t.Errorf("Owner/Group = %q/%q, want admin/staff", entry.Owner, entry.Group)
	}
}

func TestParseFTPLineNameWithSpaces(t *testing.T) {
	entry, ok := ParseFTPLine("-rw-r--r--   1 user group  5678 Mar 10 2024 my file with spaces.txt")
	if !ok {
		t.Fatal("expected the line to parse")
	}
	if entry.Name != "my file with spaces.txt" {
		t.Errorf("Name = %q", entry.Name)
	}
	if entry.Size != 5678 {
		t.Errorf("Size = %d, want 5678", entry.Size)
	}
}

func TestParseFTPLineSymlink(t *testing.T) {
	entry, ok := ParseFTPLine("lrwxrwxrwx   1 user group  10 Apr 1 2024 link")
	if !ok {
		t.Fatal("expected the line to parse")
	}
	if entry.Name != "link" {
		t.Errorf("Name = %q, want link", entry.Name)
	}
	// Symlinks are not treated as directories by this parser.
	if entry.IsDir {
		t.Error("IsDir = true, want false")
	}
}

func TestParseFTPLineRejectsGarbage(t *testing.T) {
	if _, ok := ParseFTPLine("invalid line without proper format"); ok {
		t.Error("garbage should not parse")
	}
	if _, ok := ParseFTPLine(""); ok {
		t.Error("an empty line should not parse")
	}
}

func TestFormatSize(t *testing.T) {
	cases := []struct {
		size uint64
		want string
	}{
		{0, "0B"},
		{100, "100B"},
		{1023, "1023B"},
		{1024, "1.0K"},
		{1536, "1.5K"},
		{10240, "10.0K"},
		{1048576, "1.0M"},
		{5242880, "5.0M"},
		{1073741824, "1.0G"},
		{2147483648, "2.0G"},
		{1099511627776, "1.0T"},
	}
	for _, tc := range cases {
		if got := FormatSize(tc.size); got != tc.want {
			t.Errorf("FormatSize(%d) = %q, want %q", tc.size, got, tc.want)
		}
	}
}

func TestSortEntriesByName(t *testing.T) {
	entries := []FileEntry{
		{Name: "zebra.txt", Size: 100},
		{Name: "apple.txt", Size: 200},
		{Name: "banana", IsDir: true},
	}

	SortEntries(entries, ByName)

	want := []string{"banana", "apple.txt", "zebra.txt"}
	for i, name := range want {
		if entries[i].Name != name {
			t.Errorf("entries[%d] = %q, want %q", i, entries[i].Name, name)
		}
	}
}

func TestSortEntriesBySize(t *testing.T) {
	entries := []FileEntry{
		{Name: "small.txt", Size: 100},
		{Name: "large.txt", Size: 5000},
		{Name: "dir", IsDir: true},
	}

	SortEntries(entries, BySize)

	want := []string{"dir", "large.txt", "small.txt"}
	for i, name := range want {
		if entries[i].Name != name {
			t.Errorf("entries[%d] = %q, want %q", i, entries[i].Name, name)
		}
	}
}

func TestSortEntriesByDate(t *testing.T) {
	at := func(year int) time.Time { return time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC) }

	entries := []FileEntry{
		{Name: "old.txt", Modified: at(2023), HasModified: true},
		{Name: "new.txt", Modified: at(2025), HasModified: true},
		{Name: "dir", IsDir: true, Modified: at(2024), HasModified: true},
	}

	SortEntries(entries, ByDate)

	want := []string{"dir", "new.txt", "old.txt"}
	for i, name := range want {
		if entries[i].Name != name {
			t.Errorf("entries[%d] = %q, want %q", i, entries[i].Name, name)
		}
	}
}

func TestIcon(t *testing.T) {
	if got := (FileEntry{}).Icon(); got != "📄" {
		t.Errorf("file icon = %q", got)
	}
	if got := (FileEntry{IsDir: true}).Icon(); got != "📁" {
		t.Errorf("dir icon = %q", got)
	}
}

func TestFormatDate(t *testing.T) {
	entry := FileEntry{
		Modified:    time.Date(2024, 3, 15, 14, 30, 0, 0, time.UTC),
		HasModified: true,
	}
	if got := FormatDate(entry); got != "Mar 15 14:30" {
		t.Errorf("FormatDate = %q, want \"Mar 15 14:30\"", got)
	}
	if got := FormatDate(FileEntry{}); got != "" {
		t.Errorf("FormatDate(unknown) = %q, want empty", got)
	}
}
