package libscope

import "strings"

// topLevel is how a caller names the top level of a library where leaving the
// path out means something else, as a move does. It is stored as "".
const topLevel = "/"

// FilePath is the path a file is stored under for the one a caller wrote: ""
// for the top level of its library, which "/" names too (#3637).
func FilePath(raw string) string {
	p := strings.TrimSpace(raw)
	if p == topLevel {
		return ""
	}
	return p
}

// CheckFilePath checks the path a file is filed under: a folder's path, which folder
// checks, or "" for the top level of the library.
func CheckFilePath(p string, folder func(string) error) error {
	if p == "" {
		return nil
	}
	return folder(p)
}
