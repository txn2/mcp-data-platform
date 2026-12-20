package scripttest

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// allPassed reports whether the source has tests and every one passed,
// whatever a save makes of what they reach and read.
func allPassed(r *Report) bool { return len(r.Tests) > 0 && r.Failed == 0 }

// #3194: what the tests refuse a save for is one function, which the test
// command answers and a save refuses with.
func TestSaveRefusal(t *testing.T) {
	passed := Result{Name: "test_main", Passed: true}
	full := Coverage{Statements: 4, Covered: 4, Percent: 100, MissedLines: []int{}}
	for name, tc := range map[string]struct {
		report Report
		want   []string
	}{
		"no tests": {report: Report{Coverage: full}, want: []string{"the source has no tests"}},
		"a failed test": {
			report: Report{Tests: []Result{passed, {Name: "test_total", Line: 7, Failure: "3 is not 4"}, {Name: "test_db", Failure: "no database"}}, Failed: 2, Coverage: full},
			want:   []string{"a test failed", "test_total (line 7): 3 is not 4 | test_db: no database"},
		},
		"half the statements": {
			report: Report{Tests: []Result{passed}, Passed: 1, Coverage: Coverage{Statements: 4, Covered: 2, Percent: 50, MissedLines: []int{3, 5}}, Unread: []string{"platform.result"}},
			want:   []string{"the tests reach 2 of 4 statements (50%), under the 80%", "add tests that reach lines 3, 5"},
		},
		"an output no test read": {
			report: Report{Tests: []Result{passed}, Passed: 1, Coverage: full, Unread: []string{"platform.result", "platform.notify"}},
			want:   []string{"the tests leave what the script produced unread", "platform.result is never asserted on; platform.notify is never asserted on"},
		},
		"exactly the minimum": {
			report: Report{Tests: []Result{passed}, Passed: 1, Coverage: Coverage{Statements: 5, Covered: 4, Percent: MinCoverage, MissedLines: []int{3}}, Unread: []string{}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := tc.report.SaveRefusal()
			if len(tc.want) == 0 {
				assert.Empty(t, got)
				return
			}
			for _, want := range tc.want {
				assert.Contains(t, got, want)
			}
		})
	}
}

// The ticket's source: its one test passes and reads nothing it produced.
func TestSaveRefusal_ATestThatReadsNothing(t *testing.T) {
	report := runTests(t, `def main():
    platform.result({"orders": 12})


def test_main():
    main()
    assert.eq(1, 1)
`, nil)
	require.True(t, allPassed(report))
	assert.Contains(t, report.SaveRefusal(), "platform.result is never asserted on")
}
