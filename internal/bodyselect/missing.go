package bodyselect

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// The bounds of the note on names a select reads that the response does not
// have (#3090).
const (
	// mostNamed is how many names one note names.
	mostNamed = 10
	// mostDistance is the largest edit distance a suggested key may be at.
	mostDistance = 2
	// mostKeys is how many keys of the response are weighed for one name.
	mostKeys = 1024
	// mostMeasured is the longest name, in characters, an edit distance is
	// measured for.
	mostMeasured = 64
)

// MissingNote names each field the expression read from objects of the bodies
// it was applied to, and found in none of them, with the closest key those
// objects have: the same name in another case, then the same name with `_`
// and `-` removed, then the key at the smallest edit distance up to two. It
// names keys of the response and fields of the expression, never a value.
// It is empty when every field was found somewhere, even as null.
func (s *Selector) MissingNote() string {
	if s == nil {
		return ""
	}
	missing := s.reads.Missing()
	if len(missing) == 0 {
		return ""
	}
	parts := make([]string, 0, mostNamed+1)
	for _, m := range missing[:min(len(missing), mostNamed)] {
		one := m.Name + " is not in the response"
		if key := closest(m.Name, m.Keys); key != "" {
			one += "; did you mean " + key + "?"
		} else {
			one += "."
		}
		parts = append(parts, one)
	}
	if more := len(missing) - mostNamed; more > 0 {
		parts = append(parts, fmt.Sprintf("%d more names select reads are not in it either.", more))
	}
	return strings.Join(parts, " ")
}

// closest is the key of keys a caller most likely meant by name, or empty
// when none is close.
func closest(name string, keys []string) string {
	keys = keys[:min(len(keys), mostKeys)]
	for _, k := range keys {
		if strings.EqualFold(k, name) {
			return k
		}
	}
	bare := squashed(name)
	for _, k := range keys {
		if squashed(k) == bare {
			return k
		}
	}
	best, bestAt := "", mostDistance+1
	if utf8.RuneCountInString(name) > mostMeasured {
		return best
	}
	for _, k := range keys {
		if d := distance(name, k, mostDistance); d < bestAt {
			best, bestAt = k, d
		}
	}
	return best
}

// squashed is a name in lower case with its `_` and `-` removed.
func squashed(name string) string {
	return strings.Map(func(r rune) rune {
		if r == '_' || r == '-' {
			return -1
		}
		return r
	}, strings.ToLower(name))
}

// distance is the edit distance between a and b, or bound+1 when it is
// past bound: two strings whose lengths differ by more are not measured.
func distance(a, b string, bound int) int {
	if abs(utf8.RuneCountInString(a)-utf8.RuneCountInString(b)) > bound {
		return bound + 1
	}
	ra, rb := []rune(a), []rune(b)
	prev := []int{0}
	for j := range rb {
		prev = append(prev, j+1)
	}
	cur := slices.Clone(prev)
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return min(prev[len(rb)], bound+1)
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
