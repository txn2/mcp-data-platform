package platform

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestLifecycleMarkWired holds #2982: the channel the run worker and scheduler
// wait on closes once wiring finishes, and marking it again is harmless.
func TestLifecycleMarkWired(t *testing.T) {
	l := NewLifecycle()
	select {
	case <-l.Wired():
		t.Fatal("ready before wiring finished")
	default:
	}
	l.MarkWired()
	l.MarkWired()
	_, open := <-l.Wired()
	assert.False(t, open, "closed once wiring finished")

	bare := &Lifecycle{}
	assert.Nil(t, bare.Wired(), "a bare lifecycle reads as ready at once")
	bare.MarkWired() // no channel: nothing to close
}
