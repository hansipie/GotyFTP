// Package pattern implements glob-style matching and filtering of file names.
package pattern

// Matches reports whether filename matches a glob pattern.
// Supported wildcards: * (any sequence of characters) and ? (single character).
func Matches(filename, pattern string) bool {
	return matchRunes([]rune(filename), []rune(pattern))
}

func matchRunes(name, pat []rune) bool {
	for {
		switch {
		case len(pat) == 0 && len(name) == 0:
			// Both exhausted, match!
			return true
		case len(pat) > 0 && pat[0] == '*':
			pat = pat[1:]
			// If * is at the end, it matches everything.
			if len(pat) == 0 {
				return true
			}
			// Try to match the rest of the pattern with the remaining name.
			for len(name) > 0 {
				if matchRunes(name, pat) {
					return true
				}
				name = name[1:]
			}
			return false
		case len(pat) > 0 && len(name) > 0 && pat[0] == '?':
			// ? matches any single character.
			pat, name = pat[1:], name[1:]
		case len(pat) > 0 && len(name) > 0 && pat[0] == name[0]:
			// Exact character match.
			pat, name = pat[1:], name[1:]
		default:
			return false
		}
	}
}

// Filter returns the file names matching the given pattern.
func Filter(filenames []string, pattern string) []string {
	var out []string
	for _, name := range filenames {
		if Matches(name, pattern) {
			out = append(out, name)
		}
	}
	return out
}
