package sitecompare

import (
	"bytes"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	// excerptLines is how many lines of each side an excerpt gives.
	excerptLines = 3
	// excerptWindow is how many lines after the first difference are read to
	// find where the two sides are the same again.
	excerptWindow = 40
	// lineBytes bounds one line of an excerpt, and lineBefore how much of a
	// longer one comes before the difference.
	lineBytes  = 200
	lineBefore = 60
)

// Line is one line of a file.
type Line struct {
	Line int    `json:"line" example:"42"`
	Text string `json:"text" example:"<footer>Open every day</footer>"`
}

// Excerpt is the first lines two files differ in. A side is empty when the
// other added or removed lines there.
type Excerpt struct {
	From []Line `json:"from"`
	To   []Line `json:"to"`
}

// contrast compares two texts: nil when they differ by whitespace alone, else
// the first lines they differ in.
func contrast(from, to []byte, f form) *Excerpt {
	a, b := normalize(from, f), normalize(to, f)
	p := commonPrefix(a.body, b.body)
	if p == len(a.body) && p == len(b.body) {
		return nil
	}
	was, is := linesAt(from, a.source(p)), linesAt(to, b.source(p))
	i, j := apart(was, is)
	return &Excerpt{From: shown(was[:i]), To: shown(is[:j])}
}

// commonPrefix is how long the texts are the same, to the start of a character.
func commonPrefix(a, b []byte) int {
	n := min(len(a), len(b))
	p := 0
	for p < n && a[p] == b[p] {
		p++
	}
	for p > 0 && p < len(a) && !utf8.RuneStart(a[p]) {
		p--
	}
	return p
}

// textLine is a line read for an excerpt: col is where in it the difference is.
type textLine struct {
	number int
	text   []byte
	col    int
}

// linesAt is the lines of body from the one at offset at, blank ones left out.
func linesAt(body []byte, at int) []textLine {
	start := bytes.LastIndexByte(body[:at], '\n') + 1
	number, col := 1+bytes.Count(body[:start], []byte{'\n'}), at-start
	var out []textLine
	for rest := body[start:]; len(rest) > 0 && len(out) < excerptWindow; number++ {
		line, after, _ := bytes.Cut(rest, []byte{'\n'})
		rest = after
		if len(bytes.TrimSpace(line)) > 0 {
			out = append(out, textLine{number: number, text: bytes.TrimRight(line, "\r"), col: col})
		}
		col = 0 // only the first line holds the difference
	}
	return out
}

// apart is how many lines of each side come before the two are the same again:
// both 1 when they are the same line but for its whitespace.
func apart(a, b []textLine) (i, j int) {
	at := map[string]int{}
	for k, line := range slices.Backward(b) { // the first of two equal lines is kept
		at[words(line.text)] = k
	}
	i, j = len(a), len(b)
	for k := range a {
		if m, ok := at[words(a[k].text)]; ok && k+m < i+j {
			i, j = k, m
		}
	}
	if i == 0 && j == 0 {
		return min(1, len(a)), min(1, len(b))
	}
	return i, j
}

func words(line []byte) string { return string(bytes.Join(bytes.Fields(line), []byte{' '})) }

// shown is the first of the lines, each cut to lineBytes around the difference.
func shown(lines []textLine) []Line {
	n := min(len(lines), excerptLines)
	out := make([]Line, 0, n)
	for _, l := range lines[:n] {
		out = append(out, Line{Line: l.number, Text: cut(l.text, l.col)})
	}
	return out
}

func cut(text []byte, col int) string {
	if len(text) <= lineBytes {
		return strings.ToValidUTF8(string(text), "�")
	}
	from := max(min(col-lineBefore, len(text)-lineBytes), 0)
	for from > 0 && !utf8.RuneStart(text[from]) {
		from--
	}
	to := min(from+lineBytes, len(text))
	for to > from && to < len(text) && !utf8.RuneStart(text[to]) {
		to--
	}
	out := strings.ToValidUTF8(string(text[from:to]), "�")
	if from > 0 {
		out = "…" + out
	}
	if to < len(text) {
		out += "…"
	}
	return out
}
