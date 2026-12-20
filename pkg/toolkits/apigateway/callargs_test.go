package apigateway

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/callargs"
)

const personal = "ZZ-personal-data-ZZ"

func TestCallTarget(t *testing.T) {
	tk := newResolverTestToolkit(t, "acme", "/v1")
	tk.connections["acme"].operations = []OperationSummary{{OperationID: "getUser", Method: "GET", Path: "/v1/users/{id}"}}
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		addr callargs.Address
		want callargs.Target
	}{
		{
			"an operation id",
			callargs.Address{OperationID: "getUser"},
			callargs.Target{Served: true, OperationID: "getUser", Method: "GET", Template: "/v1/users/{id}"},
		},
		{
			"an operation id in a spec",
			callargs.Address{OperationID: "getUser", Spec: "users"},
			callargs.Target{Served: true, OperationID: "getUser", Spec: "users", Method: "GET", Template: "/v1/users/{id}"},
		},
		{"an id nothing declares", callargs.Address{OperationID: personal, Spec: personal}, callargs.Target{Served: true}},
		{
			"a path an operation matches",
			callargs.Address{Method: "get", Path: "/v1/users/" + personal + "?q=" + personal},
			callargs.Target{Served: true, OperationID: "getUser", Method: "GET", Template: "/v1/users/{id}"},
		},
		{"a path nothing matches", callargs.Address{Method: "GET", Path: "/v1/" + personal}, callargs.Target{Served: true, Method: "GET"}},
		{"no method", callargs.Address{Method: personal, Path: "/v1/users"}, callargs.Target{Served: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.addr.Connection = "acme"
			assert.Equal(t, tc.want, tk.CallTarget(ctx, tc.addr))
		})
	}
	assert.Equal(t, callargs.Target{}, tk.CallTarget(ctx, callargs.Address{Connection: "gone"}))

	require.NoError(t, tk.AddConnection("crm", map[string]any{"base_url": "https://api.example.com"}))
	require.NoError(t, tk.AddConnection("translate", map[string]any{"base_url": "https://api.example.com", "keep_call_arguments": false}))
	assert.Equal(t, callargs.Target{Served: true, Keeps: true}, tk.CallTarget(ctx, callargs.Address{Connection: "crm", Method: "GET", Path: "/"}))
	assert.False(t, tk.CallTarget(ctx, callargs.Address{Connection: "translate", Method: "GET", Path: "/"}).Keeps)
}

// TestAnExportKeepsNoArguments holds #3183 for api_export: neither the asset,
// its provenance nor the answer's sentence repeats what was sent.
func TestAnExportKeepsNoArguments(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"ok":true}`)) }))
	t.Cleanup(upstream.Close)
	store, ver := &fakeExportAssetStore{}, &fakeExportVersionStore{}
	deps := defaultExportDeps(store, ver, &fakeExportS3Client{})
	tk := buildExportTestToolkit(t, upstream.URL, &deps)
	ctx := callargs.With(context.Background(), &callargs.Call{Connection: "crm", Args: map[string]any{
		"connection": "crm", "method": "POST", "path": callargs.Marker, "query_params": callargs.Marker, "body": callargs.Marker,
	}})
	res, payload, _ := tk.handleExport(ctx, &mcp.CallToolRequest{}, exportInput{
		Connection: "crm", Method: "POST", Path: "/people/" + personal, Query: map[string]any{"q": personal},
		Body: map[string]any{"text": personal}, Select: "ok", Name: "notice",
	})
	require.False(t, res.IsError, textContent(res))
	require.Len(t, store.inserted, 1)
	require.Len(t, ver.createdVersions, 1)
	for what, v := range map[string]any{"asset": store.inserted[0], "version": ver.createdVersions[0], "answer": payload} {
		raw, err := json.Marshal(v)
		require.NoError(t, err)
		assert.NotContains(t, string(raw), personal, what)
	}
	params := store.inserted[0].Provenance.ToolCalls[0].Parameters
	assert.Equal(t, callargs.Marker, params["body"])
	assert.Equal(t, http.StatusOK, params["upstream_status"])
}

// TestTheServerLogKeepsNoPath reads the log of a call the gateway answers with
// a warning naming its path.
func TestTheServerLogKeepsNoPath(t *testing.T) {
	var logged bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(bytes.Repeat([]byte{0, 255}, 64))
	}))
	t.Cleanup(upstream.Close)
	tk := buildExportTestToolkit(t, upstream.URL, nil)
	in := InvokeInput{Connection: "crm", Method: "GET", Path: "/people/" + personal}
	rest := WithBinaryRefused(context.Background())
	_, _, _ = tk.handleInvoke(rest, &mcp.CallToolRequest{}, in)
	require.Contains(t, logged.String(), personal, "a connection that keeps its arguments logs the path")
	logged.Reset()
	_, _, _ = tk.handleInvoke(callargs.With(rest, &callargs.Call{}), &mcp.CallToolRequest{}, in)
	assert.NotContains(t, logged.String(), personal)
	assert.True(t, strings.Contains(logged.String(), "[REDACTED]"), logged.String())
}
