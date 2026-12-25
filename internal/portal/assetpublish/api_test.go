package assetpublish

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

type fakeAssets struct {
	portaldomain.AssetStore
	rows map[string]*portaldomain.Asset
}

func (f *fakeAssets) Get(_ context.Context, id string) (*portaldomain.Asset, error) {
	a, ok := f.rows[id]
	if !ok {
		return nil, errors.New("not found")
	}
	cp := *a
	return &cp, nil
}

type fakeShares struct {
	portaldomain.ShareStore
	byAsset    map[string][]portaldomain.Share
	collection map[string]portaldomain.SharePermission
}

func (f *fakeShares) ListByAsset(_ context.Context, id string) ([]portaldomain.Share, error) {
	return f.byAsset[id], nil
}

func (f *fakeShares) GetUserAssetPermissionViaCollection(_ context.Context, _, _, email string) (portaldomain.SharePermission, error) {
	return f.collection[email], nil
}

// pinStore applies publishes to the fake assets.
type pinStore struct {
	assets *fakeAssets
	err    error
}

func (p *pinStore) Publish(_ context.Context, id string, version int, _ string) (int, error) {
	if p.err != nil {
		return 0, p.err
	}
	a := p.assets.rows[id]
	if version == 0 {
		version = a.CurrentVersion
	}
	if version > a.CurrentVersion {
		return 0, ErrInvalid
	}
	a.PublishedVersion = version
	return version, nil
}

func (p *pinStore) PublishLatest(ctx context.Context, id string, looked int, actor string) (int, error) {
	a := p.assets.rows[id]
	if err := basedon.Current(looked, basedon.NewerError{Of: a.Name, Current: a.CurrentVersion}); err != nil {
		return 0, err
	}
	return p.Publish(ctx, id, a.CurrentVersion, actor)
}

func (p *pinStore) Unpublish(_ context.Context, id, _ string) (bool, error) {
	if p.err != nil {
		return false, p.err
	}
	had := p.assets.rows[id].PublishedVersion > 0
	p.assets.rows[id].PublishedVersion = 0
	return had, nil
}

const (
	ownerEmail      = "owner@example.com"
	editorEmail     = "editor@example.com"
	viewerEmail     = "viewer@example.com"
	collEditorEmail = "colleditor@example.com"
)

// fixture is the routes' stores and the mux serving them.
type fixture struct {
	assets *fakeAssets
	store  *pinStore
	status *fakeStatus
	mux    *http.ServeMux
}

func apiFixture() fixture {
	assets := &fakeAssets{rows: map[string]*portaldomain.Asset{
		"a1":  {ID: "a1", OwnerID: "u-owner", OwnerEmail: ownerEmail, Name: "Q3 report", CurrentVersion: 5},
		"rel": {ID: "rel", OwnerID: "u-owner", OwnerEmail: ownerEmail, CurrentVersion: 5, ReleasedVersion: 2},
	}}
	shares := &fakeShares{
		byAsset: map[string][]portaldomain.Share{"a1": {
			{AssetID: "a1", SharedWithEmail: editorEmail, Permission: portaldomain.PermissionEditor},
			{AssetID: "a1", SharedWithEmail: viewerEmail, Permission: portaldomain.PermissionViewer},
		}},
		collection: map[string]portaldomain.SharePermission{collEditorEmail: portaldomain.PermissionEditor},
	}
	store := &pinStore{assets: assets}
	status := &fakeStatus{}
	mux := http.NewServeMux()
	Mount(&Service{Store: store, Status: status, SetsStatus: true}, assets)(mux, access.New(access.Config{Assets: assets, Shares: shares}))
	return fixture{assets: assets, store: store, status: status, mux: mux}
}

func call(mux *http.ServeMux, method, path, email, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body))
	if email != "" {
		req = req.WithContext(access.ContextWithUser(req.Context(), &access.User{UserID: "u-" + email, Email: email}))
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

const pinPath = "/api/v1/portal/assets/a1/published-version"

func TestRoutes_TheOwnerAndEditorsPublish(t *testing.T) {
	for _, email := range []string{ownerEmail, editorEmail, collEditorEmail} {
		t.Run(email, func(t *testing.T) {
			f := apiFixture()
			assets, status, mux := f.assets, f.status, f.mux
			rec := call(mux, http.MethodPut, pinPath, email, `{"version":3}`)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			var got portaldomain.Asset
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
			assert.Equal(t, 3, got.PublishedVersion)
			assert.Equal(t, 3, assets.rows["a1"].PublishedVersion)
			require.Len(t, status.set, 1, "publishing an asset with no status marks it published")

			rec = call(mux, http.MethodPost, pinPath+"/latest", email, "")
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			assert.Equal(t, 5, assets.rows["a1"].PublishedVersion)

			rec = call(mux, http.MethodDelete, pinPath, email, "")
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			assert.Zero(t, assets.rows["a1"].PublishedVersion)
			assert.Len(t, status.set, 2, "stopping the pin sets no status")
		})
	}
}

func TestRoutes_Refusals(t *testing.T) {
	cases := map[string]struct {
		method, path, email, body string
		want                      int
	}{
		"no caller":          {http.MethodPut, pinPath, "", `{"version":3}`, http.StatusUnauthorized},
		"cannot open":        {http.MethodPut, pinPath, "stranger@example.com", `{"version":3}`, http.StatusNotFound},
		"a viewer":           {http.MethodPut, pinPath, viewerEmail, `{"version":3}`, http.StatusForbidden},
		"a viewer, latest":   {http.MethodPost, pinPath + "/latest", viewerEmail, "", http.StatusForbidden},
		"a viewer, stop":     {http.MethodDelete, pinPath, viewerEmail, "", http.StatusForbidden},
		"no body":            {http.MethodPut, pinPath, ownerEmail, ``, http.StatusBadRequest},
		"version zero":       {http.MethodPut, pinPath, ownerEmail, `{"version":0}`, http.StatusBadRequest},
		"after the newest":   {http.MethodPut, pinPath, ownerEmail, `{"version":6}`, http.StatusBadRequest},
		"a released asset":   {http.MethodPut, "/api/v1/portal/assets/rel/published-version", ownerEmail, `{"version":3}`, http.StatusConflict},
		"released, latest":   {http.MethodPost, "/api/v1/portal/assets/rel/published-version/latest", ownerEmail, "", http.StatusConflict},
		"missing asset":      {http.MethodDelete, "/api/v1/portal/assets/nope/published-version", ownerEmail, "", http.StatusNotFound},
		"a version as words": {http.MethodPut, pinPath, ownerEmail, `{"version":"three"}`, http.StatusBadRequest},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			mux := apiFixture().mux
			rec := call(mux, tc.method, tc.path, tc.email, tc.body)
			assert.Equal(t, tc.want, rec.Code, rec.Body.String())
		})
	}
}

func TestRoutes_StoreFailures(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want int
	}{
		"gone between the read and the write": {ErrNotFound, http.StatusNotFound},
		"database failure":                    {errors.New("boom"), http.StatusInternalServerError},
	} {
		t.Run(name, func(t *testing.T) {
			f := apiFixture()
			store, mux := f.store, f.mux
			store.err = tc.err
			rec := call(mux, http.MethodDelete, pinPath, ownerEmail, "")
			assert.Equal(t, tc.want, rec.Code, rec.Body.String())
			assert.NotContains(t, rec.Body.String(), "boom", "a store error is not repeated to the caller")
		})
	}
}

// readBackAssets loses the asset after the write, as a concurrent delete would.
type readBackAssets struct {
	*fakeAssets
	reads int
}

func (r *readBackAssets) Get(ctx context.Context, id string) (*portaldomain.Asset, error) {
	r.reads++
	if r.reads > 1 {
		return nil, errors.New("gone")
	}
	return r.fakeAssets.Get(ctx, id)
}

func TestRoutes_AReadBackFailureIsAServerError(t *testing.T) {
	f := apiFixture()
	inner, store := f.assets, f.store
	assets := &readBackAssets{fakeAssets: inner}
	mux := http.NewServeMux()
	Mount(&Service{Store: store}, assets)(mux, access.New(access.Config{Assets: assets, Shares: &fakeShares{}}))
	rec := call(mux, http.MethodPut, pinPath, ownerEmail, `{"version":3}`)
	assert.Equal(t, http.StatusInternalServerError, rec.Code, rec.Body.String())
}

// Publishing the newest version may say which one was looked at (#3584).
func TestRoutes_PublishLatestSaysWhichWasLookedAt(t *testing.T) {
	const latest = pinPath + "/latest"
	f := apiFixture()
	rec := call(f.mux, http.MethodPost, latest, ownerEmail, `{"version":4}`)
	assert.Equal(t, http.StatusConflict, rec.Code)
	assert.Contains(t, rec.Body.String(), "Q3 report has version 5 now, and you looked at version 4.")
	assert.Contains(t, rec.Body.String(), `"latest_version":5`)
	assert.Zero(t, f.assets.rows["a1"].PublishedVersion)
	for _, body := range []string{`{"version":-1}`, `{"version":"x"}`} {
		assert.Equal(t, http.StatusBadRequest, call(f.mux, http.MethodPost, latest, ownerEmail, body).Code, body)
	}
	for _, body := range []string{`{"version":5}`, ``, `{}`} {
		f.assets.rows["a1"].PublishedVersion = 0
		assert.Less(t, call(f.mux, http.MethodPost, latest, ownerEmail, body).Code, 300, body)
		assert.Equal(t, 5, f.assets.rows["a1"].PublishedVersion, body)
	}
}
