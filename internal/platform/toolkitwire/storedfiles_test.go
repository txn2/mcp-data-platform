package toolkitwire

import (
	"context"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/requestbody"
	"github.com/txn2/mcp-data-platform/internal/storedfile"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// sender is a toolkit whose calls send stored files.
type sender struct {
	recording
	files *requestbody.Files
}

func (s *sender) SetFiles(files *requestbody.Files) { s.files = files }

// oneAsset holds one asset, and is the object client its bytes are in.
type oneAsset struct {
	portaldomain.AssetStore
	portaldomain.S3Client
	asset portaldomain.Asset
	bytes string
}

func (o oneAsset) Get(context.Context, string) (*portaldomain.Asset, error) { return &o.asset, nil }

func (o oneAsset) GetObjectRange(_ context.Context, _, _ string, offset, length int64) (body []byte, size int64, err error) {
	end := min(offset+length, int64(len(o.bytes)))
	return []byte(o.bytes[offset:end]), int64(len(o.bytes)), nil
}

// stores is a deployment with assets and nothing else.
type stores struct {
	held     oneAsset
	toolkits *registry.Registry
}

func (stores) ResourceStore() resource.Store                       { return nil }
func (stores) ResourceS3Client() resource.S3Client                 { return nil }
func (s stores) PortalAssetStore() portaldomain.AssetStore         { return s.held }
func (stores) PortalVersionStore() portaldomain.VersionStore       { return nil }
func (stores) PortalShareStore() portaldomain.ShareStore           { return nil }
func (stores) PortalCollectionStore() portaldomain.CollectionStore { return nil }
func (s stores) PortalS3Client() portaldomain.S3Client             { return s.held }
func (stores) PersonaRegistry() *persona.Registry                  { return persona.NewRegistry() }
func (s stores) ToolkitRegistry() *registry.Registry               { return s.toolkits }

// TestStoredFiles holds #3201: a toolkit whose calls send files is handed the
// reader over the platform's stores, which opens a file as the caller.
func TestStoredFiles(t *testing.T) {
	reg := registry.NewRegistry()
	s := &sender{}
	require.NoError(t, reg.Register(s))
	files := StoredFiles(stores{toolkits: reg, held: oneAsset{
		asset: portaldomain.Asset{ID: "a1", OwnerEmail: "lee@example.com", CurrentVersion: 2, SizeBytes: 4, Name: "x.txt", ContentType: "text/plain"},
		bytes: "held",
	}}, "bucket", "admin")
	require.NotNil(t, s.files)

	as := func(email string) context.Context {
		return middleware.WithPlatformContext(context.Background(), &middleware.PlatformContext{UserID: email, UserEmail: email})
	}
	ctx, done := requestbody.With(as("lee@example.com"), s.files, nil)
	defer done()
	body, err := requestbody.Encode(ctx, requestbody.Input{Method: "PUT", Ref: "mcp:asset:a1"})
	require.NoError(t, err)
	req, err := body.Request(ctx, "PUT", "https://api.example.com/")
	require.NoError(t, err)
	sent, err := io.ReadAll(req.Body)
	require.NoError(t, err)
	assert.Equal(t, "held", string(sent))

	_, err = files.Find(as("sam@example.com"), "mcp:asset:a1", storedfile.Want{})
	require.ErrorIs(t, err, storedfile.ErrNotFound)
	_, err = files.Find(as("lee@example.com"), "mcp:resource:r1", storedfile.Want{})
	require.ErrorIs(t, err, storedfile.ErrNotFound)
}
