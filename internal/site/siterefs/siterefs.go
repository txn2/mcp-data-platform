// Package siterefs finds the addresses that a file of a site names, with
// where each is in the text, so that the pages that use a file can be counted
// and an address changed when a file moves (#3388).
package siterefs

import (
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
)

// slash stands between the folders of an address, and before the first.
const slash = "/"

// Ref is an address in a text: text[Start:End].
type Ref struct {
	Start, End int
	Raw        string
}

var (
	attribute = regexp.MustCompile(`(?i)[\s"'](?:href|src|action|formaction|poster|data-src)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^"'\s>{}]+))`)
	srcset    = regexp.MustCompile(`(?i)[\s"'](?:srcset|imagesrcset)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	candidate = regexp.MustCompile(`(?:^|,)\s*([^\s,]+)`)
	cssURL    = regexp.MustCompile(`(?i)url\(\s*(?:"([^"]*)"|'([^']*)'|([^)"'\s]+))\s*\)`)
	cssImport = regexp.MustCompile(`(?i)@import\s+(?:"([^"]*)"|'([^']*)')`)
	markdown  = regexp.MustCompile(`\]\(\s*<?([^)\s>]+)`)
	// quoted is a whole string that is an address from the top of the site,
	// as data files, scripts and templates hold them, and field one without
	// quotes in the front matter of a page.
	quoted = regexp.MustCompile("[\"'`](/[^\"'`\\s\\\\<>{}]*)[\"'`]")
	field  = regexp.MustCompile(`(?m)^[ \t-]*[\w-]+:[ \t]+(/[^\s"'#{}]*)[ \t]*$`)
)

// Find is every address in a text of the kind the file's name says, in the
// order they stand.
func Find(name, text string) []Ref {
	var out []Ref
	switch strings.ToLower(path.Ext(name)) {
	case ".css":
		out = collect(text, cssURL, cssImport)
	case ".html", ".htm", ".md", ".markdown", ".xml", ".svg", ".liquid":
		out = append(collect(text, attribute, cssURL, cssImport, markdown, quoted, field), candidates(text)...)
	default:
		out = collect(text, quoted, field)
	}
	slices.SortStableFunc(out, func(a, b Ref) int { return a.Start - b.Start })
	kept := out[:0]
	for _, r := range out {
		if len(kept) == 0 || r.Start >= kept[len(kept)-1].End {
			kept = append(kept, r)
		}
	}
	return kept
}

func collect(text string, kinds ...*regexp.Regexp) []Ref {
	var out []Ref
	for _, re := range kinds {
		for _, m := range re.FindAllStringSubmatchIndex(text, -1) {
			for g := 2; g < len(m); g += 2 {
				if m[g] >= 0 && m[g+1] > m[g] {
					out = append(out, Ref{Start: m[g], End: m[g+1], Raw: text[m[g]:m[g+1]]})
				}
			}
		}
	}
	return out
}

func candidates(text string) []Ref {
	var out []Ref
	for _, list := range collect(text, srcset) {
		for _, m := range candidate.FindAllStringSubmatchIndex(list.Raw, -1) {
			out = append(out, Ref{Start: list.Start + m[2], End: list.Start + m[3], Raw: list.Raw[m[2]:m[3]]})
		}
	}
	return out
}

// Address is where r leads, from the top of the site, "" when it leaves the
// site or names a place on its own page. from is the address of the file that
// has it, "" for a template, which only an address from the top of the site can
// be read in.
func (r Ref) Address(from string) string {
	u, err := url.Parse(strings.TrimSpace(r.Raw))
	if err != nil || u.Scheme != "" || u.Host != "" || u.Path == "" || from == "" && !strings.HasPrefix(u.Path, slash) {
		return ""
	}
	to := u.Path
	if !strings.HasPrefix(to, slash) {
		to = path.Dir(from) + slash + to
	}
	clean := path.Clean(to)
	if clean != slash && strings.HasSuffix(to, slash) {
		clean += slash
	}
	return clean
}

// Moved is r's text naming to instead, with its query and fragment, written
// from the top of the site or, when r was not, from the folder of from.
func (r Ref) Moved(from, to string) string {
	u, err := url.Parse(strings.TrimSpace(r.Raw))
	if err != nil {
		return r.Raw
	}
	relative := !strings.HasPrefix(u.Path, slash)
	u.Path, u.RawPath = to, ""
	if relative {
		u.Path = relativeTo(path.Dir(from), to)
	}
	return u.String()
}

// relativeTo is the address to as a page in the folder dir writes it.
func relativeTo(dir, to string) string {
	have, want := parts(dir), strings.Split(strings.TrimPrefix(to, slash), slash)
	n := 0
	for n < len(have) && n < len(want)-1 && have[n] == want[n] {
		n++
	}
	out := strings.Repeat("../", len(have)-n) + strings.Join(want[n:], slash)
	if out == "" {
		return "./"
	}
	return out
}

func parts(dir string) []string {
	if dir = strings.Trim(dir, slash); dir == "" || dir == "." {
		return nil
	}
	return strings.Split(dir, slash)
}
