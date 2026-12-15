// Package siteescape keeps what a content record holds from becoming code on
// the site it is shown on (#2955). A person who can write a folder may not
// manage the site whose templates read it.
//
// A template may put a record's text anywhere: in the page, in an attribute,
// in a script. What has to be escaped there differs, and is known only once
// the page is whole. So a record's strings are marked as they are loaded: each
// character that could end what it sits in is replaced by one private-use
// character standing for it. To an HTML parser a mark is never syntax, so the
// finished page has exactly the structure its template gave it. Page then
// writes each mark out as that character escaped for where it landed.
//
// A template's filters and comparisons name the characters themselves, so the
// renderer matches through match.go, where a mark equals the character it
// stands for (#3080); the text they return keeps its marks.
package siteescape

import (
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// The characters marked, and the first private-use character standing for one.
// openTag and closeTag stand for the < and > of a tag Mark let through.
const (
	special        = "<>\"'&\\`(){}=;:/"
	firstMark rune = 0x10F700
	openTag   rune = firstMark + 0x40
	closeTag  rune = firstMark + 0x41
	// longestScheme is the length of the longest known scheme.
	longestScheme = len("mailto")
)

// markOf is the mark that stands for r, false for a character that is not
// marked.
func markOf(r rune) (rune, bool) {
	mark := firstMark
	for _, c := range special {
		if c == r {
			return mark, true
		}
		mark++
	}
	return r, false
}

func isMark(r rune) bool { return r >= firstMark && r <= closeTag }

// marked reports whether s holds a mark.
func marked(s string) bool { return strings.ContainsFunc(s, isMark) }

// unmark is the character a mark stands for, r itself for any other.
func unmark(r rune) rune {
	switch {
	case r == openTag:
		return '<'
	case r == closeTag:
		return '>'
	case isMark(r) && int(r-firstMark) < len(special):
		return rune(special[r-firstMark])
	case isMark(r):
		return -1
	}
	return r
}

// Plain is s with each mark as the character it stands for.
func Plain(s string) string {
	if !marked(s) {
		return s
	}
	return strings.Map(unmark, s)
}

func drop(s string) string {
	return strings.Map(func(r rune) rune {
		if isMark(r) {
			return -1
		}
		return r
	}, s)
}

var (
	looksLikeHTML = regexp.MustCompile(`<[a-zA-Z/!?]`)
	// knownScheme are the URL schemes that run nothing, and plainColon what a
	// colon may follow unmarked: one of them, or a digit, as in a time.
	knownScheme = regexp.MustCompile(`^(?i:https?|mailto|tel|sms):`)
	plainColon  = regexp.MustCompile(`(?i:\d|https?|mailto|tel|sms)$`)
)

// Mark is a record's string as templates may hold it. HTML in it is reduced to
// what Sanitize allows, and stays HTML where a page shows it as text.
func Mark(s string) string {
	s = drop(s)
	if looksLikeHTML.MatchString(s) {
		return markHTML(Sanitize(s))
	}
	return markText(s)
}

// markText marks s, but for the characters most text is written with: a slash
// is marked only in a tag, and a colon only where it could end a URL's scheme,
// whatever a filter cuts from before it.
func markText(s string) string {
	var b strings.Builder
	for i, r := range s {
		mark, ok := markOf(r)
		if !ok || r == '/' || (r == ':' && plainColon.MatchString(s[max(0, i-longestScheme):i])) {
			mark = r
		}
		_, _ = b.WriteRune(mark)
	}
	return b.String()
}

// markHTML marks sanitized HTML, its tags kept apart from its text.
func markHTML(s string) string {
	var b strings.Builder
	for s != "" {
		start := strings.IndexByte(s, '<')
		if start < 0 {
			break
		}
		end := strings.IndexByte(s[start:], '>')
		if end < 0 {
			break
		}
		_, _ = b.WriteString(markText(s[:start]))
		_, _ = b.WriteRune(openTag)
		_, _ = b.WriteString(markAll(s[start+1 : start+end]))
		_, _ = b.WriteRune(closeTag)
		s = s[start+end+1:]
	}
	_, _ = b.WriteString(markText(s))
	return b.String()
}

func markAll(s string) string {
	return strings.Map(func(r rune) rune {
		mark, _ := markOf(r)
		return mark
	}, s)
}

var tagRun = regexp.MustCompile(fmt.Sprintf("%c[^%c%c<>\"']*%c", openTag, openTag, closeTag, closeTag))

// StripTags removes the tags Mark let through.
func StripTags(s string) string { return tagRun.ReplaceAllString(s, "") }

// encodedMark is a mark as Markdown writes one in a link.
var encodedMark = regexp.MustCompile(`(?i)%F4%8F%9[CD]%[89AB][0-9A-F]`)

// Escape is a file a render produced, with every mark in it escaped for where
// it landed.
func Escape(name string, body []byte) []byte {
	s := encodedMark.ReplaceAllStringFunc(string(body), func(m string) string {
		out, _ := url.PathUnescape(m)
		return out
	})
	if !marked(s) {
		return body
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".html", ".htm":
		return []byte(page(s))
	case ".xml", ".svg", ".xhtml", ".rss", ".atom":
		return []byte(xmlText(s))
	case ".json", ".webmanifest", ".js", ".mjs", ".cjs":
		return []byte(scriptText(s))
	case ".css":
		return []byte(styleText(s))
	}
	return []byte(Plain(s))
}

// page escapes a whole HTML document. A tag's marks are escaped by attribute;
// text's by the element holding it.
func page(doc string) string {
	var out strings.Builder
	z := html.NewTokenizer(strings.NewReader(doc))
	within := atom.Atom(0)
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			break
		}
		raw := string(z.Raw()) // before Token, which overwrites it
		t := z.Token()
		switch kind {
		case html.StartTagToken, html.SelfClosingTagToken:
			within = t.DataAtom
			_, _ = out.WriteString(startTag(raw, t, kind))
		case html.EndTagToken:
			within = 0
			_, _ = out.WriteString(drop(raw))
		case html.TextToken:
			_, _ = out.WriteString(text(raw, within))
		default: // a comment or a doctype
			_, _ = out.WriteString(entities(drop(raw)))
		}
	}
	return out.String()
}

// text is the text inside an element, escaped for it.
func text(s string, within atom.Atom) string {
	if !marked(s) {
		return s
	}
	switch within {
	case atom.Script:
		return scriptText(s)
	case atom.Style:
		return styleText(s)
	case atom.Title, atom.Textarea, atom.Iframe, atom.Noembed, atom.Noframes, atom.Noscript, atom.Plaintext, atom.Xmp:
		return entities(StripTags(s))
	}
	return entities(openTags(s))
}

// openTags turns each tag Mark let through back into a tag. A filter may have
// cut one short or joined two, so each is sanitized again as it stands.
func openTags(s string) string {
	return tagRun.ReplaceAllStringFunc(s, func(tag string) string { return sanitizeTag(Plain(tag)) })
}

// entities escapes marks as HTML text. An ampersand is left as it is: a record
// may hold an entity, and one is only ever text.
func entities(s string) string {
	return escapeMarks(s, func(r rune) string {
		if r == '&' {
			return "&"
		}
		return html.EscapeString(string(r))
	})
}

// scriptText escapes marks as a JavaScript or JSON string does. Outside one an
// escape is a syntax error, so the script does not run at all.
func scriptText(s string) string {
	return escapeMarks(StripTags(s), func(r rune) string { return fmt.Sprintf(`\u%04x`, r) })
}

func styleText(s string) string {
	return escapeMarks(StripTags(s), func(r rune) string { return fmt.Sprintf(`\%06x`, r) })
}

func escapeMarks(s string, as func(rune) string) string {
	var b strings.Builder
	for _, r := range s {
		switch p := unmark(r); {
		case !isMark(r):
			_, _ = b.WriteRune(r)
		case p >= 0 && (p == ':' || p == '/'):
			_, _ = b.WriteRune(p)
		case p >= 0:
			_, _ = b.WriteString(as(p))
		}
	}
	return b.String()
}

// xmlText escapes marks in a feed or a sitemap. A CDATA section holds HTML as
// it is written, so it is kept, and cannot be ended from inside.
func xmlText(s string) string {
	const open, end = "<![CDATA[", "]]>"
	var b strings.Builder
	for {
		start := strings.Index(s, open)
		if start < 0 {
			return b.String() + xmlEntities(s)
		}
		_, _ = b.WriteString(xmlEntities(s[:start]) + open)
		body, rest, _ := strings.Cut(s[start+len(open):], end)
		_, _ = b.WriteString(strings.ReplaceAll(Plain(openTags(body)), end, "]]&gt;") + end)
		s = rest
	}
}

var entity = regexp.MustCompile(`^&(?:amp|lt|gt|quot|apos|#\d+|#x[0-9a-fA-F]+);`)

func xmlEntities(s string) string {
	s = StripTags(s)
	amp, _ := markOf('&')
	var b strings.Builder
	for i, r := range s {
		if r == amp && !entity.MatchString(Plain(s[i:min(len(s), i+16)])) {
			_, _ = b.WriteString("&amp;")
			continue
		}
		_, _ = b.WriteString(entities(string(r)))
	}
	return b.String()
}
