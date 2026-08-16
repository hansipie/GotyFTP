// Package listing parses and renders remote directory listings.
package listing

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hansipie/gotyftp/internal/color"
)

// FileEntry describes a remote file or directory.
type FileEntry struct {
	Name        string
	IsDir       bool
	Size        uint64
	Permissions string // empty when unknown
	Modified    time.Time
	HasModified bool
	Owner       string // empty when unknown
	Group       string // empty when unknown
}

// SortBy selects the ordering used by SortEntries.
type SortBy int

const (
	// ByName sorts alphabetically.
	ByName SortBy = iota
	// BySize sorts by size, largest first.
	BySize
	// ByDate sorts by modification time, most recent first.
	ByDate
)

// ParseFTPLine parses one line of Unix-style FTP LIST output, for example:
//
//	drwxr-xr-x   2 user group  4096 Jan 1 12:00 filename
//
// The second result is false when the line is not a recognizable entry.
func ParseFTPLine(line string) (FileEntry, bool) {
	parts := strings.Fields(line)
	if len(parts) == 0 {
		return FileEntry{}, false
	}

	// The first field must look like a permission string.
	switch parts[0][0] {
	case '-', 'd', 'l':
	default:
		return FileEntry{}, false
	}

	isDir := strings.HasPrefix(parts[0], "d")
	permissions := parts[0]

	switch {
	case len(parts) >= 9:
		size, _ := strconv.ParseUint(parts[4], 10, 64)
		// The date format varies: "Jan 1 12:00" or "Jan 1 2024".
		modified, hasModified := parseFTPDate(parts[5] + " " + parts[6] + " " + parts[7])
		return FileEntry{
			Name:        strings.Join(parts[8:], " "),
			IsDir:       isDir,
			Size:        size,
			Permissions: permissions,
			Modified:    modified,
			HasModified: hasModified,
			Owner:       parts[2],
			Group:       parts[3],
		}, true

	case len(parts) >= 4:
		// Fallback for simpler formats.
		return FileEntry{
			Name:        parts[len(parts)-1],
			IsDir:       isDir,
			Permissions: permissions,
		}, true

	default:
		return FileEntry{}, false
	}
}

// Icon returns the display icon for the entry type.
func (e FileEntry) Icon() string {
	if e.IsDir {
		return "📁"
	}
	return "📄"
}

var months = map[string]time.Month{
	"Jan": time.January, "Feb": time.February, "Mar": time.March, "Apr": time.April,
	"May": time.May, "Jun": time.June, "Jul": time.July, "Aug": time.August,
	"Sep": time.September, "Oct": time.October, "Nov": time.November, "Dec": time.December,
}

// parseFTPDate parses the two date shapes found in FTP listings.
func parseFTPDate(dateStr string) (time.Time, bool) {
	parts := strings.Fields(dateStr)
	if len(parts) != 3 {
		return time.Time{}, false
	}

	month, ok := months[parts[0]]
	if !ok {
		return time.Time{}, false
	}

	day, err := strconv.Atoi(parts[1])
	if err != nil {
		return time.Time{}, false
	}

	if strings.Contains(parts[2], ":") {
		// Time given, current year assumed.
		hm := strings.Split(parts[2], ":")
		if len(hm) != 2 {
			return time.Time{}, false
		}
		hour, err := strconv.Atoi(hm[0])
		if err != nil {
			return time.Time{}, false
		}
		minute, err := strconv.Atoi(hm[1])
		if err != nil {
			return time.Time{}, false
		}
		return time.Date(time.Now().UTC().Year(), month, day, hour, minute, 0, 0, time.UTC), true
	}

	// Year given, no time.
	year, err := strconv.Atoi(parts[2])
	if err != nil {
		return time.Time{}, false
	}
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC), true
}

// FormatSize renders a size using short binary units (1.5K, 2.0M, ...).
func FormatSize(size uint64) string {
	const (
		kb = uint64(1024)
		mb = kb * 1024
		gb = mb * 1024
		tb = gb * 1024
	)
	switch {
	case size >= tb:
		return fmt.Sprintf("%.1fT", float64(size)/float64(tb))
	case size >= gb:
		return fmt.Sprintf("%.1fG", float64(size)/float64(gb))
	case size >= mb:
		return fmt.Sprintf("%.1fM", float64(size)/float64(mb))
	case size >= kb:
		return fmt.Sprintf("%.1fK", float64(size)/float64(kb))
	default:
		return fmt.Sprintf("%dB", size)
	}
}

// FormatDate renders a modification date, or an empty string when unknown.
func FormatDate(e FileEntry) string {
	if !e.HasModified {
		return ""
	}
	return e.Modified.Format("Jan 02 15:04")
}

// PrintSimple lists entries by name only.
func PrintSimple(entries []FileEntry) {
	for _, e := range entries {
		if e.IsDir {
			fmt.Printf("%s %s\n", e.Icon(), color.Blue(e.Name))
		} else {
			fmt.Printf("%s %s\n", e.Icon(), e.Name)
		}
	}
}

// PrintDetailed lists entries as an aligned table.
func PrintDetailed(entries []FileEntry) {
	if len(entries) == 0 {
		return
	}

	// Column widths, with a floor matching the header labels.
	sizeWidth, ownerWidth, groupWidth := 4, 5, 5
	for _, e := range entries {
		sizeWidth = max(sizeWidth, len(FormatSize(e.Size)))
		ownerWidth = max(ownerWidth, len(e.Owner))
		groupWidth = max(groupWidth, len(e.Group))
	}

	fmt.Printf("%s %s %s %s %s %s %s\n",
		color.Bold(" "),
		color.Bold(fmt.Sprintf("%-11s", "PERMS")),
		color.Bold(fmt.Sprintf("%*s", sizeWidth, "SIZE")),
		color.Bold(fmt.Sprintf("%-*s", ownerWidth, "OWNER")),
		color.Bold(fmt.Sprintf("%-*s", groupWidth, "GROUP")),
		color.Bold(fmt.Sprintf("%-12s", "MODIFIED")),
		color.Bold("NAME"),
	)

	fmt.Println(color.Dimmed(strings.Repeat("─", 80)))

	for _, e := range entries {
		perms := e.Permissions
		if perms == "" {
			perms = "-----------"
		}
		owner := valueOrDash(e.Owner)
		group := valueOrDash(e.Group)

		sizeCol := color.Yellow(fmt.Sprintf("%*s", sizeWidth, FormatSize(e.Size)))
		ownerCol := color.Dimmed(fmt.Sprintf("%-*s", ownerWidth, owner))
		groupCol := color.Dimmed(fmt.Sprintf("%-*s", groupWidth, group))
		dateCol := color.Dimmed(fmt.Sprintf("%-12s", FormatDate(e)))

		if e.IsDir {
			fmt.Printf("%s %s %s %s %s %s %s %s\n",
				e.Icon(), color.Blue(perms), sizeCol, ownerCol, groupCol, dateCol,
				color.Bold(color.Blue(e.Name)), color.Blue("/"))
		} else {
			fmt.Printf("%s %s %s %s %s %s %s\n",
				e.Icon(), color.Dimmed(perms), sizeCol, ownerCol, groupCol, dateCol, e.Name)
		}
	}
}

func valueOrDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// SortEntries orders entries in place, always listing directories first.
func SortEntries(entries []FileEntry, by SortBy) {
	sort.SliceStable(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if a.IsDir != b.IsDir {
			return a.IsDir
		}
		switch by {
		case BySize:
			if a.IsDir {
				return strings.ToLower(a.Name) < strings.ToLower(b.Name)
			}
			return a.Size > b.Size
		case ByDate:
			return laterThan(a, b)
		default:
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		}
	})
}

// laterThan orders b before a by modification time, treating an unknown date
// as older than any known one (matching Option<DateTime> ordering in Rust).
func laterThan(a, b FileEntry) bool {
	switch {
	case !a.HasModified && !b.HasModified:
		return false
	case !a.HasModified:
		return false
	case !b.HasModified:
		return true
	default:
		return a.Modified.After(b.Modified)
	}
}
