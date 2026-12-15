package siteescape

import (
	"strings"
	"unicode/utf8"
)

// A template's filters and comparisons name characters as they are written,
// and a record holds the marks standing for them (#3080). These match a mark
// with the character it stands for, so split: ";" finds a record's semicolons,
// while the text they return keeps the record's marks for Escape. Nothing here
// turns a record's mark back into its character in what is returned.

// comparedRune is the character a rune is compared as: a mark as what it stands for.
func comparedRune(r rune) rune {
	if p := unmark(r); p >= 0 {
		return p
	}
	return r
}

// Same reports whether a and b are the same text once each mark is read as the
// character it stands for.
func Same(a, b string) bool {
	if !marked(a) && !marked(b) {
		return a == b
	}
	return strings.Map(comparedRune, a) == strings.Map(comparedRune, b)
}

// Compared is s as it is compared and ordered: each mark as its character.
// It is never written into a page.
func Compared(s string) string {
	if !marked(s) {
		return s
	}
	return strings.Map(comparedRune, s)
}

// Index is the byte offset in s of the first text matching sub, -1 for none.
func Index(s, sub string) int {
	if !marked(s) && !marked(sub) {
		return strings.Index(s, sub)
	}
	for i := range s {
		if hasPrefix(s[i:], sub) {
			return i
		}
	}
	if sub == "" {
		return len(s)
	}
	return -1
}

// LastIndex is the byte offset in s of the last text matching sub, -1 for none.
func LastIndex(s, sub string) int {
	if !marked(s) && !marked(sub) {
		return strings.LastIndex(s, sub)
	}
	for i := len(s); i >= 0; i-- {
		if (i == len(s) || utf8.RuneStart(s[i])) && hasPrefix(s[i:], sub) {
			return i
		}
	}
	return -1
}

// Contains reports whether s holds text matching sub.
func Contains(s, sub string) bool { return Index(s, sub) >= 0 }

// matchLen is how many bytes of s match sub from its start, -1 for no match.
func matchLen(s, sub string) int {
	n := 0
	for _, want := range sub {
		got, size := utf8.DecodeRuneInString(s[n:])
		if size == 0 || comparedRune(got) != comparedRune(want) {
			return -1
		}
		n += size
	}
	return n
}

func hasPrefix(s, sub string) bool { return matchLen(s, sub) >= 0 }

// Replace is s with the first n matches of old replaced by repl, every match
// for n < 0. An empty old is put between every character, as strings.Replace
// does.
func Replace(s, old, repl string, n int) string {
	if !marked(s) && !marked(old) {
		return strings.Replace(s, old, repl, n)
	}
	if old == "" {
		return strings.Replace(s, old, repl, n)
	}
	var b strings.Builder
	for done := 0; n < 0 || done < n; done++ {
		at := Index(s, old)
		if at < 0 {
			break
		}
		_, _ = b.WriteString(s[:at])
		_, _ = b.WriteString(repl)
		s = s[at+matchLen(s[at:], old):]
	}
	_, _ = b.WriteString(s)
	return b.String()
}

// ReplaceLast is s with its last match of old replaced by repl.
func ReplaceLast(s, old, repl string) string {
	at := LastIndex(s, old)
	if at < 0 {
		return s
	}
	return s[:at] + repl + s[at+max(matchLen(s[at:], old), 0):]
}

// Split cuts s at each match of sep, as strings.Split does.
func Split(s, sep string) []string {
	if (!marked(s) && !marked(sep)) || sep == "" {
		return strings.Split(s, sep)
	}
	var out []string
	for {
		at := Index(s, sep)
		if at < 0 {
			return append(out, s)
		}
		out = append(out, s[:at])
		s = s[at+matchLen(s[at:], sep):]
	}
}
