package platform

import (
	"context"
	"log/slog"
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

// wiredAtLog is a slog handler that notes, as the "runtime wiring finished"
// line is written, whether the channel a run is claimed on was already closed.
type wiredAtLog struct {
	slog.Handler
	wired  <-chan struct{}
	lines  int
	closed bool
}

func (*wiredAtLog) Enabled(context.Context, slog.Level) bool { return true }

func (h *wiredAtLog) Handle(_ context.Context, r slog.Record) error {
	if r.Message != "platform: runtime wiring finished" {
		return nil
	}
	h.lines++
	select {
	case <-h.wired:
		h.closed = true
	default:
	}
	return nil
}

// TestLifecycleMarkWired_LogsBeforeItOpens: a run claimed as the channel
// closes writes its lines after the one that says wiring finished.
func TestLifecycleMarkWired_LogsBeforeItOpens(t *testing.T) {
	l := NewLifecycle()
	h := &wiredAtLog{Handler: slog.DiscardHandler, wired: l.Wired()}
	before := slog.Default()
	slog.SetDefault(slog.New(h))
	t.Cleanup(func() { slog.SetDefault(before) })

	l.MarkWired()
	assert.Equal(t, 1, h.lines)
	assert.False(t, h.closed, "the line is written before the channel closes")
	_, open := <-l.Wired()
	assert.False(t, open)
}
