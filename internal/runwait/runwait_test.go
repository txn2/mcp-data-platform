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
		StatusExpired:   {true, "The run was not approved in time. Nothing it planned was sent."},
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
		StatusWaiting:   "The run is waiting for approval of version 7 of locations.csv. No changes were made.",
		StatusApproved:  "A new run was started after version 7 of locations.csv was approved.",
		StatusDeclined:  "The approval request for version 7 of locations.csv was declined. No changes were made.",
		StatusWithdrawn: "The approval request for version 7 of locations.csv was withdrawn. No changes were made.",
		StatusExpired:   "The approval request for version 7 of locations.csv expired. No changes were made.",
	} {
		assert.Equal(t, want, AnsweredText(status, files), status)
	}
	assert.Empty(t, AnsweredText("succeeded", files))
	files[1].Approved = true
	assert.Contains(t, AnsweredText(StatusWaiting, files), "waiting for approval", "a run whose versions are approved waits on its plan")
}
