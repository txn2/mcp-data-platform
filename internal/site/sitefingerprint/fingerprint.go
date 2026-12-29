// Package sitefingerprint reads whether a site file's name carries a content
// hash, which is what lets the gateway cache it forever (taken out of sitegw
// for its size budget).
package sitefingerprint

import (
	"path"
	"slices"
	"strings"
)

// minHashLen is the shortest name segment read as a content hash.
const minHashLen = 8

// Has reports whether a file's name carries a content hash, which is
// what makes it safe to cache forever. A page never is: its address is what
// people keep. A segment is a hash when it is hex with letters and digits
// (site.3f2a9c1b.css), or mixes cases and digits (index-D1a2B3c4.js); a word
// with a number in it or a date is not. Nor are digits alone, though one hash in
// many is: a date, an order or a barcode reads the same, and a file kept forever
// by mistake is never seen to change, while one kept briefly is only asked for
// again.
func Has(base string) bool {
	ext := path.Ext(base)
	if ext == ".html" || ext == ".htm" {
		return false
	}
	stem := strings.TrimSuffix(base, ext)
	return slices.ContainsFunc(strings.FieldsFunc(stem, func(r rune) bool { return r == '.' || r == '-' }), hashSegment)
}

func hashSegment(s string) bool {
	if len(s) < minHashLen {
		return false
	}
	var seen hashRunes
	for _, r := range s {
		if !seen.add(r) {
			return false
		}
	}
	return seen.hashLike()
}

// hashRunes is which kinds of rune a name segment has held so far.
type hashRunes struct {
	digit, lower, upper, nonHex bool
}

// add records r, false for a rune no hash segment holds.
func (h *hashRunes) add(r rune) bool {
	switch {
	case r >= '0' && r <= '9':
		h.digit = true
	case r >= 'a' && r <= 'z':
		h.lower = true
		h.nonHex = h.nonHex || r > 'f'
	case r >= 'A' && r <= 'Z':
		h.upper = true
	case r != '_':
		return false
	}
	return true
}

// hashLike is the shape a hash has: hex with letters and digits, or digits
// with mixed case letters.
func (h *hashRunes) hashLike() bool {
	return h.digit && ((h.lower && !h.upper && !h.nonHex) || (h.lower && h.upper))
}
