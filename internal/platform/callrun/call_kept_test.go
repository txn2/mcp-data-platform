package callrun

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/callargs"
	"github.com/txn2/mcp-data-platform/internal/platform/callhandler"
)

const personal = "ZZ-personal-data-ZZ"

// withheld is ctx for a call on a connection that does not keep what callers send.
func withheld() context.Context {
	args := map[string]any{
		"connection": "billing-api", "operation_id": "addSubscribers", "method": "POST",
		"path": "/lists/{list}", "path_params": callargs.Marker, "body": callargs.Marker,
	}
	return callargs.With(context.Background(), &callargs.Call{Connection: "billing-api", Operation: "addSubscribers", Args: args, Row: args})
}

func personalCall() *callhandler.Call {
	c := sample()
	c.Path = "/lists/" + personal
	c.Arguments = map[string]any{"connection": "billing-api", "path": c.Path, "body": personal}
	c.PathParams = map[string]string{"list": personal}
	c.Query = map[string]any{"q": personal}
	c.Body = map[string]any{"subscribers": []any{personal, personal}}
	return c
}

func assertWithheld(t *testing.T, v any) {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), personal)
}

// TestAPolicyReadsTheWholeCallAndItsFailureKeepsNone holds #3183 for the
// handlers: they decide on what was sent, and what is stored of it is not.
func TestAPolicyReadsTheWholeCallAndItsFailureKeepsNone(t *testing.T) {
	w := newWorld()
	w.add("p", callhandler.KindPolicy, "def decide(call):\n    if call[\"path\"].endswith(\""+personal+"\"):\n        fail(call[\"path\"])\n    return platform.allow()\n", nil)
	e := w.evaluator(t)
	v := e.Decide(withheld(), personalCall(), "c1", false)
	assert.Equal(t, VerdictHeld, v.Outcome)
	require.Len(t, w.failures, 1)
	assertWithheld(t, w.failures[0])
	assert.Equal(t, "The call failed. Its message is not kept, because it can repeat what was sent.", w.failures[0].Error)
	assert.Equal(t, "/lists/{list}", w.failures[0].Call["path"])
	assert.Equal(t, callargs.Marker, w.failures[0].Call["body"])

	// The call itself is as it was.
	c := personalCall()
	assert.Same(t, c, stored(context.Background(), c))
	assert.Equal(t, CallMap(c, &w.handlers[0]), storedMap(context.Background(), c, &w.handlers[0]))
}

func TestAWatchAndAHeldCallStoreNoArguments(t *testing.T) {
	ctx := withheld()
	c := personalCall()
	h := callhandler.Handler{ItemsPath: "subscribers"}
	m := storedMap(ctx, c, &h)
	assertWithheld(t, m)
	assert.EqualValues(t, 2, m["items"], "how many items it carried is no value of the caller's")
	assert.Equal(t, "addSubscribers", m["operation"])

	req := RequestFor(stored(ctx, c), Verdict{}, 1, "weekly import")
	assertWithheld(t, req)
	assert.Contains(t, req.Rendering, "/lists/{list}")
	assert.Equal(t, "weekly import", req.Reason)
	assert.Equal(t, personal, c.PathParams["list"], "the call that runs is not changed")
}

// TestStoredCallsThroughTheMiddleware files a held call and queues a watch
// through the real server and client of a call whose arguments are not kept.
func TestStoredCallsThroughTheMiddleware(t *testing.T) {
	args := map[string]any{"connection": "billing-api", "method": "POST", "path": "/lists/" + personal, "body": map[string]any{"email": personal}}
	w := newWorld()
	w.add("w", callhandler.KindWatch, "def main():\n    print(run.call)\n", nil)
	f := newFixture(t, w)
	f.kept = callargs.From(withheld())
	f.e.Watches = &WatchQueue{MaxQueued: DefaultMaxQueued, ch: make(chan watchRun, 1)}
	res, _ := call(t, f.connect(t, nil, ""), args)
	require.False(t, res.IsError)
	require.Len(t, f.e.Watches.ch, 1)
	assertWithheld(t, (<-f.e.Watches.ch).call)

	w = newWorld()
	w.add("h", callhandler.KindPolicy, holdSrc, nil)
	f = newFixture(t, w)
	f.kept = callargs.From(withheld())
	accept := &mcp.ClientOptions{ElicitationHandler: func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
		return &mcp.ElicitResult{Action: "accept", Content: map[string]any{"calls": 1.0, "reason": "weekly import"}}, nil
	}}
	call(t, f.connect(t, accept, multiRoundTripVersion), args)
	require.Len(t, w.filed, 1)
	assertWithheld(t, w.filed[0])
	assert.Equal(t, "weekly import", w.filed[0].Reason)
}
