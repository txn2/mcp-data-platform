// Package sentence finds the first sentence of a text that has no title of its
// own, such as an insight or a memory, which a list then shows as its name.
package sentence

import (
	"strings"
	"unicode"
)

const (
	// shortest keeps "Approx." or "1." from being a name.
	shortest = 12
	// longest is where a first sentence that goes on is cut.
	longest = 170
)

// First is the first sentence of text without the full stop at its end, and
// what comes after it. rest is the whole text when the sentence had to be cut.
func First(text string) (name, rest string) {
	text = strings.TrimSpace(text)
	line, after, _ := strings.Cut(text, "\n")
	line = strings.TrimSpace(strings.TrimLeft(line, "#"))
	runes := []rune(line)
	end := len(runes)
	for i := shortest - 1; i < len(runes); i++ {
		if strings.ContainsRune(".!?", runes[i]) && (i+1 == len(runes) || unicode.IsSpace(runes[i+1])) {
			end = i + 1
			break
		}
	}
	if end > longest {
		return strings.TrimSpace(string(runes[:longest-1])) + "…", text
	}
	name = strings.TrimSuffix(string(runes[:end]), ".")
	return strings.TrimSpace(name), strings.TrimSpace(string(runes[end:]) + "\n" + after)
}
