package middleware

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/producedby"
)

// inCall is the context the middleware gives a call that pc describes.
func inCall(ctx context.Context, pc *PlatformContext) context.Context {
	return producedby.InCallBy(ctx, pc.RequestID, producerOf(pc))
}

// TestProducerNamesTheSession is acceptance criterion 5 at the seam that
// decides it: an ordinary tool call files its writes under the session, which
// is the unit a reader can open.
func TestProducerNamesTheSession(t *testing.T) {
	pc := &PlatformContext{SessionID: "sess-1", UserID: "sub-1", UserEmail: "a@example.com"}
	got, ok := producedby.From(inCall(context.Background(), pc))
	require.True(t, ok)
	assert.Equal(t, producedby.KindSession, got.Kind)
	assert.Equal(t, "sess-1", got.ID)
}

// TestProducerFallsBackToTheCaller covers a call with no session at all.
func TestProducerFallsBackToTheCaller(t *testing.T) {
	pc := &PlatformContext{UserID: "sub-1", UserEmail: "a@example.com"}
	got, ok := producedby.From(inCall(context.Background(), pc))
	require.True(t, ok)
	assert.Equal(t, producedby.KindPerson, got.Kind)
	assert.Equal(t, "sub-1", got.ID)
	assert.Equal(t, "a@example.com", got.Label)
}

// TestProducerLeavesAScriptRunAlone is the rule that makes a script
// producer survive a rename: the run stamped its script id before this
// middleware ran, and this middleware knows only the script:<name> principal.
func TestProducerLeavesAScriptRunAlone(t *testing.T) {
	run := producedby.With(context.Background(), producedby.Producer{
		Kind: producedby.KindScript, ID: "script-1", Label: "daily-sales",
	})
	pc := &PlatformContext{
		SessionID: "run-abc", UserID: "script:daily-sales", AuthType: AuthTypeScript, RequestID: "call-7",
	}
	ctx := inCall(run, pc)
	got, ok := producedby.From(ctx)
	require.True(t, ok)
	assert.Equal(t, producedby.KindScript, got.Kind)
	assert.Equal(t, "script-1", got.ID)
	assert.Equal(t, "call-7", producedby.CallID(ctx), "a call made inside a run is a call of its own")
}

// TestProducerNamesNobody covers a caller the platform could not identify
// at all: nothing is stamped, so nothing is recorded under a blank producer.
func TestProducerNamesNobody(t *testing.T) {
	assert.False(t, producedby.Has(inCall(context.Background(), &PlatformContext{})))
}
