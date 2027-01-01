package feedbackapi

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

// validAppendEventType is a portal handler helper (it gates which event types a
// reply may carry), so its test stays in the portal package.
func TestValidAppendEventType(t *testing.T) {
	assert.True(t, validAppendEventType(threads.EventTypeComment))
	assert.True(t, validAppendEventType(threads.EventTypeRating))
	assert.False(t, validAppendEventType(threads.EventTypeResolution))
}
