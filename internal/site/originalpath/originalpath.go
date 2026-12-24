// Package originalpath turns the path a page asks a mounted folder for into
// the address the file was filed at (#3568). A library lowercases a name and
// drops characters such as "@" and "(", and a folder's name is cut at 31
// characters, so a site built elsewhere asks for "Team Photos/Lobby
// (front).PNG" and the file is at "team-photos/lobby-front.png".
package originalpath

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/site/siterender"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

const slash = "/"

// maxLen bounds the path that is normalized; a longer one was never filed.
const maxLen = 1024

// Filed is the address a file given as rel is filed at under the same folder,
// by the rules that file one, and the name such a file is recorded to have been
// given (resource.Resource.DownloadName). The caller serves the file at that
// address only when it was given that name, so a spelling nobody wrote names
// nothing. It reports false when rel is an address already, or names nothing a
// file could be filed as: text that is not UTF-8, a control character, a
// backslash, or a folder name with no letter or digit.
//
// rel is a visitor's: what is returned is looked up as an address inside the
// mounted folder and is never part of a storage key.
func Filed(rel string) (at, name string, ok bool) {
	if len(rel) > maxLen || !utf8.ValidString(rel) || strings.ContainsFunc(rel, unfileable) {
		return "", "", false
	}
	segs := strings.Split(rel, slash)
	last := len(segs) - 1
	for i, s := range segs[:last] {
		if segs[i], ok = resource.FolderSegment(s); !ok {
			return "", "", false
		}
	}
	given := segs[last]
	filename, err := resource.SanitizeFilename(given)
	if err != nil {
		return "", "", false
	}
	segs[last] = filename
	at = strings.Join(segs, slash)
	if at == rel {
		return "", "", false
	}
	return at, (&resource.NewResource{OriginalFilename: given, Filename: filename}).GivenName(), true
}

// Ask is a path asked for under a mounted folder.
type Ask struct {
	Rel string
	// Content says the folder's records are pages: a record is no file of the
	// site.
	Content bool
	// Encoded says the path held an encoded slash, which no page wrote as a
	// file's name: only the address itself answers.
	Encoded bool
}

// Find is the file at the path asked for, read by at, else the one filed from
// it whose recorded name (given) is the one it ends in; nil when there is none.
func Find[T any](ask Ask, at func(address string) (*T, error), given func(*T) string) (*T, error) {
	read := func(address string) (*T, error) {
		if ask.Content && siterender.IsContentRecord(address) {
			var none *T
			return none, nil
		}
		return at(address)
	}
	f, err := read(ask.Rel)
	address, name, filed := Filed(ask.Rel)
	if err != nil || f != nil || !filed || ask.Encoded {
		return f, err
	}
	if f, err = read(address); err != nil || f == nil || given(f) != name {
		return nil, err
	}
	return f, nil
}

// unfileable is a character no file or folder's name was ever read with.
func unfileable(r rune) bool { return r == '\\' || unicode.IsControl(r) }
