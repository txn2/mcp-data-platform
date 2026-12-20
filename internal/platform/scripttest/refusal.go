package scripttest

import (
	"fmt"
	"strings"
)

// MinCoverage is the share of its statements a script's tests must reach.
const MinCoverage = 80.0

// SaveRefusal is why the tests refuse a save of the source they were run
// from, "" when they would let it through: no test, a test that failed,
// coverage under MinCoverage, or an output no test read. It is the one place
// that rule is written: a save refuses with it, and the test command answers
// it (#3194), so the two cannot differ.
func (r *Report) SaveRefusal() string {
	switch {
	case len(r.Tests) == 0:
		return "the source has no tests, so it was not saved: a script is saved with at least one " +
			"test_* function that replays a recorded run (testing.replay(\"<run id>\"), the id run_draft returns) " +
			"and asserts on what main() produced"
	case r.Failed > 0:
		return "a test failed, so the source was not saved: " + failures(r)
	case r.Coverage.Percent < MinCoverage:
		return fmt.Sprintf("the tests reach %d of %d statements (%.0f%%), under the %.0f%% a script is saved with, so it was not saved; "+
			"add tests that reach lines %s", r.Coverage.Covered, r.Coverage.Statements,
			r.Coverage.Percent, MinCoverage, lines(r.Coverage.MissedLines))
	// After coverage: an output behind a branch no test takes is the
	// coverage rule's to report (#1952).
	case len(r.Unread) > 0:
		return "the tests leave what the script produced unread, so it was not saved: " + unread(r.Unread) +
			". Assert on each: a row's column (out.exports[0].rows[0][\"region\"]) or the whole rows " +
			"(assert.eq(out.exports[0].rows, [...])), out.state, out.notifies[i], out.result"
	}
	return ""
}

// failures is every failed test, with its line.
func failures(report *Report) string {
	var parts []string
	for _, t := range report.Tests {
		if t.Passed {
			continue
		}
		where := ""
		if t.Line > 0 {
			where = fmt.Sprintf(" (line %d)", t.Line)
		}
		parts = append(parts, t.Name+where+": "+t.Failure)
	}
	return strings.Join(parts, " | ")
}

// unread is each output no test read, as a sentence.
func unread(outputs []string) string {
	parts := make([]string, 0, len(outputs))
	for _, o := range outputs {
		parts = append(parts, o+" is never asserted on")
	}
	return strings.Join(parts, "; ")
}

func lines(ls []int) string {
	parts := make([]string, 0, len(ls))
	for _, l := range ls {
		parts = append(parts, fmt.Sprint(l))
	}
	return strings.Join(parts, ", ")
}
