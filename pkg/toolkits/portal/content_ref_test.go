package portal

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// fileToolkit reads content_ref from a library of one file.
func fileToolkit(size int) (*Toolkit, *inMemoryAssetStore, context.Context) {
	store := newInMemoryAssetStore()
	tk := New(Config{Name: "test", AssetStore: store, S3Client: &mockS3Client{}, S3Bucket: "bucket", MaxContentSize: size})
	tk.SetContentFiles(func(_ context.Context, ref string, limit int64) (string, error) {
		switch {
		case ref == "mcp:resource:empty":
			return "", nil
		case ref != "mcp:resource:page":
			return "", errors.New("no managed resource you can read")
		case limit < int64(len("<p>filed</p>")):
			return "", errors.New("too large")
		}
		return "<p>filed</p>", nil
	})
	pc := middleware.NewPlatformContext("r")
	pc.UserID, pc.UserEmail = "user1", "user1@example.com"
	return tk, store, middleware.WithPlatformContext(context.Background(), pc)
}

func TestContentRef_IsSavedAsContentIs(t *testing.T) {
	tk, store, ctx := fileToolkit(0)
	res, _, err := tk.saveAssetFrom(ctx, nil, saveAssetInput{Name: "Page", ContentRef: "mcp:resource:page", ContentType: "text/html"})
	require.NoError(t, err)
	require.False(t, res.IsError, resultText(t, res))
	require.Len(t, store.assets, 1)
	for id, asset := range store.assets {
		assert.EqualValues(t, len("<p>filed</p>"), asset.SizeBytes)
		res, _, err = tk.updateFrom(ctx, manageAssetInput{AssetID: id, ContentRef: "mcp:resource:page"})
		require.NoError(t, err)
		assert.False(t, res.IsError, resultText(t, res))
	}
}

func TestContentRef_Refusals(t *testing.T) {
	for _, c := range []struct {
		name, want string
		size       int
		in         saveAssetInput
	}{
		{"both", "not both", 0, saveAssetInput{Content: "x", ContentRef: "mcp:resource:page"}},
		{"an object and a file", "not both", 0, saveAssetInput{contentStructured: true, ContentRef: "mcp:resource:page"}},
		{"neither", "content is required", 0, saveAssetInput{}},
		{"a file that cannot be read", "no managed resource you can read", 0, saveAssetInput{ContentRef: "mcp:resource:other"}},
		{"an empty file", "is empty", 0, saveAssetInput{ContentRef: "mcp:resource:empty"}},
		{"a file past the size limit", "too large", 4, saveAssetInput{ContentRef: "mcp:resource:page"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			tk, store, ctx := fileToolkit(c.size)
			c.in.Name, c.in.ContentType = "Page", "text/html"
			res, _, err := tk.saveAssetFrom(ctx, nil, c.in)
			require.NoError(t, err)
			require.True(t, res.IsError)
			assert.Contains(t, resultText(t, res), c.want)
			assert.Empty(t, store.assets)
		})
	}
	tk, _, ctx := fileToolkit(0)
	tk.SetContentFiles(nil)
	res, _, _ := tk.updateFrom(ctx, manageAssetInput{AssetID: "a", ContentRef: "mcp:resource:page"})
	assert.Contains(t, resultText(t, res), "no resource library")
	assert.Contains(t, bulkArgsRefusal(manageAssetInput{ContentRef: "mcp:resource:page"}), "one asset at a time")
}
