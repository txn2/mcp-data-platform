// Package textpassages finds the passages in which two versions of a text
// differ, so that a page shows those and not a text of a million letters twice
// (#3340).
package textpassages

import (
	"slices"
	"strings"
)

// Passage is one place where the texts differ. Before or After is empty where
// something was only added or only taken away.
type Passage struct {
	// Heading is the last heading above the passage.
	Heading string `json:"heading,omitempty" example:"What counts"`
	Before  string `json:"before"`
	After   string `json:"after"`
}

// mostEdits is how many paragraphs may differ before the rest of the text is
// answered as one passage: finding them takes the square of it.
const mostEdits = 1000

// Compare is the passages that differ, in the order of the text.
func Compare(before, after string) []Passage {
	a, b := paragraphs(before), paragraphs(after)
	start := 0
	for start < len(a) && start < len(b) && a[start] == b[start] {
		start++
	}
	end := 0
	for end < len(a)-start && end < len(b)-start && a[len(a)-1-end] == b[len(b)-1-end] {
		end++
	}
	heading := ""
	for _, p := range a[:start] {
		heading = under(heading, p)
	}
	return group(heading, edits(a[start:len(a)-end], b[start:len(b)-end]))
}

func paragraphs(text string) []string {
	out := []string{}
	for p := range strings.SplitSeq(strings.ReplaceAll(text, "\r\n", "\n"), "\n\n") {
		if p = strings.Trim(p, "\n"); strings.TrimSpace(p) != "" {
			out = append(out, p)
		}
	}
	return out
}

func under(heading, paragraph string) string {
	line, _, _ := strings.Cut(paragraph, "\n")
	if rest := strings.TrimLeft(line, "#"); rest != line && strings.HasPrefix(rest, " ") {
		return strings.TrimSpace(rest)
	}
	return heading
}

// step is one paragraph: kept, taken away or added.
type step struct {
	kind byte
	text string
}

const (
	kept    = '='
	removed = '-'
	added   = '+'
)

func group(heading string, steps []step) []Passage {
	out := []Passage{}
	var was, is []string
	flush := func() {
		if len(was)+len(is) > 0 {
			out = append(out, Passage{Heading: heading, Before: strings.Join(was, "\n\n"), After: strings.Join(is, "\n\n")})
		}
		was, is = nil, nil
	}
	for _, s := range steps {
		switch s.kind {
		case kept:
			flush()
			heading = under(heading, s.text)
		case removed:
			was = append(was, s.text)
		default:
			is = append(is, s.text)
		}
	}
	flush()
	return out
}

// edits is the shortest way from a to b, by Myers' algorithm.
func edits(a, b []string) []step {
	n, m := len(a), len(b)
	most := min(n+m, mostEdits)
	far := make([]int, 2*most+2)
	var trace [][]int
	for d := 0; d <= most; d++ {
		trace = append(trace, append([]int{}, far[most-d:most+d+1]...))
		for k := -d; k <= d; k += 2 {
			x := next(far, most, d, k)
			for x < n && x-k < m && a[x] == b[x-k] {
				x++
			}
			far[most+k] = x
			if x >= n && x-k >= m {
				return walkBack(a, b, trace)
			}
		}
	}
	out := make([]step, 0, n+m)
	for _, p := range a {
		out = append(out, step{removed, p})
	}
	for _, p := range b {
		out = append(out, step{added, p})
	}
	return out
}

// next is where the path on diagonal k starts after d edits.
func next(far []int, mid, d, k int) int {
	switch {
	case d == 0:
		return 0
	case k == -d, k != d && far[mid+k-1] < far[mid+k+1]:
		return far[mid+k+1]
	default:
		return far[mid+k-1] + 1
	}
}

func walkBack(a, b []string, trace [][]int) []step {
	out := []step{}
	x, y := len(a), len(b)
	for d, far := range slices.Backward(trace) {
		k := x - y
		from := cameFrom(far, d, k)
		px, py := 0, 0
		if d > 0 {
			px = far[from+d]
			py = px - from
		}
		for x > px && y > py {
			x, y = x-1, y-1
			out = append(out, step{kept, a[x]})
		}
		switch {
		case d == 0:
		case from == k+1:
			y--
			out = append(out, step{added, b[y]})
		default:
			x--
			out = append(out, step{removed, a[x]})
		}
	}
	slices.Reverse(out)
	return out
}

// cameFrom is the diagonal from which edit d led to diagonal k. far holds the
// diagonals -d to d as they were before that edit.
func cameFrom(far []int, d, k int) int {
	if d > 0 && (k == -d || k != d && far[k-1+d] < far[k+1+d]) {
		return k + 1
	}
	return k - 1
}
