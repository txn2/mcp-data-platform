package middleware

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/scriptcallsite"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// keptVersions is a resource store that keeps version 6 of every file, and
// whose version 9 cannot be read.
type keptVersions struct {
	*mockResourceStore
	resource.VersionStore
}

func (keptVersions) GetVersion(_ context.Context, id string, n int) (*resource.Version, error) {
	switch n {
	case 6:
		return &resource.Version{ResourceID: id, Version: 6, MIMEType: "text/plain", SizeBytes: 3, S3Key: "v6"}, nil
	case 9:
		return nil, errors.New("connection refused by 10.0.0.4")
	}
	return nil, sql.ErrNoRows
}

// TestMCPManagedResourceMiddleware_ReadsAVersion reads one version of a file
// under the check its newest is read under (#2439).
func TestMCPManagedResourceMiddleware_ReadsAVersion(t *testing.T) {
	files, blob := newMockResourceStore(), newMockBlobReader()
	const uri = "mcp://global/samples/locations.csv"
	files.resources["r1"] = &resource.Resource{ID: "r1", Scope: resource.ScopeGlobal, URI: uri, MIMEType: "text/csv", S3Key: "v7"}
	files.resources["r2"] = &resource.Resource{ID: "r2", Scope: resource.ScopeUser, ScopeID: "bob", URI: "mcp://user/bob/x.csv", S3Key: "x"}
	blob.objects["v7"], blob.objects["v6"], blob.objects["x"] = []byte("new"), []byte("old"), []byte("bob")

	read := func(store ResourceListProvider, uri string, version any) (*mcp.ReadResourceResult, error) {
		mw := MCPManagedResourceMiddleware(ManagedResourceConfig{Store: store, S3Client: blob, S3Bucket: "b", URIScheme: "mcp"})
		req := makeReadRequest(t, uri)
		req.Params.Meta = mcp.Meta{scriptcallsite.VersionKey: version}
		ctx := WithPlatformContext(context.Background(), &PlatformContext{UserID: "user-1"})
		res, err := mw(func(context.Context, string, mcp.Request) (mcp.Result, error) {
			return nil, errors.New("not a managed resource")
		})(ctx, methodReadResource, req)
		out, _ := res.(*mcp.ReadResourceResult)
		return out, err
	}

	kept := keptVersions{mockResourceStore: files}
	got, err := read(kept, uri, 6.0)
	require.NoError(t, err)
	require.Len(t, got.Contents, 1)
	assert.Equal(t, "old", got.Contents[0].Text)
	assert.Equal(t, "text/plain", got.Contents[0].MIMEType, "as the version was saved")

	_, err = read(kept, uri, 5.0)
	require.ErrorContains(t, err, "no version 5 of the resource is kept")
	_, err = read(kept, uri, "six")
	require.ErrorContains(t, err, "no version six of the resource is kept")
	_, err = read(kept, uri, 9.0)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "10.0.0.4", "a store's failure is the log's alone")
	_, err = read(files, uri, 6.0)
	require.ErrorContains(t, err, "keeps no versions")
	got, err = read(kept, "mcp://user/bob/x.csv", 6.0)
	require.Error(t, err, "a version opens nothing its file would not: %v", got)
}

// TestMCPManagedResourceMiddleware_AHeldVersionPrunesNothing keeps the file
// when the version a run is held to has lost its bytes: that says nothing of
// the newest.
func TestMCPManagedResourceMiddleware_AHeldVersionPrunesNothing(t *testing.T) {
	files := newMockResourceStore()
	const uri = "mcp://global/samples/locations.csv"
	files.resources["r1"] = &resource.Resource{ID: "r1", Scope: resource.ScopeGlobal, URI: uri, S3Key: "gone"}
	handler := MCPManagedResourceMiddleware(ManagedResourceConfig{Store: files, S3Client: newMockBlobReader(), S3Bucket: "b", URIScheme: "mcp"})(
		func(context.Context, string, mcp.Request) (mcp.Result, error) {
			return nil, errors.New("not a managed resource")
		})

	run := &producedby.Run{ID: "sr_1"}
	run.Hold(producedby.TargetResource, "r1", producedby.HeldVersion{Version: 6, Key: "gone"})
	ctx := producedby.InRun(WithPlatformContext(context.Background(), &PlatformContext{UserID: "user-1"}), run)
	_, err := handler(ctx, methodReadResource, makeReadRequest(t, uri))
	require.Error(t, err)
	assert.Empty(t, files.deleted)
}
