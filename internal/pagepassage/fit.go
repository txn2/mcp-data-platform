package pagepassage

import (
	"encoding/json"
	"slices"
	"sort"
	"unicode/utf8"
)

// Fit cuts texts so that together they take at most total bytes of JSON and
// none takes more than each, and reports which were cut. What a short text
// leaves unused goes to the longer ones.
func Fit(texts []string, total, each int) (fitted []string, wasCut []bool) {
	fitted, wasCut = make([]string, len(texts)), make([]bool, len(texts))
	sizes, order := make([]int, len(texts)), make([]int, len(texts))
	for i, t := range texts {
		sizes[i], order[i] = jsonSize(t), i
	}
	slices.SortStableFunc(order, func(a, b int) int { return sizes[a] - sizes[b] })
	left := max(total, 0)
	for n, i := range order {
		room := min(left/(len(order)-n), each)
		fitted[i] = texts[i]
		if sizes[i] > room {
			fitted[i], wasCut[i] = cutJSON(texts[i], room), true
		}
		left -= min(sizes[i], room)
	}
	return fitted, wasCut
}

// jsonSize is how many bytes s takes inside a JSON string.
func jsonSize(s string) int {
	b, _ := json.Marshal(s) // a string cannot fail to marshal
	return len(b) - len(`""`)
}

// cutJSON is the longest start of s that takes at most size bytes of JSON.
func cutJSON(s string, size int) string {
	n := sort.Search(len(s), func(n int) bool { return jsonSize(cut(s, n+1)) > size })
	return cut(s, n)
}

// cut is the first n bytes of s, less a character they would break.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
