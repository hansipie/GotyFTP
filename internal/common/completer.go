package common

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// RemoteFiles is the completion cache of remote file names. It is refreshed by
// the REPL after every `ls` or `cd` and read by the completer.
type RemoteFiles struct {
	mu    sync.Mutex
	names []string
}

// Set replaces the cached names.
func (r *RemoteFiles) Set(names []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.names = names
}

// Get returns a copy of the cached names.
func (r *RemoteFiles) Get() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.names))
	copy(out, r.names)
	return out
}

// localCommands take a local path as their argument.
var localCommands = []string{"lcd", "lls", "put", "upload", "mput"}

// CommandCompleter completes command names, local paths and remote paths.
// It implements readline.AutoCompleter.
type CommandCompleter struct {
	commands       []string
	remoteCommands []string
	remoteFiles    *RemoteFiles
}

// NewCommandCompleter builds a completer for the given command set.
// remoteCommands lists the commands whose argument is a remote path.
func NewCommandCompleter(commands, remoteCommands []string) *CommandCompleter {
	return &CommandCompleter{
		commands:       commands,
		remoteCommands: remoteCommands,
		remoteFiles:    &RemoteFiles{},
	}
}

// RemoteFiles exposes the completion cache so the REPL can refresh it.
func (c *CommandCompleter) RemoteFiles() *RemoteFiles { return c.remoteFiles }

// Do implements readline.AutoCompleter: it returns the text to insert at the
// cursor for each candidate, plus the length of the word already typed.
func (c *CommandCompleter) Do(line []rune, pos int) ([][]rune, int) {
	if pos > len(line) {
		pos = len(line)
	}
	prefix := string(line[:pos])

	spaceIdx := strings.IndexAny(prefix, " \t")
	if spaceIdx < 0 {
		// Completing the command itself.
		return suffixes(matchingPrefix(c.commands, prefix), prefix)
	}

	command := strings.TrimSpace(prefix[:spaceIdx])
	rest := prefix[spaceIdx:]
	argStart := spaceIdx + (len(rest) - len(strings.TrimLeft(rest, " \t")))
	partial := prefix[argStart:]

	// A leading quote is not part of the name being matched.
	searchTerm := strings.TrimPrefix(partial, `"`)
	inQuotes := searchTerm != partial

	var candidates []string
	switch {
	case contains(localCommands, command):
		candidates = localFiles(searchTerm)
	case contains(c.remoteCommands, command):
		candidates = matchingPrefix(c.remoteFiles.Get(), searchTerm)
	default:
		return nil, 0
	}

	if inQuotes {
		// The opening quote is already typed, so close it on names that need it.
		for i, cand := range candidates {
			if strings.Contains(cand, " ") {
				candidates[i] = cand + `"`
			}
		}
	}

	return suffixes(candidates, searchTerm)
}

// suffixes converts full candidates into the text to insert after typed.
func suffixes(candidates []string, typed string) ([][]rune, int) {
	if len(candidates) == 0 {
		return nil, 0
	}
	out := make([][]rune, 0, len(candidates))
	for _, cand := range candidates {
		if len(cand) < len(typed) {
			continue
		}
		out = append(out, []rune(cand[len(typed):]))
	}
	return out, len([]rune(typed))
}

func matchingPrefix(values []string, prefix string) []string {
	var out []string
	for _, v := range values {
		if strings.HasPrefix(v, prefix) {
			out = append(out, v)
		}
	}
	return out
}

func contains(values []string, target string) bool {
	for _, v := range values {
		if v == target {
			return true
		}
	}
	return false
}

// localFiles lists the local files and directories completing partialPath.
// Directories come back with a trailing separator.
func localFiles(partialPath string) []string {
	searchDir, prefix := splitLocalPath(partialPath)

	entries, err := os.ReadDir(searchDir)
	if err != nil {
		return nil
	}

	separator := "/"
	if strings.Contains(searchDir, `\`) {
		separator = `\`
	}

	var results []string
	for _, entry := range entries {
		name := entry.Name()

		// Hidden files only show up once the user asks for them.
		if strings.HasPrefix(name, ".") && !strings.HasPrefix(prefix, ".") {
			continue
		}
		if !strings.HasPrefix(name, prefix) {
			continue
		}

		fullPath := name
		if searchDir != "." {
			fullPath = strings.TrimRight(searchDir, `/\`) + separator + name
		}

		if entry.IsDir() {
			sep := "/"
			if strings.Contains(fullPath, `\`) {
				sep = `\`
			}
			fullPath += sep
		}
		results = append(results, fullPath)
	}

	sort.Strings(results)
	return results
}

// splitLocalPath decides which directory to scan and which prefix to match.
func splitLocalPath(partialPath string) (dir, prefix string) {
	switch {
	case partialPath == "":
		return ".", ""
	case strings.HasSuffix(partialPath, "/"), strings.HasSuffix(partialPath, `\`):
		// The user typed a separator: complete inside that directory.
		return partialPath, ""
	}

	parent := filepath.Dir(partialPath)
	if parent == "" {
		parent = "."
	}
	return parent, filepath.Base(partialPath)
}
