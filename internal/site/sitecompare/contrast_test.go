package sitecompare

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestContrast_WhitespaceAlone: indenting a page, and nothing else, is no
// difference, whichever tags it moves.
func TestContrast_WhitespaceAlone(t *testing.T) {
	for name, pair := range map[string][2]string{
		"an indented layout":        {"<body>\n<main>\n<p>Open  every\nday</p>\n</main>\n</body>\n", "<body>\n    <main>\n\t<p>Open every day</p>\r\n    </main>\n</body>"},
		"a block moved to its line": {"<ul><li>a</li><li>b</li></ul>", "<ul>\n  <li>a</li>\n  <li>b</li>\n</ul>\n"},
		"inside a tag":              {`<a href="/x"  class="b">x</a><br/><p>y`, "<a\n  href=\"/x\"\n  class=\"b\"\n>x</a><br /><p >y"},
		"a comment and the doctype": {"<!doctype  html>\n<!-- a  b --><p>x", "<!doctype html><!-- a b -->\n<p>x"},
		"beside a kept block":       {"<p>x</p><pre>a  b</pre><p>y", "<p>x</p>\n<pre>a  b</pre>\n\n<p>y"},
		"an unfinished tag":         {"<p>a  b<a href", "<p>a b<a href"},
	} {
		assert.Nil(t, contrast([]byte(pair[0]), []byte(pair[1]), formHTML), name)
	}
	assert.Nil(t, contrast([]byte("<urlset>\n<url><loc>a</loc></url>"), []byte("<urlset>\n\n   <url><loc>a</loc></url>"), formXML))
}

// TestContrast_WhatAReaderSees: whitespace in pre, textarea, script and style,
// in an attribute's value, and where there was none between words, is a
// difference; so is any in a file that is no markup.
func TestContrast_WhatAReaderSees(t *testing.T) {
	for name, pair := range map[string][2]string{
		"pre":                 {"<pre>a  b</pre>", "<pre>a b</pre>"},
		"inside a tag in pre": {"<pre><b>a</b>  c</pre>", "<pre><b>a</b> c</pre>"},
		"textarea":            {"<textarea>a\nb</textarea>", "<textarea>a b</textarea>"},
		"script":              {"<script>let a = 'x  y'</script>", "<script>let a = 'x y'</script>"},
		"style":               {"<style>a{ }</style>", "<style>a{}</style>"},
		"an attribute":        {`<input value="a  b">`, `<input value="a b">`},
		"a word split":        {"<p>every day</p>", "<p>everyday</p>"},
		"beside an inline":    {"<b>a</b> <i>b</i>", "<b>a</b><i>b</i>"},
	} {
		assert.NotNil(t, contrast([]byte(pair[0]), []byte(pair[1]), formHTML), name)
	}
	assert.NotNil(t, contrast([]byte("a:  b"), []byte("a: b"), formExact))
	assert.NotNil(t, contrast([]byte("<a><b/></a>"), []byte("<a> <b/></a>"), formXML), "XML has no blocks")
}

func TestFormOf(t *testing.T) {
	for ct, want := range map[string]form{
		"text/html; charset=utf-8": formHTML, "application/xhtml+xml": formHTML, "application/xml": formXML, "text/xml": formXML,
		"image/svg+xml": formXML, "application/rss+xml": formXML, "text/css": formExact, "application/json": formExact, "text/plain": formExact,
	} {
		assert.Equal(t, want, formOf(ct), ct)
	}
}

// TestContrast_Excerpt: the lines given are the first that differ, by their
// number in each file, whatever was indented before them.
func TestContrast_Excerpt(t *testing.T) {
	page := func(indent, footer, extra string) []byte {
		return []byte("<body>\n" + indent + "<h1>Harbor</h1>\n\n" + indent + "<p>Text</p>\n" + extra + indent + "<footer>" + footer + "</footer>\n</body>\n")
	}
	got := contrast(page("", "Open daily", ""), page("    ", "Open weekly", ""), formHTML)
	require.NotNil(t, got)
	assert.Equal(t, &Excerpt{
		From: []Line{{5, "<footer>Open daily</footer>"}}, To: []Line{{5, "    <footer>Open weekly</footer>"}},
	}, got)

	got = contrast(page("", "Open", ""), page("", "Open", "<p>New</p>\n<p>Newer</p>\n"), formHTML)
	assert.Equal(t, &Excerpt{From: []Line{}, To: []Line{{5, "<p>New</p>"}, {6, "<p>Newer</p>"}}}, got, "lines added take none from the other side")
	got = contrast(page("", "Open", "<p>Gone</p>\n"), page("", "Open", ""), formHTML)
	assert.Equal(t, &Excerpt{From: []Line{{5, "<p>Gone</p>"}}, To: []Line{}}, got)

	got = contrast([]byte("<p>x</p>\n<pre>a  b</pre>\n<p>y</p>"), []byte("<p>x</p>\n<pre>a b</pre>\n<p>y</p>"), formHTML)
	assert.Equal(t, &Excerpt{From: []Line{{2, "<pre>a  b</pre>"}}, To: []Line{{2, "<pre>a b</pre>"}}}, got)

	got = contrast([]byte("a\nb\n"), []byte("a\nb\nc\n"), formExact)
	assert.Equal(t, &Excerpt{From: []Line{}, To: []Line{{3, "c"}}}, got, "text added at the end")
	got = contrast(nil, []byte("one\n"), formHTML)
	assert.Equal(t, &Excerpt{From: []Line{}, To: []Line{{1, "one"}}}, got)
}

// TestContrast_ExcerptIsBounded: few lines, and of a long one the part around
// the difference, cut between characters.
func TestContrast_ExcerptIsBounded(t *testing.T) {
	long := strings.Repeat("é", 5000)
	got := contrast([]byte("<p>"+long+"old"+long), []byte("<p>"+long+"new"+long), formHTML)
	require.Len(t, got.From, 1)
	assert.Contains(t, got.From[0].Text, "old")
	assert.Contains(t, got.To[0].Text, "new")
	for _, l := range []string{got.From[0].Text, got.To[0].Text} {
		assert.LessOrEqual(t, len(l), lineBytes+2*len("…")+1)
		assert.True(t, strings.HasPrefix(l, "…") && strings.HasSuffix(l, "…"))
		assert.NotContains(t, l, "�")
	}
	assert.Equal(t, "é", strings.Trim(got.From[0].Text, "…old")[:2])

	got = contrast(bytes.Repeat([]byte("a\n"), 500), bytes.Repeat([]byte("b\n"), 500), formExact)
	assert.Len(t, got.From, excerptLines)
	assert.Len(t, got.To, excerptLines)
	got = contrast([]byte{'a', 0xff}, []byte{'a', 0xfe}, formExact)
	assert.Equal(t, "a�", got.From[0].Text, "bytes that are no text are not sent as they are")
}

// TestNormalize_SourceFindsEachByte: every byte kept is found where it was.
func TestNormalize_SourceFindsEachByte(t *testing.T) {
	src := []byte("<div  id='a b' >\n\n  one   two <b> three</b>\n<pre> x  y </pre> <script> a  = 1 </script >\n</div>  \n")
	n := normalize(src, formHTML)
	for p, c := range n.body {
		at := src[n.source(p)]
		if c == ' ' {
			assert.True(t, isSpace(at))
			continue
		}
		assert.Equal(t, string(c), string(at), "byte %d", p)
	}
	assert.Equal(t, "<div id='a b'>one two <b> three</b><pre> x  y </pre><script> a  = 1 </script></div>", string(n.body))
	assert.Equal(t, len(src), n.source(len(n.body)))
	assert.Zero(t, normalize(nil, formHTML).source(0))
}

// FuzzContrast: no page makes it fail, a page is the same as itself, and the
// lines given are lines of the page.
func FuzzContrast(f *testing.F) {
	f.Add([]byte("<p>a</p>\n<pre>b"), []byte("<p>a <b"))
	f.Add([]byte("<svg/><textarea>\xff"), []byte("<a href='x"))
	f.Fuzz(func(t *testing.T, a, b []byte) {
		for _, as := range []form{formExact, formXML, formHTML} {
			assert.Nil(t, contrast(a, a, as))
			if got := contrast(a, b, as); got != nil {
				assert.LessOrEqual(t, len(got.From), excerptLines)
				assert.LessOrEqual(t, len(got.To), excerptLines)
			}
		}
	})
}
