package runwait

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestWhatAWaitingRunCameTo says it for each way one ends, and nothing for a
// run that never waited.
func TestWhatAWaitingRunCameTo(t *testing.T) {
	for status, want := range map[string]struct {
		answered bool
		text     string
	}{
		StatusWaiting:   {false, "is waiting for approval"},
		StatusApproved:  {true, "was approved, and another run sent it"},
		StatusDeclined:  {true, "was declined. None of it was sent"},
		StatusWithdrawn: {true, "was withdrawn. None of it was sent"},
		StatusExpired:   {true, "Nobody decided"},
	} {
		assert.Equal(t, want.answered, AnsweredStatus(status), status)
		assert.Contains(t, AnsweredText(status, nil), want.text)
	}
	assert.False(t, AnsweredStatus("succeeded"))
	assert.Empty(t, AnsweredText("succeeded", nil))
}

// TestWhatARunWaitedForAVersionCameTo names the file and the version, and says
// that nothing was written, which is what a run that asks first may promise.
func TestWhatARunWaitedForAVersionCameTo(t *testing.T) {
	files := []File{{Name: "regions.csv", Version: 2, Approved: true}, {Name: "locations.csv", Version: 7}}
	for status, want := range map[string]string{
		StatusWaiting:   "The run needs version 7 of locations.csv approved, and is waiting for it. It wrote nothing.",
		StatusApproved:  "The run waited for version 7 of locations.csv, which was approved, and another run started in its place.",
		StatusDeclined:  "The run waited for version 7 of locations.csv, which was declined. It wrote nothing.",
		StatusWithdrawn: "The request the run waited on, for version 7 of locations.csv, was withdrawn. It wrote nothing.",
		StatusExpired:   "Nobody decided version 7 of locations.csv in time. The run wrote nothing.",
	} {
		assert.Equal(t, want, AnsweredText(status, files), status)
	}
	assert.Empty(t, AnsweredText("succeeded", files))
	files[1].Approved = true
	assert.Contains(t, AnsweredText(StatusWaiting, files), "waiting for approval", "a run whose versions are approved waits on its plan")
}
