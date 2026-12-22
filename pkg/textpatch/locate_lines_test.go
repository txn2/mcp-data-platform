package textpatch

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

const linesDoc = "one\ntwo old term here\nthree\nfour\nfive old term\nsix\n"

// context_lines=0 reports each match's whole line with its number, no byte
// window, and that line used as a patch anchor replaces only that
// occurrence (#3011).
func TestLocate_ContextLinesZero(t *testing.T) {
	t.Parallel()
	got, err := Locate(linesDoc, LocateQuery{Find: "old term", ContextLines: new(0)}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if got.Count != 2 {
		t.Fatalf("count = %d, want 2", got.Count)
	}
	m := got.Matches[0]
	if m.Context != "" || len(m.Lines) != 1 || m.Lines[0].Number != 2 || m.Lines[0].Text != "two old term here" {
		t.Fatalf("match = %+v; want line 2 whole and no window", m)
	}
	res, err := Apply(linesDoc, []Edit{{Find: m.Lines[0].Text, Replace: "two new term here"}}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Body, "two new term here") || !strings.Contains(res.Body, "five old term") {
		t.Errorf("patched body = %q; want only line 2 changed", res.Body)
	}
}

// blocksOf renders a locate's blocks as "first-last@line:offsets".
func blocksOf(t *testing.T, body string, q LocateQuery, opts Options) (res LocateResult, blocks []string) {
	t.Helper()
	got, err := Locate(body, q, opts)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, 0, len(got.Matches))
	for _, m := range got.Matches {
		var b strings.Builder
		fmt.Fprintf(&b, "%d-%d", m.Lines[0].Number, m.Lines[len(m.Lines)-1].Number)
		for i, l := range m.Lines {
			if l.Number != m.Lines[0].Number+i {
				t.Errorf("block %+v repeats or skips a line", m)
			}
			if len(l.Offsets) > 0 {
				fmt.Fprintf(&b, "@%d:%v", l.Number, l.Offsets)
			}
		}
		out = append(out, b.String())
	}
	return got, out
}

// Hits whose windows overlap or touch are one block, each line once and its
// hits' offsets on it; limit counts blocks and count occurrences (#3239).
func TestLocate_BlocksOfWholeLines(t *testing.T) {
	t.Parallel()
	const far = "x x\n2\n3\n4\nx\n6\n7\nx"
	for name, tc := range map[string]struct {
		body      string
		q         LocateQuery
		opts      Options
		want      []string
		count     int
		truncated bool
	}{
		"overlapping":            {linesDoc, LocateQuery{Find: "old term", ContextLines: new(2)}, Options{}, []string{"1-6@2:[8]@5:[38]"}, 2, false},
		"touching":               {far, LocateQuery{Find: "x", ContextLines: new(1)}, Options{}, []string{"1-2@1:[0 2]", "4-8@5:[10]@8:[16]"}, 4, false},
		"apart":                  {far, LocateQuery{Find: "x", ContextLines: new(0)}, Options{}, []string{"1-1@1:[0 2]", "5-5@5:[10]", "8-8@8:[16]"}, 4, false},
		"limit counts blocks":    {far, LocateQuery{Find: "x", ContextLines: new(0), Limit: 1}, Options{}, []string{"1-1@1:[0 2]"}, 4, true},
		"limit is every block":   {far, LocateQuery{Find: "x", ContextLines: new(0), Limit: 3}, Options{}, []string{"1-1@1:[0 2]", "5-5@5:[10]", "8-8@8:[16]"}, 4, false},
		"scan cap":               {far, LocateQuery{Find: "x", ContextLines: new(0)}, Options{MaxMatches: 2}, []string{"1-1@1:[0 2]"}, 2, true},
		"nothing found":          {far, LocateQuery{Find: "absent", ContextLines: new(3)}, Options{}, []string{}, 0, false},
		"a hit that spans lines": {far, LocateQuery{Pattern: "3\n4\nx\n", ContextLines: new(1)}, Options{}, []string{"2-6@3:[6]@4:[6]@5:[6]"}, 1, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, blocks := blocksOf(t, tc.body, tc.q, tc.opts)
			if !slices.Equal(blocks, tc.want) || got.Count != tc.count || got.Truncated != tc.truncated {
				t.Errorf("blocks %v count %d truncated %v; want %v, %d, %v", blocks, got.Count, got.Truncated, tc.want, tc.count, tc.truncated)
			}
		})
	}
}

// A block keeps the line, offset and section of its first hit.
func TestLocate_ABlockIsItsFirstHit(t *testing.T) {
	t.Parallel()
	got, _ := blocksOf(t, "# One\n\nx\n\n# Two\n\nx\n", LocateQuery{Find: "x", ContextLines: new(3)}, Options{Syntax: SyntaxMarkdown})
	if m := got.Matches[0]; len(got.Matches) != 1 || m.Line != 3 || m.Offset != 7 || m.Section != "# One" {
		t.Errorf("blocks = %+v; want one at line 3, offset 7, in # One", got.Matches)
	}
}

// A match spanning lines reports every line it covers.
func TestLocate_ContextLinesMultiLineMatch(t *testing.T) {
	t.Parallel()
	got, err := Locate(linesDoc, LocateQuery{Pattern: `three\nfour`, ContextLines: new(0)}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if ls := got.Matches[0].Lines; len(ls) != 2 || ls[0].Number != 3 || ls[1].Number != 4 {
		t.Errorf("lines = %+v; want 3 and 4", ls)
	}
}

// Without context_lines the byte window is reported as before.
func TestLocate_NoContextLinesKeepsWindow(t *testing.T) {
	t.Parallel()
	got, err := Locate(linesDoc, LocateQuery{Find: "old term"}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if got.Matches[0].Context == "" || got.Matches[0].Lines != nil {
		t.Errorf("match = %+v; want the byte window only", got.Matches[0])
	}
}

// A context_lines outside 0..10 is refused with what to pass.
func TestLocate_ContextLinesOutOfRange(t *testing.T) {
	t.Parallel()
	for _, n := range []int{-1, MaxContextLines + 1} {
		_, err := Locate(linesDoc, LocateQuery{Find: "old", ContextLines: new(n)}, Options{})
		var pe *Error
		if !errors.As(err, &pe) || pe.Code != CodeBadEdit || !strings.Contains(pe.Hint, "0 to 10") {
			t.Errorf("context_lines %d: err = %v; want a bad-edit refusal naming 0 to 10", n, err)
		}
	}
	if _, err := Locate(linesDoc, LocateQuery{Find: "old", ContextLines: new(MaxContextLines)}, Options{}); err != nil {
		t.Errorf("context_lines 10 refused: %v", err)
	}
}
