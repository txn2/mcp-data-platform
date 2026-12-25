package portal

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// publishedHandler serves an asset whose version 3 is published while
// version 5 is its newest (#2510), shared with "reader" at perm.
func publishedHandler(perm SharePermission, user *User, history bool) (*Handler, *mockS3Client) {
	now := time.Now()
	asset := &Asset{
		ID: "a1", OwnerID: "owner", OwnerEmail: "owner@example.com", Name: "r.md", ContentType: "text/markdown",
		S3Bucket: "b", S3Key: "k5", CurrentVersion: 5, PublishedVersion: 3, Tags: []string{}, CreatedAt: now, UpdatedAt: now,
	}
	v3 := AssetVersion{AssetID: "a1", Version: 3, S3Key: "k3", S3Bucket: "b", ContentType: "text/markdown"}
	s3 := &mockS3Client{objects: map[string][]byte{"k3": []byte("v3"), "k5": []byte("v5")}}
	deps := Deps{
		AssetStore: &mockAssetStore{getAsset: asset},
		ShareStore: &mockShareStore{listByAsset: []Share{{
			ID: "s1", AssetID: "a1", SharedWithUserID: "reader", Permission: perm, AccessMode: AccessModeRestricted,
		}}},
		VersionStore: &mockVersionStore{getVersion: &v3, listVersions: []AssetVersion{
			{Version: 5}, {Version: 4}, v3, {Version: 2}, {Version: 1},
		}, listTotal: 5},
		S3Client: s3, S3Bucket: "b", PublicBaseURL: "https://example.com", ContentURLKey: testContentURLKey,
		RateLimit: RateLimitConfig{RequestsPerMinute: 600, BurstSize: 100},
		PersonaResolver: func([]string) *PersonaInfo {
			return &PersonaInfo{Name: "readers", Portal: persona.PortalAccess{History: &history}}
		},
	}
	return NewHandler(deps, testAuthMiddleware(user)), s3
}

func publishedGet(h *Handler, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), http.MethodGet, path, http.NoBody))
	return w
}

var publishedReader = &User{UserID: "reader", Email: "reader@example.com"}

// A reader is served the published version and refused the newer ones by
// number; the owner and an editor read the newest.
func TestPublished_ReadersAreServedThePublishedVersion(t *testing.T) {
	viewer, _ := publishedHandler(PermissionViewer, publishedReader, false)
	w := publishedGet(viewer, "/api/v1/portal/assets/a1/content")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "v3", w.Body.String())
	assert.Equal(t, http.StatusOK, publishedGet(viewer, "/api/v1/portal/assets/a1/versions/3/content").Code)
	assert.Equal(t, http.StatusForbidden, publishedGet(viewer, "/api/v1/portal/assets/a1/versions/5/content").Code)
	assert.Equal(t, http.StatusForbidden, publishedGet(viewer, "/api/v1/portal/assets/a1/content-url?version=5").Code)
	w = publishedGet(viewer, "/api/v1/portal/assets/a1/content-url")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"version":3`)

	for name, h := range map[string]*Handler{
		"owner":  first(publishedHandler(PermissionViewer, &User{UserID: "owner", Email: "owner@example.com"}, false)),
		"editor": first(publishedHandler(PermissionEditor, publishedReader, false)),
	} {
		w := publishedGet(h, "/api/v1/portal/assets/a1/content")
		require.Equal(t, http.StatusOK, w.Code, name)
		assert.Equal(t, "v5", w.Body.String(), name)
		assert.Equal(t, http.StatusOK, publishedGet(h, "/api/v1/portal/assets/a1/content-url?version=5").Code, name)
	}
}

func first(h *Handler, _ *mockS3Client) *Handler { return h }

// A reader whose persona shows history lists versions up to the published
// one, and reads none after it.
func TestPublished_AReadersHistoryStopsAtThePublishedVersion(t *testing.T) {
	h, _ := publishedHandler(PermissionViewer, publishedReader, true)
	w := publishedGet(h, "/api/v1/portal/assets/a1/versions")
	require.Equal(t, http.StatusOK, w.Code)
	var got struct {
		Data  []AssetVersion `json:"data"`
		Total int            `json:"total"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, 3, got.Total)
	for _, v := range got.Data {
		assert.LessOrEqual(t, v.Version, 3)
	}
	assert.Equal(t, http.StatusOK, publishedGet(h, "/api/v1/portal/assets/a1/versions/2/content").Code)
	assert.Equal(t, http.StatusForbidden, publishedGet(h, "/api/v1/portal/assets/a1/versions/4/content").Code)

	editor, _ := publishedHandler(PermissionEditor, publishedReader, false)
	require.NoError(t, json.Unmarshal(publishedGet(editor, "/api/v1/portal/assets/a1/versions").Body.Bytes(), &got))
	assert.Equal(t, 5, got.Total, "an editor lists every version")
}

// A share link's viewer is a reader.
func TestPublished_AShareLinkServesThePublishedVersion(t *testing.T) {
	h, s3 := publishedHandler(PermissionViewer, nil, false)
	h.deps.ShareStore = &mockShareStore{getByTokenRes: &Share{
		AccessMode: AccessModePublic, ID: "s1", AssetID: "a1", Token: "tok1", NoticeText: defaultNoticeText,
	}}
	w := publishedGet(NewHandler(h.deps, nil), "/portal/view/tok1")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "k3", s3.getKey)
}

// A reader's copy is made from the version they read.
func TestPublished_AReadersCopyIsThePublishedVersion(t *testing.T) {
	h, s3 := publishedHandler(PermissionViewer, publishedReader, false)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/portal/assets/a1/copy", http.NoBody))
	assert.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, "k3", s3.getKey)
}

// A reader's get and provenance describe the published version: its number,
// size and object, and none of what produced the versions after it; the owner
// reads the newest record (#2510).
func TestPublished_AReadersRecordIsThePublishedVersion(t *testing.T) {
	read := func(h *Handler, path string, into any) {
		t.Helper()
		w := publishedGet(h, path)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), into))
	}
	viewer, _ := publishedHandler(PermissionViewer, publishedReader, false)
	store, ok := viewer.deps.AssetStore.(*mockAssetStore)
	require.True(t, ok)
	store.getAsset.Provenance = Provenance{Captures: []ProvenanceCapture{{Version: 2}, {Version: 3}, {Version: 5}}}
	store.provenancePage = []ProvenanceCapture{{Version: 5}, {Version: 3}, {Version: 2}}
	var got Asset
	read(viewer, "/api/v1/portal/assets/a1", &got)
	assert.Equal(t, 3, got.CurrentVersion)
	assert.Equal(t, "k3", got.S3Key)
	assert.Len(t, got.Provenance.Captures, 2)
	var page struct {
		Captures []ProvenanceCapture `json:"captures"`
	}
	read(viewer, "/api/v1/portal/assets/a1/provenance", &page)
	assert.Len(t, page.Captures, 2)

	owner := first(publishedHandler(PermissionViewer, &User{UserID: "owner", Email: "owner@example.com"}, false))
	read(owner, "/api/v1/portal/assets/a1", &got)
	assert.Equal(t, 5, got.CurrentVersion)

	broken, _ := publishedHandler(PermissionViewer, publishedReader, false)
	versions, ok := broken.deps.VersionStore.(*mockVersionStore)
	require.True(t, ok)
	versions.getVersion = nil
	assert.Equal(t, http.StatusInternalServerError, publishedGet(broken, "/api/v1/portal/assets/a1").Code)
}
