// Package flowdoc reads what a script's author wrote about a function: the
// first sentence of the comment above it, at the top of its body, or of its
// docstring, which a flow diagram's boxes are captioned with, and the message
// of a fail().
package flowdoc

import (
	"regexp"
	"strings"

	"go.starlark.net/syntax"
)

// Caption is the first sentence of the comment the author wrote above a def,
// or at the top of its body, or else of its docstring. A script created since
// #1938 documents every function, so its every box carries a sentence a reader
// who does not read code can follow.
func Caption(d *syntax.DefStmt, maxRunes int) string {
	if cm := d.Comments(); cm != nil {
		if s := firstSentence(cm.Before, maxRunes); s != "" {
			return s
		}
	}
	if len(d.Body) == 0 {
		return ""
	}
	if cm := d.Body[0].Comments(); cm != nil {
		if s := firstSentence(cm.Before, maxRunes); s != "" {
			return s
		}
	}
	return DocSentence(d.Body[0], maxRunes)
}

// Above is the first sentence of the comment the author wrote above a
// statement, or "" when there is none.
func Above(s syntax.Stmt, maxRunes int) string {
	cm := s.Comments()
	if cm == nil {
		return ""
	}
	return firstSentence(cm.Before, maxRunes)
}

// DocSentence is the first sentence of a docstring statement, or "" when the
// statement is not one.
func DocSentence(s syntax.Stmt, maxRunes int) string {
	es, ok := s.(*syntax.ExprStmt)
	if !ok {
		return ""
	}
	lit, ok := es.X.(*syntax.Literal)
	if !ok {
		return ""
	}
	text, ok := lit.Value.(string)
	if !ok {
		return ""
	}
	lines := strings.Split(strings.TrimSpace(text), "\n")
	comments := make([]syntax.Comment, 0, len(lines))
	for _, l := range lines {
		comments = append(comments, syntax.Comment{Text: "# " + l})
	}
	return firstSentence(comments, maxRunes)
}

// firstSentence joins the comment lines of one paragraph up to its first full
// stop. A rule line (# ----) or a blank comment ends the paragraph.
func firstSentence(comments []syntax.Comment, maxRunes int) string {
	var parts []string
	for _, c := range comments {
		t := strings.TrimSpace(strings.TrimPrefix(c.Text, "#"))
		if t == "" || strings.HasPrefix(t, "---") || strings.HasPrefix(t, "===") {
			if len(parts) > 0 {
				break
			}
			continue
		}
		parts = append(parts, t)
		if strings.HasSuffix(t, ".") {
			break
		}
	}
	s := strings.Join(parts, " ")
	if i := strings.Index(s, ". "); i > 0 {
		s = s[:i+1]
	}
	return Clip(s, maxRunes)
}

// Clip shortens s to n runes.
func Clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// unknown stands in a message for a part the source computes.
const unknown = "…"

// placeholder is where a format string takes a value: %s, %d, {} or {name}.
var placeholder = regexp.MustCompile(`%[-+ #0-9.]*[a-zA-Z]|\{[^{}]*\}`)

// Message is the text of a message with unknown for each computed part, or
// "" when none of it is written in the source.
func Message(e syntax.Expr) string {
	text := messageParts(e)
	if strings.Trim(text, unknown+" ") == "" {
		return ""
	}
	return strings.Join(strings.Fields(text), " ")
}

func messageParts(e syntax.Expr) string {
	switch e := e.(type) {
	case *syntax.Literal:
		if s, ok := e.Value.(string); ok {
			return s
		}
	case *syntax.ParenExpr:
		return messageParts(e.X)
	case *syntax.BinaryExpr:
		switch e.Op {
		case syntax.PLUS:
			return messageParts(e.X) + messageParts(e.Y)
		case syntax.PERCENT:
			return placeholder.ReplaceAllString(messageParts(e.X), unknown)
		}
	case *syntax.CallExpr:
		if dot, ok := e.Fn.(*syntax.DotExpr); ok && dot.Name.Name == "format" {
			return placeholder.ReplaceAllString(messageParts(dot.X), unknown)
		}
	}
	return unknown
}
