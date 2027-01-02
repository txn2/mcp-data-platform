// Package mdwords is what a text written in Markdown says, without its marks:
// for a list, a notice and a line that name a comment by how it begins (#3731).
// A picture is said by its name, and never by its address.
package mdwords

import (
	"strings"
	"unicode/utf8"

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

// Start is how source begins, in one line of at most limit characters: for a list
// of texts (#3597). Its tables are left out, and the items of a list set apart.
func Start(source string, limit int) string {
	if len(source) > most {
		source = strings.ToValidUTF8(source[:most], "")
	}
	src := []byte(source)
	var out strings.Builder
	var before ast.Node
	_ = ast.Walk(parser.Parse(text.NewReader(src)), func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		switch {
		case !entering || n.Type() != ast.TypeBlock:
			return ast.WalkContinue, nil
		case n.Kind() == extast.KindTable:
			return ast.WalkSkipChildren, nil
		}
		words := wordsOf(n, src)
		if words == "" {
			return ast.WalkContinue, nil
		}
		if before != nil {
			_, _ = out.WriteString(between(before, n))
		}
		_, _ = out.WriteString(words)
		before = n
		return ast.WalkContinue, nil
	})
	return cut(out.String(), limit)
}

// What Around keeps before and after the place.
const (
	aroundBefore = 60
	aroundAfter  = 140
)

// Around is the words of source, in one line, around the first place that one of words
// is at: they are in lower case. It looks in at most limit characters.
func Around(source string, limit int, words []string) string {
	line := Start(source, limit)
	at := firstOf(strings.ToLower(line), words)
	// Lower case can be longer than what it is of, and the place then another one.
	if at > len(line) || !utf8.RuneStart((line + " ")[at]) {
		at = 0
	}
	before, after := []rune(line[:at]), []rune(line[at:])
	out := ""
	if len(before) > aroundBefore {
		before, out = before[len(before)-aroundBefore:], "…"
	}
	out += string(before)
	if len(after) > aroundAfter {
		return out + string(after[:aroundAfter]) + "…"
	}
	return out + string(after)
}

// firstOf is where the first of words begins in line, 0 where none is in it.
func firstOf(line string, words []string) int {
	first := -1
	for _, w := range words {
		if at := strings.Index(line, w); at >= 0 && (first < 0 || at < first) {
			first = at
		}
	}
	return max(first, 0)
}

// cut is s in at most limit characters, the last an ellipsis when it was longer.
func cut(s string, limit int) string {
	if runes := []rune(s); len(runes) > limit {
		return strings.TrimSpace(string(runes[:max(limit-1, 0)])) + "…"
	}
	return s
}

// between is what stands between the words of two blocks: the items of one list
// are set apart.
func between(a, b ast.Node) string {
	if in := listOf(b); in != nil && in == listOf(a) {
		return "; "
	}
	return " "
}

// listOf is the list whose item n is or begins, nil for a block that is in none.
func listOf(n ast.Node) ast.Node {
	for ; n != nil; n = n.Parent() {
		if n.Kind() == ast.KindList {
			return n
		}
	}
	return nil
}

// wordsOf is the words of one block in one line, "" for one that only holds
// other blocks.
func wordsOf(n ast.Node, src []byte) string {
	switch n.Kind() {
	case ast.KindFencedCodeBlock, ast.KindCodeBlock:
		var b strings.Builder
		for i := range n.Lines().Len() {
			seg := n.Lines().At(i)
			_, _ = b.Write(seg.Value(src))
		}
		return oneLine(b.String())
	}
	if n.FirstChild() == nil || n.FirstChild().Type() != ast.TypeInline {
		return ""
	}
	return oneLine(inline(n, src))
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
