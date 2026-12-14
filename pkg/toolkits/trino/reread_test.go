package trino

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	trinoclient "github.com/txn2/mcp-trino/pkg/client"
)

// losingStub is a coordinator whose first failures answers are the named Trino
// error, and one row after them. It counts the statements it was sent.
func losingStub(t *testing.T, failures int32, errorName string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	sent := &atomic.Int32{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost && sent.Add(1) <= failures {
			_, _ = w.Write([]byte(`{"id":"q1","infoUri":"http://localhost/q1","stats":{"state":"FAILED"},"error":{
				"message":"Partition no longer exists: dt=2026-12-10/hour=22/minute=00","errorCode":16777244,
				"errorName":"` + errorName + `","errorType":"EXTERNAL","failureInfo":{"type":"io.trino.spi.TrinoException"}}}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"q1","infoUri":"http://localhost/q1","stats":{"state":"FINISHED"},
			"columns":[{"name":"_col0","type":"integer"}],"data":[[1]]}`))
	}))
	t.Cleanup(srv.Close)
	return srv, sent
}

// rereadToolkit serves a stub as the connection "warehouse".
func rereadToolkit(t *testing.T, srv *httptest.Server) *Toolkit {
	t.Helper()
	host, port := hostPortOf(t, srv)
	off := false
	tk, err := NewMulti(MultiConfig{
		DefaultConnection: "warehouse",
		Instances:         map[string]Config{"warehouse": {Host: host, Port: port, User: "u", SSL: &off}},
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = tk.Close() })
	return tk
}

func TestRereadMiddleware(t *testing.T) {
	const read = "SELECT count(*) FROM scratch.uploads.webhook_orders"
	for name, tc := range map[string]struct {
		failures  int32
		errorName string
		tool, sql string
		sent      int32
		fails     bool
	}{
		"a partition lost twice":           {2, partitionDropped, "trino_query", read, 3, false},
		"a partition lost every time":      {99, partitionDropped, "trino_query", read, 1 + maxRereads, true},
		"another failure":                  {1, "HIVE_CANNOT_OPEN_SPLIT", "trino_query", read, 1, true},
		"nothing lost":                     {0, partitionDropped, "trino_query", read, 1, false},
		"a statement that may write":       {1, partitionDropped, "trino_execute", "DELETE FROM scratch.uploads.t", 1, true},
		"a write sent to the reading tool": {1, partitionDropped, "trino_query", "DELETE FROM scratch.uploads.t", 0, true},
	} {
		t.Run(name, func(t *testing.T) {
			srv, sent := losingStub(t, tc.failures, tc.errorName)
			s := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "0"}, nil)
			rereadToolkit(t, srv).RegisterTools(s)
			s.AddReceivingMiddleware(RereadMiddleware())
			session := connectTo(t, s)
			res, err := session.CallTool(context.Background(), &mcp.CallToolParams{
				Name: tc.tool, Arguments: map[string]any{"sql": tc.sql, "connection": "warehouse"},
			})
			require.NoError(t, err)
			assert.Equal(t, tc.fails, res.IsError)
			assert.Equal(t, tc.sent, sent.Load())
		})
	}
}

// connectTo is a client session of s.
func connectTo(t *testing.T, s *mcp.Server) *mcp.ClientSession {
	t.Helper()
	clientEnd, serverEnd := mcp.NewInMemoryTransports()
	ss, err := s.Connect(context.Background(), serverEnd, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "0"}, nil).Connect(context.Background(), clientEnd, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// TestExportReadsAgain: the platform's own reads, an export's among them, are
// run again as a tool's are, and its writes are not.
func TestExportReadsAgain(t *testing.T) {
	srv, sent := losingStub(t, 1, partitionDropped)
	_, err := rereadToolkit(t, srv).executeExportQuery(context.Background(), "SELECT 1", "warehouse", trinoclient.QueryOptions{Limit: 1})
	require.NoError(t, err)
	assert.Equal(t, int32(2), sent.Load())

	srv, sent = losingStub(t, 1, partitionDropped)
	require.Error(t, rereadToolkit(t, srv).Exec(context.Background(), "warehouse", "DELETE FROM scratch.uploads.t"))
	assert.Equal(t, int32(1), sent.Load())
}
