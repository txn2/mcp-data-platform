package sitecompare

import (
	"bytes"
	"slices"
	"sort"
	"strings"

	"golang.org/x/net/html"

	"github.com/txn2/mcp-data-platform/pkg/contenttype"
)

// Two pages are the same but for whitespace when each run of spaces, tabs and
// line ends in them is read as one space. A run beside a tag that starts or
// ends a block is read as nothing, since a browser shows none there and
// indenting a layout adds it where there was none. What a reader can see is
// kept as written: the text of pre and textarea, a script, a style, and the
// value of an attribute.

// form is how a file's whitespace is read.
type form int

const (
	formExact form = iota // every character counts
	formXML               // runs are one space
	formHTML              // and nothing beside a block's tag
)

// formOf is how a file of a content type is read. A script, a stylesheet, JSON
// and plain text count every character.
func formOf(contentType string) form {
	switch norm := contenttype.Normalize(contentType); {
	case norm == contenttype.HTML || norm == contenttype.XHTML:
		return formHTML
	case norm == "text/xml" || norm == "application/xml" || strings.HasSuffix(norm, "+xml"):
		return formXML
	}
	return formExact
}

// blockTags start or end a block, or stand where no text does.
var blockTags = func() map[string]bool { // a fixed set
	tags := map[string]bool{}
	for name := range strings.FieldsSeq(`html head body meta link base title script style template noscript header footer main nav
		section article aside div p ul ol li dl dt dd h1 h2 h3 h4 h5 h6 hgroup table thead tbody tfoot tr td th caption colgroup col
		form fieldset legend figure figcaption blockquote pre hr br address details summary dialog menu search`) {
		tags[name] = true
	}
	return tags
}()

// keptTags hold text whose whitespace a reader can see or a program reads.
var keptTags = map[string]bool{"pre": true, "textarea": true, "script": true, "style": true}

// normal is a file with its whitespace read as form says, and where each part
// of it was in the file.
type normal struct {
	body []byte
	runs []run
	size int // the file's length
}

// run is a stretch of body copied from the file at src.
type run struct{ at, src int }

// source is the offset in the file of the byte at p of body, the file's length
// past its end.
func (n *normal) source(p int) int {
	if p >= len(n.body) || len(n.runs) == 0 {
		return n.size
	}
	i := sort.Search(len(n.runs), func(i int) bool { return n.runs[i].at > p }) - 1
	return n.runs[i].src + p - n.runs[i].at
}

// normalize reads src as f says.
func normalize(src []byte, f form) *normal {
	if f == formExact {
		return &normal{body: src, runs: []run{{}}, size: len(src)}
	}
	w := writer{out: normal{body: make([]byte, 0, len(src)), size: len(src)}, quiet: true}
	z := html.NewTokenizer(bytes.NewReader(src))
	at := 0
	for {
		kind := z.Next()
		raw := z.Raw()
		if kind == html.ErrorToken {
			break
		}
		// Raw is read again from src: the tokenizer reuses its buffer.
		w.token(kind, src[at:min(at+len(raw), len(src))], at, f)
		at += len(raw)
	}
	if at < len(src) {
		w.verbatim(src[at:], at) // an unfinished tag
	}
	return &w.out
}

// writer writes a normal.
type writer struct {
	out normal
	// pending is a run of whitespace not yet written, first at gap.
	pending bool
	gap     int
	// quiet is right after a block's tag, where whitespace is nothing.
	quiet bool
	// kept is the open tags whose text is kept as written.
	kept []string
}

func (w *writer) token(kind html.TokenType, raw []byte, at int, f form) {
	switch kind {
	case html.TextToken:
		if len(w.kept) > 0 {
			w.verbatim(raw, at)
			return
		}
		w.collapse(raw, at)
	case html.StartTagToken, html.EndTagToken, html.SelfClosingTagToken:
		name := tagName(raw)
		block := f == formHTML && blockTags[name]
		if block && len(w.kept) == 0 {
			w.pending = false
		}
		w.tag(raw, at)
		if w.quiet = block; keptTags[name] {
			w.keep(name, kind)
		}
	default: // a comment or the doctype
		w.collapse(raw, at)
		w.quiet = kind == html.DoctypeToken
	}
}

// keep opens or closes a tag whose text is kept.
func (w *writer) keep(name string, kind html.TokenType) {
	switch kind {
	case html.StartTagToken:
		w.kept = append(w.kept, name)
	case html.EndTagToken:
		if i := slices.Index(w.kept, name); i >= 0 {
			w.kept = slices.Delete(w.kept, i, i+1)
		}
	default: // closed by itself, holding nothing
	}
}

// tagName is the lowercase name of a tag's source.
func tagName(raw []byte) string {
	name := bytes.TrimLeft(raw, "</")
	if i := bytes.IndexAny(name, " \t\r\n\f/>"); i >= 0 {
		name = name[:i]
	}
	return strings.ToLower(string(name))
}

// tag writes a tag's source, the whitespace outside its attributes' values
// collapsed: <p > is <p>, and <br /> is <br/>.
func (w *writer) tag(raw []byte, at int) {
	from, end := 0, len(raw)-1
	if end > 0 && raw[end-1] == '/' {
		end--
	}
	for i := 0; i < len(raw); i++ {
		if n := valueLen(raw, i); n > 0 {
			i += n - 1
			continue
		}
		if !isSpace(raw[i]) {
			continue
		}
		w.verbatim(raw[from:i], at+from)
		w.space(at + i)
		from = i + 1
	}
	if from == end {
		w.pending = false
	}
	w.verbatim(raw[from:], at+from)
}

// valueLen is how long the quoted attribute value starting at i is, 0 when none
// starts there. One that never closes is the rest of the tag.
func valueLen(raw []byte, i int) int {
	if q := raw[i]; q != '"' && q != '\'' || !bytes.HasSuffix(bytes.TrimRight(raw[:i], " \t\r\n\f"), []byte{'='}) {
		return 0
	}
	if n := bytes.IndexByte(raw[i+1:], raw[i]); n >= 0 {
		return n + 2 // both quotes
	}
	return len(raw) - i
}

// collapse writes text with each run of whitespace one space.
func (w *writer) collapse(raw []byte, at int) {
	from := 0
	for i, c := range raw {
		if !isSpace(c) {
			continue
		}
		w.verbatim(raw[from:i], at+from)
		w.space(at + i)
		from = i + 1
	}
	w.verbatim(raw[from:], at+from)
}

func (w *writer) space(at int) {
	if !w.pending && !w.quiet {
		w.pending, w.gap = true, at
	}
}

// verbatim writes b, which was at in the file, after any whitespace before it.
func (w *writer) verbatim(b []byte, at int) {
	if len(b) == 0 {
		return
	}
	if w.pending {
		w.out.add([]byte{' '}, w.gap)
	}
	w.pending, w.quiet = false, false
	w.out.add(b, at)
}

func (n *normal) add(b []byte, src int) {
	if last := len(n.runs) - 1; last < 0 || n.runs[last].src+len(n.body)-n.runs[last].at != src {
		n.runs = append(n.runs, run{at: len(n.body), src: src})
	}
	n.body = append(n.body, b...)
}

func isSpace(c byte) bool { return c == ' ' || c == '\n' || c == '\t' || c == '\r' || c == '\f' }
