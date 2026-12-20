package scriptsession

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// rangeObjects serves stored objects by key, read by range.
type rangeObjects map[string][]byte

func (o rangeObjects) GetObjectRange(_ context.Context, _, key string, offset, length int64) (body []byte, size int64, err error) {
	stored, ok := o[key]
	if !ok {
		return nil, 0, errors.New("no such key")
	}
	end := min(offset+length, int64(len(stored)))
	return stored[offset:end], int64(len(stored)), nil
}

// lookup finds resources by address.
type lookup map[string]*resource.Resource

func (l lookup) GetByURI(_ context.Context, uri string) (*resource.Resource, error) {
	if r, ok := l[uri]; ok {
		return r, nil
	}
	return nil, errors.New("not found")
}

// copyServer answers manage_resource get for the references in records as
// the run would read them: each names the resource at its address.
func copyServer(t *testing.T, records map[string][2]string) *SessionCaller {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "v0"}, nil)
	server.AddTool(&mcp.Tool{Name: "manage_resource", InputSchema: json.RawMessage(`{"type":"object"}`)},
		func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var in map[string]any
			_ = json.Unmarshal(req.Params.Arguments, &in)
			ref, _ := in["reference"].(string)
			if ref == "mcp:resource:broken" {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "the store is down"}}}, nil
			}
			out := map[string]any{"found": false}
			if rec, ok := records[ref]; ok {
				out = map[string]any{"found": true, "uri": rec[1], "resource": map[string]any{"resource_id": rec[0], "uri": rec[1]}}
			}
			return &mcp.CallToolResult{StructuredContent: out, Content: []mcp.Content{&mcp.TextContent{Text: "{}"}}}, nil
		})
	caller, closeFn, err := Connect(context.Background(), server, "test")
	require.NoError(t, err)
	t.Cleanup(closeFn)
	return caller
}

func installStreams(t *testing.T, s ResourceStreams) {
	t.Helper()
	InstallResourceStreams(s)
	t.Cleanup(func() { installedStreams.Store(nil) })
}

func gzipped(t *testing.T, body string) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	_, err := zw.Write([]byte(body))
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	return b.Bytes()
}

// TestCopyInFromAResource: a copy_in naming a resource the run can read
// streams the stored file into COPY with its header and size; a gzipped file
// streams decompressed, with no size to refuse up front.
func TestCopyInFromAResource(t *testing.T) {
	db := &fakeAppDB{}
	install(t, db, nil)
	const body = "sku,qty\na,1\nb,2\n"
	installStreams(t, ResourceStreams{
		Store: lookup{
			"mcp://user/jane/items.csv":    {ID: "r1", URI: "mcp://user/jane/items.csv", S3Key: "k/items.csv"},
			"mcp://user/jane/items.csv.gz": {ID: "r2", URI: "mcp://user/jane/items.csv.gz", S3Key: "k/items.csv.gz"},
		},
		Ranges: rangeObjects{"k/items.csv": []byte(body), "k/items.csv.gz": gzipped(t, body)},
		Bucket: "resources",
	})
	caller := copyServer(t, map[string][2]string{
		"mcp:resource:r1": {"r1", "mcp://user/jane/items.csv"},
		"mcp:resource:r2": {"r2", "mcp://user/jane/items.csv.gz"},
	})
	ctx := context.Background()
	out, err := caller.CallTool(ctx, AppDBCopyIn, map[string]any{
		"connection": "shop", "table": "items", "columns": []any{"sku", "qty"},
		"resource": " mcp:resource:r1 ", "format": "csv", "header": true,
	})
	require.NoError(t, err)
	assert.Equal(t, "mcp:resource:r1", out["resource"])
	require.Len(t, db.copied, 1)
	got := db.copied[0]
	assert.True(t, got.Header)
	assert.Equal(t, int64(len(body)), got.SourceBytes)
	assert.Equal(t, []string{"sku", "qty"}, got.Columns)
	assert.Empty(t, got.Rows)
	assert.Equal(t, body, string(db.streamed))

	_, err = caller.CallTool(ctx, AppDBCopyIn, map[string]any{
		"connection": "shop", "table": "items", "columns": []any{"sku", "qty"}, "resource": "mcp:resource:r2", "gzip": true,
	})
	require.NoError(t, err)
	assert.Zero(t, db.copied[1].SourceBytes, "a gzipped file's size is not its rows' size")
	assert.Equal(t, body, string(db.streamed))
}

// TestCopyInFromAResourceRefusals: what the run cannot read is refused in the
// words of nothing filed there, whatever the store holds; rows beside a
// resource, a format other than csv, an address in place of a reference, a
// deployment with no streams and no application database are refused before
// anything is copied.
func TestCopyInFromAResourceRefusals(t *testing.T) {
	db := &fakeAppDB{}
	install(t, db, nil)
	caller := copyServer(t, map[string][2]string{
		"mcp:resource:r1":    {"r1", "mcp://user/jane/items.csv"},
		"mcp:resource:other": {"r9", "mcp://user/jane/items.csv"},
	})
	ctx := context.Background()
	call := func(extra map[string]any) error {
		args := map[string]any{"connection": "shop", "table": "items", "columns": []any{"sku"}}
		maps.Copy(args, extra)
		_, err := caller.CallTool(ctx, AppDBCopyIn, args)
		return err
	}
	require.ErrorContains(t, call(map[string]any{"resource": "mcp:resource:r1"}), errNoStreams)
	assert.Nil(t, InstalledStreams())

	installStreams(t, ResourceStreams{
		Store:  lookup{"mcp://user/jane/items.csv": {ID: "r1", URI: "mcp://user/jane/items.csv", S3Key: "gone"}},
		Ranges: rangeObjects{},
	})
	for want, extra := range map[string]map[string]any{
		"nothing the run can read is filed under mcp:resource:bob":   {"resource": "mcp:resource:bob"},
		"nothing the run can read is filed under mcp:resource:other": {"resource": "mcp:resource:other"},
		"the store is down":            {"resource": "mcp:resource:broken"},
		"rows or a resource, not both": {"resource": "mcp:resource:r1", "rows": []any{[]any{"a"}}},
		`format "json" is not csv`:     {"resource": "mcp:resource:r1", "format": "json"},
		"not \"mcp://user/bob/x.csv\"": {"resource": "mcp://user/bob/x.csv"},
		"reading mcp:resource:r1":      {"resource": "mcp:resource:r1"},
	} {
		require.ErrorContains(t, call(extra), want)
	}
	assert.Empty(t, db.copied, "nothing was copied")
	assert.NotNil(t, InstalledStreams().Store, "what a scan streams with too")

	install(t, nil, nil)
	installStreams(t, ResourceStreams{
		Store:  lookup{"mcp://user/jane/items.csv": {ID: "r1", URI: "mcp://user/jane/items.csv", S3Key: "k"}},
		Ranges: rangeObjects{"k": []byte("a\n")},
	})
	caller = copyServer(t, map[string][2]string{"mcp:resource:r1": {"r1", "mcp://user/jane/items.csv"}})
	require.ErrorContains(t, call(map[string]any{"resource": "mcp:resource:r1"}), errNoAppDB)
}

// TestCopyInFromAResourceOnATestDatabase: a script test's database copies
// rows only, and InstallResourceStreams with nothing to read installs
// nothing.
func TestCopyInFromAResourceOnATestDatabase(t *testing.T) {
	install(t, &fakeAppDB{}, nil)
	_, err := newAppDBCaller(context.Background()).call(context.Background(), AppDBCopyIn,
		map[string]any{"connection": "shop", "table": "t", "resource": "mcp:resource:r1"})
	require.ErrorContains(t, err, "a script test's database copies rows, not a resource")

	InstallResourceStreams(ResourceStreams{Ranges: rangeObjects{}})
	assert.Nil(t, installedStreams.Load())
	assert.False(t, fromResource(AppDBQuery, map[string]any{"resource": "mcp:resource:r1"}))
	assert.False(t, fromResource(AppDBCopyIn, map[string]any{"resource": "  "}))
}
