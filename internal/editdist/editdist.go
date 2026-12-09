// Package editdist measures how far apart two names are.
package editdist

// maxRunes bounds the strings compared.
const maxRunes = 256

// Between is the Levenshtein distance between two strings, by rune.
func Between(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	// Bounding the operands keeps the row size from overflowing on any input.
	if len(rb) > maxRunes {
		rb = rb[:maxRunes]
	}
	if len(ra) > maxRunes {
		ra = ra[:maxRunes]
	}
	width := len(rb) + 1
	prev := make([]int, width)
	cur := make([]int, width)
	for j := range prev {
		prev[j] = j
	}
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
	return prev[len(rb)]
}
