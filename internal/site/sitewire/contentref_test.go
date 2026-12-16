package sitewire

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptsrc"
	"github.com/txn2/mcp-data-platform/internal/site/siteconfig"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// refLibrary is a resource store holding one file of ana's.
type refLibrary struct {
	resource.Store
	file resource.Resource
}

func (l refLibrary) Get(_ context.Context, id string) (*resource.Resource, error) {
	if id == l.file.ID {
		f := l.file
		return &f, nil
	}
	return nil, fmt.Errorf("scanning resource: %w", sql.ErrNoRows)
}

// wholeBlobs answers every key with body.
type wholeBlobs struct {
	resource.S3Client
	body []byte
}

func (b wholeBlobs) GetObject(context.Context, string, string) (body []byte, contentType string, err error) {
	return b.body, "application/octet-stream", nil
}

func refSources(size, limit int64) sources {
	png := []byte{0x89, 'P', 'N', 'G', 0, 1, 2, 0xff}
	lib := refLibrary{file: resource.Resource{
		ID: "res_app", Scope: resource.ScopeUser, ScopeID: "ana-sub", Path: "build", Filename: "app.js",
		URI: "mcp://user/build/app.js", S3Key: "resources/user/res_app/app.js", SizeBytes: size,
	}}
	return sources{
		reader: scriptsrc.New(lib, wholeBlobs{body: png}, "resources", ""),
		live:   siteconfig.NewLive(siteconfig.Config{MaxFileBytes: limit}),
	}
}

func as(sub string) context.Context {
	pc := middleware.NewPlatformContext("")
	pc.UserID, pc.UserEmail = sub, sub+"@example.com"
	return middleware.WithPlatformContext(context.Background(), pc)
}

// A file a publish names by content_ref is the resource's bytes, byte for
// byte; one the caller cannot read is refused in the words of one that is
// not there, and one past the per-file limit is refused (#3095).
func TestSources_FileReadsAResourceAsTheCaller(t *testing.T) {
	src := refSources(8, 1<<20)
	body, err := src.File(as("ana-sub"), "mcp:resource:res_app")
	require.NoError(t, err)
	assert.Equal(t, []byte{0x89, 'P', 'N', 'G', 0, 1, 2, 0xff}, body)

	_, hidden := src.File(as("bo-sub"), "mcp:resource:res_app")
	_, missing := src.File(as("bo-sub"), "mcp:resource:res_none")
	require.Error(t, hidden)
	require.Error(t, missing)
	assert.Equal(t, missing.Error(), strings.Replace(hidden.Error(), "res_app", "res_none", 1), "an unreadable resource is refused as a missing one is")

	_, err = refSources(8, 4).File(as("ana-sub"), "mcp:resource:res_app")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "more than the 4")
}
