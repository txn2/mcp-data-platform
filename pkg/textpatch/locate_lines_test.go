package textpatch

import (
	"errors"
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
	if m.Context != "" || len(m.Lines) != 1 || m.Lines[0] != (Line{Number: 2, Text: "two old term here"}) {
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

// context_lines=2 reports two whole lines on each side, cut at the
// document's ends.
func TestLocate_ContextLinesAround(t *testing.T) {
	t.Parallel()
	got, err := Locate(linesDoc, LocateQuery{Find: "old term", ContextLines: new(2)}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	numbers := func(ls []Line) []int {
		out := make([]int, 0, len(ls))
		for _, l := range ls {
			out = append(out, l.Number)
		}
		return out
	}
	if n := numbers(got.Matches[0].Lines); len(n) != 4 || n[0] != 1 || n[3] != 4 {
		t.Errorf("first match lines = %v; want 1..4 around line 2", n)
	}
	if n := numbers(got.Matches[1].Lines); len(n) != 4 || n[0] != 3 || n[3] != 6 {
		t.Errorf("second match lines = %v; want 3..6 around line 5, ending at the last line", n)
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
