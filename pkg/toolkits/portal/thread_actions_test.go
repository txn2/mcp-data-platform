package portal

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

// --- fakes ------------------------------------------------------------------

// fakeThreadStore implements portal.ThreadStore for the toolkit, which reads
// and writes threads through the portal's routes (#2908) and calls the store
// only to link an insight to the threads it resolves.
type fakeThreadStore struct {
	linkErr error
}

func (*fakeThreadStore) CreateThread(_ context.Context, t portal.Thread, _ portal.ThreadEvent) (*portal.Thread, error) {
	return &t, nil
}

func (*fakeThreadStore) ListThreads(context.Context, portal.ThreadFilter) (rows []portal.ThreadWithMeta, total int, err error) {
	return nil, 0, nil
}

func (*fakeThreadStore) GetThread(context.Context, string) (*portal.Thread, error) {
	return nil, nil //nolint:nilnil // test stub
}

func (*fakeThreadStore) ListEvents(context.Context, string) ([]portal.ThreadEvent, error) {
	return nil, nil
}

func (*fakeThreadStore) NewestEvents(context.Context, map[string]int) (map[string][]portal.ThreadEvent, error) {
	return nil, nil //nolint:nilnil // test stub
}

func (*fakeThreadStore) AppendEvent(_ context.Context, e portal.ThreadEvent) (*portal.ThreadEvent, error) {
	return &e, nil
}

func (*fakeThreadStore) UpdateThread(context.Context, string, portal.ThreadUpdate, string, string) error {
	return nil
}

func (*fakeThreadStore) SoftDeleteThread(context.Context, string) error { return nil }

func (f *fakeThreadStore) LinkInsight(_ context.Context, ids []string, _, _, _ string) ([]string, error) {
	if f.linkErr != nil {
		return nil, f.linkErr
	}
	return ids, nil
}

func (*fakeThreadStore) RequestValidation(context.Context, string, string, string) error {
	return nil
}

func (*fakeThreadStore) RespondValidation(context.Context, string, portal.ValidationResponse, string, string) error {
	return nil
}

func (*fakeThreadStore) CountOpenByTargets(context.Context, string, []string, bool) (map[string]int, error) {
	return nil, nil //nolint:nilnil // test stub
}

func (*fakeThreadStore) Signoffs(context.Context, string, string, bool) ([]threads.Signer, error) {
	return nil, nil
}

var _ portal.ThreadStore = (*fakeThreadStore)(nil)

// fakeShareStore implements portal.ShareStore; only the two access-path methods
// used by canEditAsset / canEditCollection return configurable values.
type fakeShareStore struct {
	assetShare *portal.Share
	collPerm   portal.SharePermission
	// assetViaColl is the permission an asset grants through a collection.
	assetViaColl portal.SharePermission
}

func (f *fakeShareStore) GetActiveShareForTarget(_ context.Context, _, _, _, _ string) (*portal.Share, error) {
	return f.assetShare, nil
}

func (f *fakeShareStore) GetUserCollectionPermission(_ context.Context, _, _, _ string) (portal.SharePermission, error) {
	return f.collPerm, nil
}

// GetUserCollectionPermissions answers each id as GetUserCollectionPermission does.
func (f *fakeShareStore) GetUserCollectionPermissions(ctx context.Context, ids []string, userID, email string) (map[string]portal.SharePermission, error) {
	out := map[string]portal.SharePermission{}
	for _, id := range ids {
		if p, err := f.GetUserCollectionPermission(ctx, id, userID, email); err == nil && p != "" {
			out[id] = p
		}
	}
	return out, nil
}

func (*fakeShareStore) Insert(_ context.Context, _ *portal.Share) error            { return nil }
func (*fakeShareStore) GetByID(_ context.Context, _ string) (*portal.Share, error) { return nil, nil } //nolint:nilnil // test stub
func (*fakeShareStore) GetByToken(_ context.Context, _ string) (*portal.Share, error) {
	return nil, nil //nolint:nilnil // test stub
}

func (*fakeShareStore) ListByAsset(_ context.Context, _ string) ([]portal.Share, error) {
	return nil, nil
}

func (*fakeShareStore) ListByCollection(_ context.Context, _ string) ([]portal.Share, error) {
	return nil, nil
}

func (*fakeShareStore) ListByPrompt(_ context.Context, _ string) ([]portal.Share, error) {
	return nil, nil
}

func (*fakeShareStore) ListSharedWithUser(_ context.Context, _, _ string, _, _ int) ([]portal.SharedAsset, int, error) {
	return nil, 0, nil
}

func (*fakeShareStore) ListSharedCollectionsWithUser(_ context.Context, _, _ string, _, _ int) ([]portal.SharedCollection, int, error) {
	return nil, 0, nil
}

func (*fakeShareStore) ListSharedWithUserSince(_ context.Context, _, _ string, _ time.Time, _ int) ([]portal.SharedTargetRef, error) {
	return nil, nil
}

func (*fakeShareStore) ListSharedPromptsWithUser(_ context.Context, _, _ string) ([]portal.SharedPromptRef, error) {
	return nil, nil
}

func (*fakeShareStore) ListActiveShareSummaries(_ context.Context, _ []string) (map[string]portal.ShareSummary, error) {
	return nil, nil //nolint:nilnil // test stub
}

func (*fakeShareStore) ListActiveCollectionShareSummaries(_ context.Context, _ []string) (map[string]portal.ShareSummary, error) {
	return nil, nil //nolint:nilnil // test stub
}

func (f *fakeShareStore) GetUserAssetPermissionViaCollection(_ context.Context, _, _, _ string) (portal.SharePermission, error) {
	return f.assetViaColl, nil
}
func (*fakeShareStore) Revoke(_ context.Context, _ string) error          { return nil }
func (*fakeShareStore) IncrementAccess(_ context.Context, _ string) error { return nil }
func (*fakeShareStore) SetPermission(_ context.Context, _ string, _ portal.SharePermission) error {
	return nil
}

func (*fakeShareStore) UpdateLink(_ context.Context, _ string, _ portaldomain.LinkUpdate) error {
	return nil
}

var _ portal.ShareStore = (*fakeShareStore)(nil)

// errShareStore fails the shared-asset lookup so the pending gather errors.
type errShareStore struct{ fakeShareStore }

func (*errShareStore) ListSharedWithUser(_ context.Context, _, _ string, _, _ int) ([]portal.SharedAsset, int, error) {
	return nil, 0, errors.New("share boom")
}

var _ portal.ShareStore = (*errShareStore)(nil)

// --- helpers ----------------------------------------------------------------

const (
	ownerID    = "owner1"
	ownerEmail = "owner1@example.com"
	otherID    = "stranger"
)

func ownerCtx() context.Context {
	return middleware.WithPlatformContext(context.Background(),
		&middleware.PlatformContext{UserID: ownerID, UserEmail: ownerEmail})
}

func adminCtx() context.Context {
	return middleware.WithPlatformContext(context.Background(),
		&middleware.PlatformContext{UserID: "admin1", IsAdmin: true})
}

func strangerCtx() context.Context {
	return middleware.WithPlatformContext(context.Background(),
		&middleware.PlatformContext{UserID: otherID, UserEmail: "stranger@example.com"})
}

// threadToolkit builds a portal toolkit wired with the given thread store and
// an asset/collection/share store seeded so that `ownerID` owns asset_1 and
// collection_1.
func threadToolkit(t *testing.T, threads portal.ThreadStore, shares portal.ShareStore) *Toolkit {
	t.Helper()
	assets := newInMemoryAssetStore()
	require.NoError(t, assets.Insert(context.Background(), portal.Asset{ID: "asset_1", OwnerID: ownerID, OwnerEmail: ownerEmail}))
	colls := newInMemoryCollectionStore()
	require.NoError(t, colls.Insert(context.Background(), portal.Collection{ID: "collection_1", OwnerID: ownerID}))
	if shares == nil {
		shares = &fakeShareStore{}
	}
	return New(Config{
		Name: "test", S3Bucket: "b",
		ThreadStore: threads, AssetStore: assets, CollectionStore: colls, ShareStore: shares,
	})
}

func decodeResult(t *testing.T, res *mcp.CallToolResult) map[string]any {
	t.Helper()
	tc, ok := res.Content[0].(*mcp.TextContent)
	require.True(t, ok)
	var m map[string]any
	require.NoError(t, json.Unmarshal([]byte(tc.Text), &m))
	return m
}
