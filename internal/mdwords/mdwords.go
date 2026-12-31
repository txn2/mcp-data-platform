// Package mdwords is what a text written in Markdown says, without its marks:
// for a list, a notice and a line that name a comment by how it begins (#3731).
// A picture is said by its name, and never by its address.
package mdwords

import (
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

// most is how much of a text is read: far more than any line that is shown.
const most = 4 << 10

var parser = goldmark.New(goldmark.WithExtensions(extension.GFM)).Parser()

// First is the first line of source that has words, cut to limit characters
// with an ellipsis, "" for a text without any.
func First(source string, limit int) string {
	if len(source) > most {
		source = strings.ToValidUTF8(source[:most], "")
	}
	src := []byte(source)
	line := ""
	_ = ast.Walk(parser.Parse(text.NewReader(src)), func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering || n.Type() != ast.TypeBlock {
			return ast.WalkContinue, nil
		}
		line = lineOf(n, src)
		if line != "" {
			return ast.WalkStop, nil
		}
		return ast.WalkContinue, nil
	})
	if runes := []rune(line); len(runes) > limit {
		return strings.TrimSpace(string(runes[:limit])) + "…"
	}
	return line
}

// lineOf is the first line with words of one block, "" for one that only holds
// other blocks.
func lineOf(n ast.Node, src []byte) string {
	switch n.Kind() {
	case ast.KindFencedCodeBlock, ast.KindCodeBlock:
		lines := n.Lines()
		for i := range lines.Len() {
			seg := lines.At(i)
			if l := oneLine(string(seg.Value(src))); l != "" {
				return l
			}
		}
		return ""
	case extast.KindTableHeader:
		cells := []string{}
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			cells = append(cells, inline(c, src))
		}
		return oneLine(strings.Join(cells, " "))
	}
	if n.FirstChild() == nil || n.FirstChild().Type() != ast.TypeInline {
		return ""
	}
	for l := range strings.SplitSeq(inline(n, src), "\n") {
		if l = oneLine(l); l != "" {
			return l
		}
	}
	return ""
}

// inline is the words inside n, its line breaks kept.
func inline(n ast.Node, src []byte) string {
	var b strings.Builder
	_ = ast.Walk(n, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch t := n.(type) {
		case *ast.Text:
			seg := t.Segment.Value(src)
			if !t.IsRaw() && n.Parent().Kind() != ast.KindCodeSpan {
				seg = unescaped(seg)
			}
			_, _ = b.Write(seg)
			if t.SoftLineBreak() || t.HardLineBreak() {
				_ = b.WriteByte('\n')
			}
		case *ast.String:
			_, _ = b.Write(t.Value)
		case *ast.AutoLink:
			_, _ = b.Write(t.Label(src))
		}
		return ast.WalkContinue, nil
	})
	return b.String()
}

const escapable = "!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~"

// unescaped takes away the backslash before a mark that is meant as itself.
func unescaped(s []byte) []byte {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && strings.IndexByte(escapable, s[i+1]) >= 0 {
			i++
		}
		out = append(out, s[i])
	}
	return out
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
