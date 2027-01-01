package persondecide

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/waitson"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// move is a change named by its key.
type move struct{ key string }

func (m move) Key() string      { return "test_move:" + m.key }
func (m move) Question() string { return "May I do " + m.key + "?" }

// waiting is a change that waits on the person.
type waiting struct{ m move }

func (w *waiting) Error() string { return "APPROVAL_REQUIRED: " + w.m.Question() }
func (w *waiting) Waiting() Move { return w.m }

// flow is a Flow whose File records what it filed.
func flow(filed *[]string) Flow {
	return Flow{
		Prefix: "test_move:",
		File: func(_ context.Context, m Move) (*approval.Request, error) {
			*filed = append(*filed, m.Key())
			return &approval.Request{ID: "apr_1"}, nil
		},
		Message: func(err error) string { return "said: " + err.Error() },
		Result: func(v any) *mcp.CallToolResult {
			s, _ := v.(string)
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
		},
	}
}

func text(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	require.NotEmpty(t, res.Content)
	tc, ok := res.Content[0].(*mcp.TextContent)
	require.True(t, ok)
	return tc.Text
}

// gated is a change that waits unless the person accepted it.
func gated(m move, did *int) func(string) (any, error) {
	return func(decided string) (any, error) {
		if decided != m.Key() {
			return nil, &waiting{m: m}
		}
		*did++
		return "done", nil
	}
}

func TestRun_AChangeThatDoesNotWaitIsCarriedOut(t *testing.T) {
	var filed []string
	res := flow(&filed).Run(context.Background(), nil, func(decided string) (any, error) {
		assert.Empty(t, decided)
		return "done", nil
	})
	assert.False(t, res.IsError)
	assert.Equal(t, "done", text(t, res))
	assert.Empty(t, filed)
}

func TestRun_AnErrorIsSaidByMessage(t *testing.T) {
	var filed []string
	res := flow(&filed).Run(context.Background(), nil, func(string) (any, error) { return nil, errors.New("no") })
	assert.True(t, res.IsError)
	assert.Equal(t, "said: no", text(t, res))
}

func TestRun_WithNoWayToAskTheRequestIsFiled(t *testing.T) {
	var filed []string
	did := 0
	m := move{key: "rename"}
	f := flow(&filed)
	f.Give = "the request and the address to look at"
	res := f.Run(context.Background(), nil, gated(m, &did))
	assert.True(t, res.IsError)
	assert.Equal(t, []string{m.Key()}, filed)
	assert.Zero(t, did)
	got := text(t, res)
	assert.Contains(t, got, "APPROVAL_REQUIRED: not done. May I do rename?")
	assert.Contains(t, got, "Approval request apr_1 is filed, because this client does not support questions.")
	assert.NotContains(t, got, "Accept to", "a filed request is not accepted in the client")
	assert.NotContains(t, got, "opens at", "no address without a public one")
	assert.Contains(t, got, "Give the person the request and the address to look at, and call again once it is approved.")
}

func TestRun_AFilingThatFailsIsSaid(t *testing.T) {
	did := 0
	f := flow(new([]string))
	f.File = func(context.Context, Move) (*approval.Request, error) { return nil, errors.New("queue down") }
	res := f.Run(context.Background(), nil, gated(move{key: "x"}, &did))
	assert.True(t, res.IsError)
	assert.Equal(t, "said: queue down", text(t, res))
}

// TestRun_ThePersonIsAskedThroughTheirClient runs the flow inside a real
// server's tool, called by a client whose person answers: the question is the
// move's, an accepted answer carries it out, a declined one changes nothing,
// and nothing is filed for a client that can be asked.
func TestRun_ThePersonIsAskedThroughTheirClient(t *testing.T) {
	for _, tc := range []struct {
		action string
		done   bool
	}{{"accept", true}, {"decline", false}} {
		t.Run(tc.action, func(t *testing.T) {
			var filed []string
			did := 0
			m := move{key: "rename"}
			server := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "1"}, nil)
			server.AddTool(&mcp.Tool{Name: "rename", InputSchema: map[string]any{"type": "object"}},
				func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
					return flow(&filed).Run(ctx, req, gated(m, &did)), nil
				})
			ctx := context.Background()
			st, ct := mcp.NewInMemoryTransports()
			ss, err := server.Connect(ctx, st, nil)
			require.NoError(t, err)
			t.Cleanup(func() { _ = ss.Close() })
			var asked []string
			client := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "1"}, &mcp.ClientOptions{
				ElicitationHandler: func(_ context.Context, req *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
					asked = append(asked, req.Params.Message)
					return &mcp.ElicitResult{Action: tc.action}, nil
				},
			})
			cs, err := client.Connect(ctx, ct, nil)
			require.NoError(t, err)
			t.Cleanup(func() { _ = cs.Close() })

			res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "rename", Arguments: map[string]any{}})
			require.NoError(t, err)
			require.Equal(t, []string{"May I do rename? Accept to do it now."}, asked)
			assert.Equal(t, !tc.done, res.IsError)
			assert.Equal(t, map[bool]int{true: 1, false: 0}[tc.done], did)
			assert.Empty(t, filed)
		})
	}
}

func TestRun_ThePersonsAnswerDecides(t *testing.T) {
	m := move{key: "rename"}
	answer := func(action string) *mcp.CallToolRequest {
		return &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{
			Name:           "t",
			InputResponses: mcp.InputResponseMap{m.Key(): &mcp.ElicitResult{Action: action}},
		}}
	}
	for _, action := range []string{"decline", "cancel"} {
		did := 0
		res := flow(new([]string)).Run(context.Background(), answer(action), gated(m, &did))
		assert.True(t, res.IsError, action)
		assert.Contains(t, text(t, res), "Nothing changed", action)
		assert.Zero(t, did, action)
	}
	did := 0
	res := flow(new([]string)).Run(context.Background(), answer("accept"), gated(m, &did))
	assert.False(t, res.IsError)
	assert.Equal(t, 1, did)
}

func TestRun_AnAnswerToAnotherToolsQuestionIsNotRead(t *testing.T) {
	var filed []string
	did := 0
	m := move{key: "rename"}
	req := &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{
		Name:           "t",
		InputResponses: mcp.InputResponseMap{"site_move:x": &mcp.ElicitResult{Action: "accept"}},
	}}
	res := flow(&filed).Run(context.Background(), req, gated(m, &did))
	assert.True(t, res.IsError)
	assert.Zero(t, did)
	assert.Equal(t, []string{m.Key()}, filed)
}

func TestRun_AnAcceptanceThatNoLongerFitsIsNotCarriedOut(t *testing.T) {
	m := move{key: "rename"}
	req := &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{
		Name:           "t",
		InputResponses: mcp.InputResponseMap{m.Key(): &mcp.ElicitResult{Action: "accept"}},
	}}
	moved := func(string) (any, error) { return nil, &waiting{m: move{key: "rename-changed"}} }
	res := flow(new([]string)).Run(context.Background(), req, moved)
	assert.True(t, res.IsError)
	assert.Contains(t, text(t, res), "it changed after the person was asked")

	f := flow(new([]string))
	f.Changed = "Not done: the site changed."
	res = f.Run(context.Background(), req, moved)
	assert.Equal(t, "Not done: the site changed.", text(t, res))
}

// TestRun_AFiledRequestNamesItsPage: the answer carries the address that opens
// the request, in its text and beside the error, and why it was not asked.
func TestRun_AFiledRequestNamesItsPage(t *testing.T) {
	did := 0
	f := flow(new([]string))
	f.PortalURL = "https://portal.example.com/"
	res := f.Run(context.Background(), nil, gated(move{key: "rename"}, &did))
	const page = "https://portal.example.com/portal/approvals/apr_1"
	assert.Contains(t, text(t, res), "The request opens at "+page)
	sc, ok := res.StructuredContent.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, Filed{RequestID: "apr_1", URL: page, NotAsked: "this client does not support questions"}, sc["approval"])
	assert.Contains(t, sc, "error")
}

// TestRun_AFiledRequestSaysWhoItWaitsOn is #3710: the person the agent works
// for is told it is theirs, and anybody else by name.
func TestRun_AFiledRequestSaysWhoItWaitsOn(t *testing.T) {
	ctx := middleware.WithPlatformContext(context.Background(), &middleware.PlatformContext{UserEmail: "Sam@example.com"})
	for who, says := range map[string]string{
		"sam@example.com":  "It waits on the person you work for: give them the link.",
		"dana@example.com": "It waits on dana@example.com.",
	} {
		did := 0
		on := waitson.ByName(waitson.Owner, "site", who)
		f := flow(new([]string))
		f.File = func(context.Context, Move) (*approval.Request, error) {
			return &approval.Request{ID: "apr_1", WaitsOn: &on}, nil
		}
		res := f.Run(ctx, nil, gated(move{key: "rename"}, &did))
		assert.Contains(t, text(t, res), "call again once it is approved. "+says)
		sc, ok := res.StructuredContent.(map[string]any)
		require.True(t, ok)
		assert.Equal(t, Filed{RequestID: "apr_1", NotAsked: "this client does not support questions", WaitsOn: &on}, sc["approval"])
		assert.Zero(t, did)
	}
}

// TestRun_AQuestionThatFailsIsFiledSayingWhy: a client that can be asked and
// answers with an error gets the request filed, with its error sanitized and
// bounded.
func TestRun_AQuestionThatFailsIsFiledSayingWhy(t *testing.T) {
	var filed []string
	did := 0
	server := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "1"}, nil)
	server.AddTool(&mcp.Tool{Name: "rename", InputSchema: map[string]any{"type": "object"}},
		func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return flow(&filed).Run(ctx, req, gated(move{key: "rename"}, &did)), nil
		})
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, st, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ss.Close() })
	client := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "1"}, &mcp.ClientOptions{
		ElicitationHandler: func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
			return nil, errors.New("window closed\n" + strings.Repeat("x", 4000))
		},
	})
	cs, err := client.Connect(ctx, ct, &mcp.ClientSessionOptions{ProtocolVersion: "2025-11-25"})
	require.NoError(t, err)
	t.Cleanup(func() { _ = cs.Close() })

	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "rename", Arguments: map[string]any{}})
	require.NoError(t, err)
	assert.True(t, res.IsError)
	assert.Zero(t, did)
	assert.Equal(t, []string{"test_move:rename"}, filed)
	got := text(t, res)
	assert.Contains(t, got, "because the question failed in this client: ")
	assert.Contains(t, got, "window closed")
	assert.Less(t, len(got), 1000)
}

func TestElicit_WithNoSessionToAskOn(t *testing.T) {
	r, why := elicit(context.Background(), &mcp.CallToolRequest{}, move{key: "x"})
	assert.Nil(t, r)
	assert.Equal(t, notAskedFailed, why)
}

// TestRun_AnOlderClientOnASessionlessServerIsNotCalledUnsupported: over a
// transport that keeps no connection an older client's capabilities never
// arrive, so the answer says why it cannot be asked and not that the client
// supports no questions, which this one does.
func TestRun_AnOlderClientOnASessionlessServerIsNotCalledUnsupported(t *testing.T) {
	var filed []string
	server := mcp.NewServer(&mcp.Implementation{Name: "s", Version: "1"}, nil)
	server.AddTool(&mcp.Tool{Name: "rename", InputSchema: map[string]any{"type": "object"}},
		func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var did int
			return flow(&filed).Run(ctx, req, gated(move{key: "rename"}, &did)), nil
		})
	web := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true}))
	t.Cleanup(web.Close)
	for version, want := range map[string]string{
		"2025-11-25": "because a client using MCP 2025-11-25 cannot be asked on this deployment; questions need MCP 2026-07-28 or later.",
		"2026-07-28": "because this client does not support questions.",
	} {
		opts := &mcp.ClientOptions{}
		if version == "2025-11-25" {
			opts.ElicitationHandler = func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
				return &mcp.ElicitResult{Action: "accept"}, nil
			}
		}
		client := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "1"}, opts)
		cs, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: web.URL}, &mcp.ClientSessionOptions{ProtocolVersion: version})
		require.NoError(t, err, version)
		res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "rename", Arguments: map[string]any{}})
		require.NoError(t, err, version)
		assert.Contains(t, text(t, res), want, version)
		require.NoError(t, cs.Close())
	}
	assert.Len(t, filed, 2)
}

// theirs is a move an administrator decides whoever asks (#3753).
type theirs struct{ move }

func (theirs) ForAdministrator() bool { return true }

type waitsOnTheirsError struct{ m theirs }

func (*waitsOnTheirsError) Error() string   { return "APPROVAL_REQUIRED" }
func (w *waitsOnTheirsError) Waiting() Move { return w.m }

// A move only an administrator decides is filed at once: the person whose
// client asks for it is not asked, since their yes would decide nothing.
func TestRun_AnAdministratorsDecisionIsNotAskedOfTheCaller(t *testing.T) {
	var filed []string
	server := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "1"}, nil)
	server.AddTool(&mcp.Tool{Name: "promote", InputSchema: map[string]any{"type": "object"}},
		func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return flow(&filed).Run(ctx, req, func(string) (any, error) {
				return nil, &waitsOnTheirsError{theirs{move{key: "promote"}}}
			}), nil
		})
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, st, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ss.Close() })
	client := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "1"}, &mcp.ClientOptions{
		ElicitationHandler: func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
			t.Error("the caller was asked")
			return &mcp.ElicitResult{Action: "accept"}, nil
		},
	})
	cs, err := client.Connect(ctx, ct, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = cs.Close() })
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "promote", Arguments: map[string]any{}})
	require.NoError(t, err)
	assert.True(t, res.IsError)
	assert.Equal(t, []string{"test_move:promote"}, filed)
	assert.Contains(t, text(t, res), "is filed, because an administrator decides it, whoever asks.")
}
