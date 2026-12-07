package textpatch

import "slices"

// maxDiffEdits bounds the lines diffByEdits reads as removed or added. What it
// keeps grows with the square of that count and not with the document, so two
// edits at either end of a long one cost two edits.
const maxDiffEdits = 1000

// diffByEdits is the edit script between a and b by Myers' greedy algorithm,
// false when they differ by more than maxDiffEdits lines. Unlike the LCS table,
// its cost follows how much changed rather than how far apart the changes are.
func diffByEdits(a, b []string) ([]diffLine, bool) {
	limit := min(len(a)+len(b), maxDiffEdits)
	// reach[k+limit+1] is how far down a the furthest path on diagonal k got.
	reach := make([]int, 2*limit+3)
	var trace [][]int
	for d := 0; d <= limit; d++ {
		// Only diagonals -d..d hold a path, so only they are kept.
		trace = append(trace, slices.Clone(reach[limit+1-d-1:limit+1+d+2]))
		for k := -d; k <= d; k += 2 {
			x, _ := pathStart(reach[limit+k:limit+k+3], k, d)
			for x < len(a) && x-k < len(b) && a[x] == b[x-k] {
				x++
			}
			reach[limit+1+k] = x
			if x >= len(a) && x-k >= len(b) {
				return editScript(trace, a, b), true
			}
		}
	}
	return nil, false
}

// pathStart is where diagonal k's path starts after its d-th edit: down from the
// diagonal above (a line added) or right from the one below (a line removed).
// around holds the reaches of diagonals k-1, k and k+1.
func pathStart(around []int, k, d int) (x int, added bool) {
	if k == -d || (k != d && around[0] < around[2]) {
		return around[2], true
	}
	return around[0] + 1, false
}

// editScript walks the traced paths back from the end of both texts.
func editScript(trace [][]int, a, b []string) []diffLine {
	var out []diffLine
	x, y := len(a), len(b)
	for d, at := range slices.Backward(trace) {
		// at covers diagonals -d-1..d+1.
		k := x - y
		start, added := 0, false
		if d > 0 {
			start, added = pathStart(at[k+d:k+d+3], k, d)
		}
		for x > start && y > start-k {
			x, y = x-1, y-1
			out = append(out, diffLine{tagEqual, a[x]})
		}
		switch {
		case d == 0:
		case added:
			y--
			out = append(out, diffLine{tagInsert, b[y]})
		default:
			x--
			out = append(out, diffLine{tagDelete, a[x]})
		}
	}
	slices.Reverse(out)
	return out
}
