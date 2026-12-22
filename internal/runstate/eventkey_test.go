package runstate

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// An event run in a named environment is kept under its own key, so one
// event starts one run per handler; the event's id is read back from it
// (#3255).
func TestEventKey(t *testing.T) {
	for _, tc := range []struct{ id, env, key string }{
		{"ev1", "", "ev1"},
		{"ev1", "dev", "ev1@dev"},
		{"a@b", "dev", "a@b@dev"},
		{"ev1@dev", "", "ev1@dev@"},
		{"a@", "", "a@@"},
		{"a@", "dev", "a@@dev"},
	} {
		key := EventKey(tc.id, tc.env)
		assert.Equal(t, tc.key, key)
		assert.Equal(t, tc.id, EventIDOf(key, tc.env))
	}
	assert.Equal(t, "ev1", EventIDOf("ev1", "dev"), "a key kept before #3255 reads as written")
	assert.Equal(t, "a@b", EventIDOf("a@b", ""), "so does one holding the separator")
	assert.Equal(t, "a@", EventIDOf("a@", ""))
	// A sender choosing an event id cannot make the last environment's key
	// the dev handler's key for another event, so cannot keep its run from
	// starting.
	assert.NotEqual(t, EventKey("x", "dev"), EventKey("x@dev", ""))
}
