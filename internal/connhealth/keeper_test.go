package connhealth

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/connstate"
)

// A call that fails while a write fails does not lose when the connection
// answered last, and what it found stays the newest.
func TestACallDuringAWriteThatFails(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	billing, crm := ID{"api", "billing"}, ID{"api", "crm"}
	k := NewKeeper(Store{})
	k.Note("api", "billing", connstate.Observation{State: connstate.AuthFailed, At: at.Add(time.Minute)})
	k.again(map[ID]seen{
		billing: {last: connstate.Observation{State: connstate.Healthy, At: at}, answered: at},
		crm:     {last: connstate.Observation{State: connstate.Healthy, At: at}, answered: at},
	})
	assert.Len(t, k.found, 2)
	assert.Equal(t, connstate.AuthFailed, k.found[billing].last.State)
	assert.Equal(t, at, k.found[billing].answered)
	assert.Equal(t, connstate.Healthy, k.found[crm].last.State)
}
