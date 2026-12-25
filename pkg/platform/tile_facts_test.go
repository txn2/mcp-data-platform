package platform

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/tilefacts"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	trinokit "github.com/txn2/mcp-data-platform/pkg/toolkits/trino"
)

// tileFacts reads what a client hands the tile from a result it received.
func tileFacts(t *testing.T, res *mcp.CallToolResult, out any) {
	t.Helper()
	raw, err := json.Marshal(res.Meta[tilefacts.Key])
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, out))
}

// tileChain is a trino_query call through the platform's own registration, on
// a Trino that gives answer, with the tile set up for the named tools.
func tileChain(t *testing.T, answer string) func(t *testing.T, tools []string) *mcp.CallToolResult {
	t.Helper()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			_, _ = io.WriteString(w, `{"id":"q1","infoUri":"http://trino.internal/q1","nextUri":"http://`+r.Host+`/v1/statement/q1/1","stats":{"state":"QUEUED"}}`)
			return
		}
		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(upstream.Close)
	at, err := url.Parse(upstream.URL)
	require.NoError(t, err)
	port, err := strconv.Atoi(at.Port())
	require.NoError(t, err)

	return func(t *testing.T, tools []string) *mcp.CallToolResult {
		t.Helper()
		tk, err := trinokit.NewMulti(trinokit.MultiConfig{DefaultConnection: "warehouse", Instances: map[string]trinokit.Config{
			"warehouse": {Host: at.Hostname(), Port: port, User: "u"},
		}})
		require.NoError(t, err)
		t.Cleanup(func() { _ = tk.Close() })
		reg := registry.NewRegistry()
		require.NoError(t, reg.Register(tk))
		assets, err := filepath.Abs("../../apps/query-results")
		require.NoError(t, err)

		server := mcp.NewServer(&mcp.Implementation{Name: "p", Version: "v0"}, nil)
		tk.RegisterTools(server)
		p := &Platform{mcpServer: server, toolkitRegistry: reg, config: &Config{MCPApps: MCPAppsConfig{Apps: map[string]AppConfig{
			"rows": {Enabled: true, AssetsPath: assets, Tools: tools},
		}}}}
		p.config.Portal.Timezone = "America/Chicago"
		require.NoError(t, p.initMCPApps())
		for _, spec := range p.receivingMiddlewareChain() {
			if spec.Name == mwMCPApps {
				spec.Register()
			}
		}
		st, ct := mcp.NewInMemoryTransports()
		_, err = server.Connect(context.Background(), st, nil)
		require.NoError(t, err)
		sess, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "v0"}, nil).Connect(context.Background(), ct, nil)
		require.NoError(t, err)
		t.Cleanup(func() { _ = sess.Close() })
		res, err := sess.CallTool(context.Background(), &mcp.CallToolParams{Name: "trino_query", Arguments: map[string]any{"sql": "SELECT nosuch "}})
		require.NoError(t, err)
		return res
	}
}

// TestTiles_GetTheirFactsThroughTheChain is #3539 and #3540 through the
// platform's own registration: a failed trino_query reaches a client with its
// statement, connection and reason for the tile, and without a tile set up for
// it carries none of that.
func TestTiles_GetTheirFactsThroughTheChain(t *testing.T) {
	call := tileChain(t, `{"id":"q1","infoUri":"http://trino.internal/q1","stats":{"state":"FAILED"},"error":{"message":"line 1:8: Column 'nosuch' cannot be resolved","errorCode":47,"errorName":"COLUMN_NOT_FOUND","errorType":"USER_ERROR","failureInfo":{"type":"io.trino.spi.TrinoException"}}}`)
	res := call(t, []string{"trino_query"})
	require.True(t, res.IsError)
	var got tilefacts.Query
	tileFacts(t, res, &got)
	assert.Equal(t, "SELECT nosuch", got.SQL)
	assert.Equal(t, "warehouse", got.Connection)
	assert.Contains(t, got.Ran, "Chicago time")
	assert.Equal(t, "The column nosuch does not exist.", got.Reason)
	assert.False(t, got.Retry)

	assert.NotContains(t, call(t, []string{"trino_execute"}).Meta, tilefacts.Key)
}

// TestHandleInfo_HandsItsTileTheCallersFacts: platform_info's result carries
// the tile's facts beside what the assistant reads, and none without a tile.
func TestHandleInfo_HandsItsTileTheCallersFacts(t *testing.T) {
	p := newTestPlatform(t)
	p.config.Portal.SupportContact = "help@example.com"
	res, _, err := p.handleInfo(context.Background(), &mcp.CallToolRequest{})
	require.NoError(t, err)
	var got tilefacts.Platform
	tileFacts(t, res, &got)
	assert.Equal(t, "help@example.com", got.Help)
	assert.Empty(t, got.Connections, "somebody without a persona reaches none")

	p.mcpAppsRegistry = nil
	res, _, err = p.handleInfo(context.Background(), &mcp.CallToolRequest{})
	require.NoError(t, err)
	assert.Nil(t, res.Meta)
}

// TestTiles_GetEveryDigitThroughTheChain: a bigint past 2^53 leaves Trino,
// passes the platform and reaches the tile with every digit, in the rows a
// program reads and as text for the tile (#3540).
func TestTiles_GetEveryDigitThroughTheChain(t *testing.T) {
	const bigint = `"type":"bigint","typeSignature":{"rawType":"bigint","arguments":[]}`
	call := tileChain(t, `{"id":"q1","infoUri":"http://trino.internal/q1","stats":{"state":"FINISHED"},"columns":[{"name":"id",`+bigint+`},{"name":"ids","type":"array(bigint)","typeSignature":{"rawType":"array","arguments":[{"kind":"TYPE","value":{"rawType":"bigint","arguments":[]}}]}}],
		"data":[[9007199254740993,[9007199254740993]],[-9007199254740993,[1]],[7,null]]}`)
	res := call(t, []string{"trino_query"})
	require.False(t, res.IsError)
	raw, err := json.Marshal(res.StructuredContent)
	require.NoError(t, err)
	assert.Contains(t, string(raw), `9007199254740993`)
	assert.Contains(t, string(raw), `-9007199254740993`)
	var got tilefacts.Query
	tileFacts(t, res, &got)
	assert.Equal(t, map[string][]string{
		"id":  {"9007199254740993", "-9007199254740993", ""},
		"ids": {"[9007199254740993]", "", ""},
	}, got.Exact)
}
