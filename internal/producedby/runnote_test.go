package producedby

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestRunNote: every line a run writes about itself is matched by the pattern a
// history leaves it out by, and what a person writes is not.
func TestRunNote(t *testing.T) {
	assert.Equal(t, "data refresh: hourly-report v3, run run_8f2a", RunNote("data refresh: ", "hourly-report", 3, "run_8f2a"))
	assert.Equal(t, "hourly-report draft, run run_8f2a", RunNote("", "hourly-report", 0, "run_8f2a"))
	written := regexp.MustCompile(RunNotePattern)
	for _, name := range []string{"hourly-report", "Report of the day, all stores"} {
		for _, version := range []int{0, 1, 120} {
			assert.Regexp(t, written, RunNote("", name, version, "5b0f7c1e-0000-4000-8000-000000000000"))
		}
	}
	for _, note := range []string{"", "Booking form on the home page", "Fixed the draft, run it again tomorrow", "v3, run by hand on Monday"} {
		assert.NotRegexp(t, written, note)
	}
}
