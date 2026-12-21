package scriptsession

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/scriptcallsite"
)

// readServer serves one managed resource at mcp://user/jane/pay.bin by
// resources/read, and manage_resource get resolving its reference.
func readServer(t *testing.T, body []byte) *SessionCaller {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "v0"}, nil)
	server.AddResource(&mcp.Resource{URI: "mcp://user/jane/pay.bin", Name: "pay.bin", MIMEType: "application/octet-stream"},
		func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			if record, _ := req.Params.Meta[scriptcallsite.RecordKey].(bool); record {
				return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: req.Params.URI, Meta: mcp.Meta{scriptcallsite.RecordIDKey: "r1"}}}}, nil
			}
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: req.Params.URI, MIMEType: "application/octet-stream", Blob: body}}}, nil
		})
	server.AddResource(&mcp.Resource{URI: "mcp://user/jane/note.txt", Name: "note.txt", MIMEType: "text/plain"},
		func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			text := "hello"
			if v, asked := req.Params.Meta[scriptcallsite.VersionKey]; asked {
				text = fmt.Sprintf("version %v", v)
			}
			if text == "version 9" {
				return nil, errors.New("no version 9 of the resource is kept")
			}
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: req.Params.URI, MIMEType: "text/plain", Text: text}}}, nil
		})
	server.AddTool(&mcp.Tool{Name: "manage_resource", InputSchema: json.RawMessage(`{"type":"object"}`)},
		func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var in map[string]any
			_ = json.Unmarshal(req.Params.Arguments, &in)
			out := map[string]any{"found": false}
			if in["reference"] == "mcp:resource:r1" {
				out = map[string]any{"found": true, "uri": "mcp://user/jane/pay.bin"}
			}
			return &mcp.CallToolResult{StructuredContent: out, Content: []mcp.Content{&mcp.TextContent{Text: "{}"}}}, nil
		})
	caller, closeFn, err := Connect(context.Background(), server, "test")
	require.NoError(t, err)
	t.Cleanup(closeFn)
	return caller
}

// TestSessionCaller_ReadsAResource is #2616's script read: the bytes of a
// resource by its address or its reference, with their sha256.
func TestSessionCaller_ReadsAResource(t *testing.T) {
	body := []byte{0xff, 0x00, 0x10, 'p', 'a', 'y'}
	caller := readServer(t, body)
	sum := sha256.Sum256(body)
	for _, ref := range []string{"mcp://user/jane/pay.bin", " mcp:resource:r1 "} {
		out, err := caller.CallTool(context.Background(), ResourceRead, map[string]any{"resource": ref})
		require.NoError(t, err, ref)
		assert.Equal(t, base64.StdEncoding.EncodeToString(body), out["content"], ref)
		assert.Equal(t, hex.EncodeToString(sum[:]), out["sha256"])
		assert.Equal(t, "mcp://user/jane/pay.bin", out["uri"])
		assert.Equal(t, "application/octet-stream", out["content_type"])
		assert.EqualValues(t, len(body), out["size"])
	}
	out, err := caller.CallTool(context.Background(), ResourceRead, map[string]any{"resource": "mcp://user/jane/note.txt"})
	require.NoError(t, err)
	assert.Equal(t, base64.StdEncoding.EncodeToString([]byte("hello")), out["content"], "text arrives as its bytes")

	out, err = caller.CallTool(context.Background(), ResourceRead, map[string]any{"resource": "mcp://user/jane/note.txt", KeyVersion: 6})
	require.NoError(t, err)
	assert.Equal(t, base64.StdEncoding.EncodeToString([]byte("version 6")), out["content"], "the version asked for is asked of the read (#2439)")
	_, err = caller.CallTool(context.Background(), ResourceRead, map[string]any{"resource": "mcp://user/jane/note.txt", KeyVersion: 9})
	require.ErrorContains(t, err, "the run cannot read version 9 of mcp://user/jane/note.txt: ")
	require.ErrorContains(t, err, "no version 9 of the resource is kept")
}

// fileGate answers with the arguments it was given and the run it was asked in.
type fileGate struct{}

func (fileGate) Require(ctx context.Context, args map[string]any) (map[string]any, error) {
	if args[KeyFile] == "" {
		return nil, errors.New("names no file")
	}
	return map[string]any{KeyVersion: 7, "asked": args[KeyFile], "run": producedby.RunID(ctx)}, nil
}

// TestSessionCaller_RequiresAnApproval puts platform.require_approved to what
// the platform installed, in the context of the run that asks (#2439).
func TestSessionCaller_RequiresAnApproval(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "v0"}, nil)
	caller, closeFn, err := Connect(producedby.InRun(context.Background(), &producedby.Run{ID: "sr_1"}), server, "test")
	require.NoError(t, err)
	t.Cleanup(closeFn)
	ask := func(file string) (map[string]any, error) {
		return caller.CallTool(context.Background(), ApprovalRequire, map[string]any{KeyFile: file})
	}

	InstallFileGate(nil)
	_, err = ask("mcp:resource:r1")
	require.ErrorContains(t, err, "this deployment keeps no approvals")

	InstallFileGate(fileGate{})
	t.Cleanup(func() { InstallFileGate(nil) })
	out, err := ask("mcp:resource:r1")
	require.NoError(t, err)
	assert.Equal(t, map[string]any{KeyVersion: 7, "asked": "mcp:resource:r1", "run": "sr_1"}, out)
	_, err = ask("")
	require.ErrorContains(t, err, "names no file")
}

// TestSessionCaller_RefusesAReadItCannotMake: an address the run cannot
// read, a reference that names nothing, and a name that is neither.
func TestSessionCaller_RefusesAReadItCannotMake(t *testing.T) {
	caller := readServer(t, []byte("x"))
	tests := []struct{ ref, want string }{
		{"mcp://user/bob/secret.bin", "no resource the run can read is at mcp://user/bob/secret.bin"},
		{"mcp:resource:r9", "nothing the run can read is filed under mcp:resource:r9"},
		{"pay.bin", "neither a resource address nor a reference"},
		{"", "name the resource"},
	}
	for _, tt := range tests {
		for _, call := range []string{ResourceRead, ResourceRecord} {
			_, err := caller.CallTool(context.Background(), call, map[string]any{"resource": tt.ref})
			require.ErrorContains(t, err, tt.want, tt.ref)
		}
	}
}

// TestSessionCaller_RefusesAReadPastTheCap: a resource larger than one read
// hands a script is refused, naming its size.
func TestSessionCaller_RefusesAReadPastTheCap(t *testing.T) {
	caller := readServer(t, make([]byte, 11))
	assert.Equal(t, MaxResourceReadBytes, caller.readLimit())
	caller.maxRead = 10
	_, err := caller.CallTool(context.Background(), ResourceRead, map[string]any{"resource": "mcp://user/jane/pay.bin"})
	require.ErrorContains(t, err, "is 11 bytes, over the 10 bytes one read hands a script")

	far := readServer(t, make([]byte, 16<<20))
	_, err = far.CallTool(context.Background(), ResourceRead, map[string]any{"resource": "mcp://user/jane/pay.bin"})
	require.ErrorContains(t, err, "is larger than the 8388608 bytes one read hands a script", "past the transport's frame, it is told the cap")
}

// TestSessionCaller_FindsAResourcesRecord is how a scan finds the file it
// streams (#3197): by its address or its reference, with none of its content.
func TestSessionCaller_FindsAResourcesRecord(t *testing.T) {
	caller := readServer(t, []byte("pay"))
	for _, ref := range []string{"mcp://user/jane/pay.bin", "mcp:resource:r1"} {
		out, err := caller.CallTool(context.Background(), ResourceRecord, map[string]any{"resource": ref})
		require.NoError(t, err, ref)
		assert.Equal(t, map[string]any{"uri": "mcp://user/jane/pay.bin", "resource_id": "r1"}, out, ref)
	}
	_, err := caller.CallTool(context.Background(), ResourceRecord, map[string]any{"resource": "mcp://user/jane/note.txt"})
	require.ErrorContains(t, err, "no resource the run can read is at mcp://user/jane/note.txt", "an answer that names no file")
}
