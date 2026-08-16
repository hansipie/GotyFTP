// Package common holds the pieces shared by the FTP and SFTP REPLs: command
// parsing, prompt formatting, local filesystem commands, progress bars and the
// `jobs` views.
package common

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/hansipie/gotyftp/internal/bookmarks"
	"github.com/hansipie/gotyftp/internal/color"
	"github.com/hansipie/gotyftp/internal/pattern"
	"github.com/hansipie/gotyftp/internal/progress"
)

// ParseCommandLine splits an input line into arguments, honoring double quotes
// so that paths containing spaces survive as a single argument.
func ParseCommandLine(input string) []string {
	args := []string{}
	var current strings.Builder
	inQuotes := false

	for _, ch := range input {
		switch {
		case ch == '"':
			inQuotes = !inQuotes
		case (ch == ' ' || ch == '\t') && !inQuotes:
			if current.Len() > 0 {
				args = append(args, current.String())
				current.Reset()
			}
		default:
			current.WriteRune(ch)
		}
	}

	if current.Len() > 0 {
		args = append(args, current.String())
	}
	return args
}

// maxPromptPathLen is the longest path shown in the prompt before truncation.
const maxPromptPathLen = 40

// FormatPrompt builds the REPL prompt, shortening long paths:
// "ftp:/very/long/path/to/directory>" becomes "ftp:/.../directory>".
func FormatPrompt(protocol, path string) string {
	truncated := path

	if len(path) > maxPromptPathLen {
		keep := maxPromptPathLen - 4
		if idx := strings.LastIndex(path, "/"); idx >= 0 {
			lastPart := path[idx:]
			if len(lastPart) >= keep {
				lastPart = truncBytes(lastPart, keep)
			}
			truncated = "/..." + lastPart
		} else {
			start := len(path) - keep
			if start < 0 {
				start = 0
			}
			truncated = "/..." + strings.ToValidUTF8(path[start:], "")
		}
	}

	return fmt.Sprintf("%s:%s> ", protocol, truncated)
}

// truncBytes cuts s to at most n bytes without splitting a rune.
func truncBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "")
}

// TruncateRunes shortens s to n runes, appending "..." when it had to cut.
func TruncateRunes(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n-3]) + "..."
}

// HistoryPath returns the path of the persisted command history file.
func HistoryPath() string { return filepath.Join(bookmarks.ConfigDir(), "history") }

// Confirm asks the user a yes/no question on stdin.
func Confirm(prompt string) bool {
	fmt.Printf("%s ", color.Yellow(fmt.Sprintf("%s (y/n): ", prompt)))

	line, err := readLine()
	if err != nil {
		return false
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	return answer == "y" || answer == "yes"
}

// readLine reads a single line from stdin one byte at a time so that no input
// is buffered away from the readline editor.
func readLine() (string, error) {
	var b [1]byte
	var line strings.Builder
	for {
		n, err := os.Stdin.Read(b[:])
		if err != nil {
			if line.Len() > 0 {
				return line.String(), nil
			}
			return "", err
		}
		if n == 0 {
			continue
		}
		if b[0] == '\n' {
			return line.String(), nil
		}
		line.WriteByte(b[0])
	}
}

// similarityThreshold is the minimum Jaro-Winkler score for a suggestion.
const similarityThreshold = 0.7

// SuggestSimilarCommand returns the closest known command to input, if any is
// close enough to be worth suggesting.
func SuggestSimilarCommand(input string, commands []string) (string, bool) {
	best, bestScore := "", 0.0
	found := false

	for _, cmd := range commands {
		score := jaroWinkler(input, cmd)
		if score < similarityThreshold {
			continue
		}
		if !found || score > bestScore {
			best, bestScore, found = cmd, score, true
		}
	}
	return best, found
}

// PrintUnknownCommand reports an unknown command, with a suggestion when one
// is close enough.
func PrintUnknownCommand(command string, available []string) {
	fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Unknown command: %s", command)))

	if suggestion, ok := SuggestSimilarCommand(command, available); ok {
		fmt.Fprintln(os.Stderr, color.Yellow(fmt.Sprintf("Did you mean '%s'?", suggestion)))
	}

	fmt.Fprintln(os.Stderr, "Type 'help' for available commands.")
}

// jaroWinkler returns the Jaro-Winkler similarity of a and b, matching the
// `strsim` crate (which does not cap the common prefix length).
func jaroWinkler(a, b string) float64 {
	jaro := jaroSimilarity([]rune(a), []rune(b))

	prefix := 0
	ra, rb := []rune(a), []rune(b)
	for prefix < len(ra) && prefix < len(rb) && ra[prefix] == rb[prefix] {
		prefix++
	}

	return min(jaro+0.1*float64(prefix)*(1.0-jaro), 1.0)
}

func jaroSimilarity(a, b []rune) float64 {
	switch {
	case len(a) == 0 && len(b) == 0:
		return 1.0
	case len(a) == 0 || len(b) == 0:
		return 0.0
	case len(a) == 1 && len(b) == 1:
		if a[0] == b[0] {
			return 1.0
		}
		return 0.0
	}

	searchRange := max(len(a), len(b))/2 - 1
	consumed := make([]bool, len(b))
	matches, transpositions := 0.0, 0.0
	lastMatch := 0

	for i, ac := range a {
		minBound := 0
		if i > searchRange {
			minBound = i - searchRange
		}
		maxBound := min(len(b)-1, i+searchRange)
		if minBound > maxBound {
			continue
		}

		for j := minBound; j <= maxBound; j++ {
			if b[j] == ac && !consumed[j] {
				consumed[j] = true
				matches++
				if j < lastMatch {
					transpositions++
				}
				lastMatch = j
				break
			}
		}
	}

	if matches == 0 {
		return 0.0
	}
	return (matches/float64(len(a)) + matches/float64(len(b)) + (matches-transpositions)/matches) / 3.0
}

// ExecuteLcd changes the local working directory.
func ExecuteLcd(parts []string) error {
	if len(parts) < 2 {
		return fmt.Errorf("Usage: lcd <directory>")
	}
	if err := os.Chdir(parts[1]); err != nil {
		return fmt.Errorf("Error changing local directory: %w", err)
	}
	cwd, _ := os.Getwd()
	fmt.Println(color.Green(fmt.Sprintf("Local directory changed to %s", cwd)))
	return nil
}

// ExecuteLpwd prints the local working directory.
func ExecuteLpwd() error {
	path, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("Error getting local directory: %w", err)
	}
	fmt.Println(path)
	return nil
}

// ExecuteLls lists the contents of a local directory.
func ExecuteLls(parts []string) error {
	path := "."
	if len(parts) > 1 {
		path = parts[1]
	}

	entries, err := os.ReadDir(path)
	if err != nil {
		return fmt.Errorf("Error listing local files: %w", err)
	}

	for _, entry := range entries {
		if entry.IsDir() {
			fmt.Printf("%s/\n", color.Blue(entry.Name()))
		} else {
			fmt.Println(entry.Name())
		}
	}
	return nil
}

// CreateSimpleProgressBar builds the progress bar used by foreground
// transfers. Pass known=false when the size cannot be determined.
func CreateSimpleProgressBar(fileName string, fileSize uint64, known bool) *progress.Bar {
	helpText := color.Green("- ESC to cancel or Ctrl+B to background")

	if known {
		bar := progress.New(fileSize)
		bar.SetSuffix(helpText)
		bar.SetMessage(fmt.Sprintf("Downloading %s", fileName))
		return bar
	}

	bar := progress.NewSpinner()
	bar.SetMessage(fmt.Sprintf("Downloading %s (unknown size) %s", fileName, helpText))
	return bar
}

// LocalFile pairs a path relative to the search root with its full path.
type LocalFile struct {
	RelPath  string
	FullPath string
}

// CollectLocalFilesRecursive walks baseDir and returns every file whose name
// matches the glob pattern, including files in subdirectories.
func CollectLocalFilesRecursive(baseDir, pat string) ([]LocalFile, error) {
	info, err := os.Stat(baseDir)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("Directory does not exist: %s", baseDir)
	}

	var results []LocalFile
	walkErr := filepath.WalkDir(baseDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("Failed to read directory %s: %w", filepath.Dir(path), err)
		}
		if d.IsDir() || !pattern.Matches(d.Name(), pat) {
			return nil
		}
		rel, relErr := filepath.Rel(baseDir, path)
		if relErr != nil {
			rel = path
		}
		results = append(results, LocalFile{RelPath: rel, FullPath: path})
		return nil
	})
	if walkErr != nil {
		return nil, walkErr
	}

	sort.Slice(results, func(i, j int) bool { return results[i].RelPath < results[j].RelPath })
	return results, nil
}

// RemoteFileInfo describes a remote file or directory.
type RemoteFileInfo struct {
	Name  string
	Path  string
	IsDir bool
	Size  uint64
}
