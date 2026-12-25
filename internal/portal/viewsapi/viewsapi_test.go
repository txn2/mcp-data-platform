package viewsapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/views"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

var errBoom = errors.New("boom")

var (
	owner  = &access.User{UserID: "u1", Email: "jane@example.com"}
	editor = &access.User{UserID: "u2", Email: "bob@example.com"}
	viewer = &access.User{UserID: "u3", Email: "carol@example.com"}
	guest  = &access.User{UserID: "g1", Email: "guest@client.example", Roles: []string{"client-a"}}
	admin  = &access.User{UserID: "ad", Email: "admin@example.com", Roles: []string{"admin"}}
)

// fakeStore holds views and shares in memory and decides visibility as the
// real store does: owned, or shared with the reach's user id, or everyone
// signed in unless the reach is external.
type fakeStore struct {
	views    map[string]*views.View
	shares   map[string][]views.Share
	everyone map[string]bool
	err      error
	updated  *views.View
	deleted  string
	revoked  string
}

func newStore() *fakeStore {
	return &fakeStore{
		views: map[string]*views.View{"v1": {ID: "v1", OwnerID: "u1", OwnerEmail: "jane@example.com", Name: "Finance", Sort: "updated_at:desc", Layout: views.LayoutGrid}},
		shares: map[string][]views.Share{"v1": {
			{ID: "s1", ViewID: "v1", SharedWithUserID: "u2", Permission: views.PermissionEditor},
			{ID: "s2", ViewID: "v1", SharedWithUserID: "u3", Permission: views.PermissionViewer},
			{ID: "s3", ViewID: "v1", SharedWithUserID: "g1", Permission: views.PermissionEditor},
		}},
		everyone: map[string]bool{},
	}
}

func (f *fakeStore) perm(r *portaldomain.Reach, v *views.View) views.Permission {
	if v.OwnerID == r.Owner.UserID {
		return views.PermissionOwner
	}
	best := views.PermissionNone
	if f.everyone[v.ID] && !r.External {
		best = views.PermissionViewer
	}
	for _, s := range f.shares[v.ID] {
		if s.SharedWithUserID == r.Owner.UserID {
			best = s.Permission
		}
	}
	if best == views.PermissionEditor && r.External {
		best = views.PermissionViewer
	}
	return best
}

func (f *fakeStore) List(_ context.Context, r *portaldomain.Reach) ([]views.View, error) {
	out := []views.View{}
	for _, v := range f.views {
		if p := f.perm(r, v); p != views.PermissionNone {
			c := *v
			c.Permission = p
			out = append(out, c)
		}
	}
	return out, f.err
}

func (*fakeStore) OwnerNames(_ context.Context, of []views.View) (map[string]string, error) {
	out := map[string]string{}
	for _, v := range of {
		out[v.OwnerEmail] = v.OwnerEmail
	}
	return out, nil
}

func (f *fakeStore) Get(_ context.Context, r *portaldomain.Reach, id string) (*views.View, error) {
	if f.err != nil {
		return nil, f.err
	}
	v, ok := f.views[id]
	if !ok || f.perm(r, v) == views.PermissionNone {
		return nil, views.ErrNotFound
	}
	c := *v
	c.Permission = f.perm(r, v)
	return &c, nil
}

func (f *fakeStore) GetAny(_ context.Context, id string) (*views.View, error) {
	v, ok := f.views[id]
	if !ok {
		return nil, views.ErrNotFound
	}
	c := *v
	c.Permission = views.PermissionOwner
	return &c, nil
}

func (f *fakeStore) Create(_ context.Context, v *views.View) error {
	if err := v.Validate(); err != nil {
		return fmt.Errorf("validating the view: %w", err)
	}
	if f.err != nil {
		return f.err
	}
	v.ID = "v-new"
	f.views[v.ID] = v
	return nil
}

func (f *fakeStore) Update(_ context.Context, v *views.View) error {
	if err := v.Validate(); err != nil {
		return fmt.Errorf("validating the view: %w", err)
	}
	f.updated = v
	return f.err
}

func (f *fakeStore) Delete(_ context.Context, id string) error {
	f.deleted = id
	return f.err
}

func (f *fakeStore) Shares(_ context.Context, id string) ([]views.Share, error) {
	return f.shares[id], f.err
}

func (f *fakeStore) AddShare(_ context.Context, sh *views.Share) error {
	if f.err != nil {
		return f.err
	}
	f.shares[sh.ViewID] = append(f.shares[sh.ViewID], *sh)
	if sh.Everyone {
		f.everyone[sh.ViewID] = true
	}
	return nil
}

func (f *fakeStore) RevokeShare(_ context.Context, viewID, shareID string) error {
	if shareID == "missing" {
		return views.ErrNotFound
	}
	f.revoked = viewID + "/" + shareID
	return f.err
}

// fakeAssets lists two assets: one each opener may open is the runner's job
// in SQL, so the fake records the reach it was handed.
type fakeAssets struct {
	portaldomain.AssetStore
	reach *portaldomain.Reach
	err   error
}

func (f *fakeAssets) List(_ context.Context, filter portaldomain.AssetFilter) ([]portaldomain.Asset, int, error) {
	f.reach = filter.Reach
	return []portaldomain.Asset{{ID: "a1", OwnerID: "u9", Name: "Q4 revenue"}}, 1, f.err
}

type fakeShares struct{ portaldomain.ShareStore }

// vanishingStore loses every view it is asked to update.
type vanishingStore struct{ *fakeStore }

func (vanishingStore) Update(context.Context, *views.View) error { return views.ErrNotFound }

// plainLists reads a view as its owner does.
type plainLists struct{}

func (plainLists) Requests(_ context.Context, _ *portaldomain.Reach, all []*views.View) ([]views.ListRequest, error) {
	out := make([]views.ListRequest, len(all))
	for i, v := range all {
		out[i] = v.Request()
	}
	return out, nil
}

func (plainLists) Prepare(_ context.Context, _ *portaldomain.Reach, v *views.View) error {
	return v.Validate()
}

func noStars(context.Context, *access.User) (map[string]bool, error) {
	return map[string]bool{"v1": true}, nil
}

func newServer(t *testing.T, store *fakeStore, assets *fakeAssets, cfg Config) *http.ServeMux {
	t.Helper()
	checker := access.New(access.Config{
		AdminRule: func(roles []string) bool { return len(roles) > 0 && roles[0] == "admin" },
		PortalPermissions: func(roles []string) persona.PortalAccess {
			return persona.PortalAccess{External: len(roles) > 0 && roles[0] == "client-a"}
		},
	})
	cfg.Store, cfg.Runner, cfg.Shares = store, &views.Runner{Assets: assets}, fakeShares{}
	cfg.Lists, cfg.Stars = plainLists{}, noStars
	mux := http.NewServeMux()
	Mount(cfg)(mux, checker)
	return mux
}

func call(mux *http.ServeMux, user *access.User, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body))
	if user != nil {
		req = req.WithContext(access.ContextWithUser(req.Context(), user))
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestListAndGet(t *testing.T) {
	store := newStore()
	mux := newServer(t, store, &fakeAssets{}, Config{})

	rec := call(mux, editor, http.MethodGet, "/api/v1/portal/views", "")
	require.Equal(t, http.StatusOK, rec.Code)
	var list ViewsResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &list))
	require.Len(t, list.Views, 1)
	assert.Equal(t, views.PermissionEditor, list.Views[0].Permission)

	rec = call(mux, guest, http.MethodGet, "/api/v1/portal/views/v1", "")
	require.Equal(t, http.StatusOK, rec.Code)
	var v views.View
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &v))
	assert.Equal(t, views.PermissionViewer, v.Permission, "a guest's editor share opens as viewer")

	stranger := &access.User{UserID: "u7", Email: "dan@example.com"}
	assert.Equal(t, http.StatusNotFound, call(mux, stranger, http.MethodGet, "/api/v1/portal/views/v1", "").Code)
	assert.Equal(t, http.StatusNotFound, call(mux, owner, http.MethodGet, "/api/v1/portal/views/nope", "").Code)
	assert.Equal(t, http.StatusUnauthorized, call(mux, nil, http.MethodGet, "/api/v1/portal/views", "").Code)

	rec = call(mux, admin, http.MethodGet, "/api/v1/portal/views/v1", "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &v))
	assert.Equal(t, views.PermissionOwner, v.Permission, "an administrator manages every view")

	store.err = errBoom
	assert.Equal(t, http.StatusInternalServerError, call(mux, owner, http.MethodGet, "/api/v1/portal/views", "").Code)
	assert.Equal(t, http.StatusInternalServerError, call(mux, owner, http.MethodGet, "/api/v1/portal/views/v1", "").Code)
}

// Everyone signed in reaches a person, never a guest (#2505).
func TestEveryoneLeavesOutGuests(t *testing.T) {
	store := newStore()
	store.views["v2"] = &views.View{ID: "v2", OwnerID: "u1", Name: "Everyone"}
	store.everyone["v2"] = true
	mux := newServer(t, store, &fakeAssets{}, Config{})
	assert.Equal(t, http.StatusOK, call(mux, &access.User{UserID: "u7"}, http.MethodGet, "/api/v1/portal/views/v2", "").Code)
	assert.Equal(t, http.StatusNotFound, call(mux, guest, http.MethodGet, "/api/v1/portal/views/v2", "").Code)
}

func TestCreate(t *testing.T) {
	store := newStore()
	mux := newServer(t, store, &fakeAssets{}, Config{})
	rec := call(mux, owner, http.MethodPost, "/api/v1/portal/views",
		`{"name":"Deprecated","filters":{"tags":["q4"],"status":"deprecated"},"layout":"board_status"}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.Equal(t, "u1", store.views["v-new"].OwnerID)
	assert.Equal(t, views.LayoutBoardStatus, store.views["v-new"].Layout)

	assert.Equal(t, http.StatusBadRequest, call(mux, owner, http.MethodPost, "/api/v1/portal/views", `{"name":""}`).Code)
	assert.Equal(t, http.StatusBadRequest, call(mux, owner, http.MethodPost, "/api/v1/portal/views", `{`).Code)
	assert.Equal(t, http.StatusForbidden, call(mux, guest, http.MethodPost, "/api/v1/portal/views", `{"name":"n"}`).Code)
	store.err = errBoom
	assert.Equal(t, http.StatusInternalServerError, call(mux, owner, http.MethodPost, "/api/v1/portal/views", `{"name":"n"}`).Code)
}

// A viewer cannot change the filters; an editor can (#2505).
func TestUpdate(t *testing.T) {
	store := newStore()
	mux := newServer(t, store, &fakeAssets{}, Config{})
	body := `{"filters":{"tags":["q1"]},"sort":"name:asc","name":"Renamed","description":"d","layout":"table"}`
	assert.Equal(t, http.StatusForbidden, call(mux, viewer, http.MethodPatch, "/api/v1/portal/views/v1", body).Code)
	assert.Nil(t, store.updated)
	assert.Equal(t, http.StatusForbidden, call(mux, guest, http.MethodPatch, "/api/v1/portal/views/v1", body).Code)

	rec := call(mux, editor, http.MethodPatch, "/api/v1/portal/views/v1", body)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, []string{"q1"}, store.updated.Filters.Tags)
	assert.Equal(t, "Renamed", store.updated.Name)
	assert.Equal(t, "name:asc", store.updated.Sort)
	assert.Equal(t, views.LayoutTable, store.updated.Layout)

	assert.Equal(t, http.StatusBadRequest, call(mux, owner, http.MethodPatch, "/api/v1/portal/views/v1", `{"layout":"kanban"}`).Code)
	assert.Equal(t, http.StatusBadRequest, call(mux, owner, http.MethodPatch, "/api/v1/portal/views/v1", `[`).Code)

	// A view deleted between the read and the write reads as not found.
	vanishing := &vanishingStore{newStore()}
	mux = http.NewServeMux()
	Mount(Config{Store: vanishing, Runner: &views.Runner{Assets: &fakeAssets{}}, Shares: fakeShares{}, Lists: plainLists{}, Stars: noStars})(mux, access.New(access.Config{}))
	assert.Equal(t, http.StatusNotFound, call(mux, owner, http.MethodPatch, "/api/v1/portal/views/v1", `{}`).Code)
}

// Only the owner or an administrator deletes a view and manages its shares.
func TestOwnerOnlyActions(t *testing.T) {
	store := newStore()
	mux := newServer(t, store, &fakeAssets{}, Config{Personas: func() []string { return []string{"finance"} }})
	for _, user := range []*access.User{editor, viewer} {
		assert.Equal(t, http.StatusForbidden, call(mux, user, http.MethodDelete, "/api/v1/portal/views/v1", "").Code)
		assert.Equal(t, http.StatusForbidden, call(mux, user, http.MethodGet, "/api/v1/portal/views/v1/shares", "").Code)
		assert.Equal(t, http.StatusForbidden, call(mux, user, http.MethodPost, "/api/v1/portal/views/v1/shares", `{"everyone":true}`).Code)
		assert.Equal(t, http.StatusForbidden, call(mux, user, http.MethodDelete, "/api/v1/portal/views/v1/shares/s1", "").Code)
	}
	assert.Empty(t, store.deleted)

	rec := call(mux, owner, http.MethodGet, "/api/v1/portal/views/v1/shares", "")
	require.Equal(t, http.StatusOK, rec.Code)
	var shares SharesResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &shares))
	assert.Len(t, shares.Shares, 3)

	assert.Equal(t, http.StatusCreated, call(mux, owner, http.MethodPost, "/api/v1/portal/views/v1/shares",
		`{"shared_with_persona":"finance","permission":"editor"}`).Code)
	assert.Equal(t, http.StatusBadRequest, call(mux, owner, http.MethodPost, "/api/v1/portal/views/v1/shares",
		`{"shared_with_persona":"nobody"}`).Code)
	assert.Equal(t, http.StatusBadRequest, call(mux, owner, http.MethodPost, "/api/v1/portal/views/v1/shares",
		`{"everyone":true,"shared_with_email":"x@example.com"}`).Code)
	assert.Equal(t, http.StatusBadRequest, call(mux, owner, http.MethodPost, "/api/v1/portal/views/v1/shares", `nope`).Code)
	assert.Equal(t, http.StatusCreated, call(mux, admin, http.MethodPost, "/api/v1/portal/views/v1/shares", `{"everyone":true}`).Code)

	assert.Equal(t, http.StatusNoContent, call(mux, owner, http.MethodDelete, "/api/v1/portal/views/v1/shares/s2", "").Code)
	assert.Equal(t, "v1/s2", store.revoked)
	assert.Equal(t, http.StatusNotFound, call(mux, owner, http.MethodDelete, "/api/v1/portal/views/v1/shares/missing", "").Code)

	assert.Equal(t, http.StatusNoContent, call(mux, admin, http.MethodDelete, "/api/v1/portal/views/v1", "").Code)
	assert.Equal(t, "v1", store.deleted)

	store.err = errBoom
	assert.Equal(t, http.StatusInternalServerError, call(mux, owner, http.MethodGet, "/api/v1/portal/views/v1", "").Code)
	store.err = nil
	failing := &failingStore{store}
	mux = http.NewServeMux()
	Mount(Config{Store: failing, Runner: &views.Runner{Assets: &fakeAssets{}}, Shares: fakeShares{}, Lists: plainLists{}, Stars: noStars})(mux, access.New(access.Config{}))
	assert.Equal(t, http.StatusInternalServerError, call(mux, owner, http.MethodDelete, "/api/v1/portal/views/v1", "").Code)
	assert.Equal(t, http.StatusInternalServerError, call(mux, owner, http.MethodGet, "/api/v1/portal/views/v1/shares", "").Code)
	assert.Equal(t, http.StatusInternalServerError, call(mux, owner, http.MethodDelete, "/api/v1/portal/views/v1/shares/s1", "").Code)
	assert.Equal(t, http.StatusInternalServerError, call(mux, owner, http.MethodPost, "/api/v1/portal/views/v1/shares", `{"everyone":true}`).Code)
	// A view already gone when the delete lands is deleted all the same.
	gone := &goneStore{store}
	mux = http.NewServeMux()
	Mount(Config{Store: gone, Runner: &views.Runner{Assets: &fakeAssets{}}, Shares: fakeShares{}, Lists: plainLists{}, Stars: noStars})(mux, access.New(access.Config{}))
	assert.Equal(t, http.StatusNoContent, call(mux, owner, http.MethodDelete, "/api/v1/portal/views/v1", "").Code)
	// A canceled request writes nothing.
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/x", http.NoBody)
	stopped := httptest.NewRecorder()
	fail(stopped, req, errRead, context.Canceled)
	assert.Equal(t, http.StatusOK, stopped.Code)
}

// failingStore reads views and fails every write and share read.
type failingStore struct{ *fakeStore }

func (failingStore) Delete(context.Context, string) error                  { return errBoom }
func (failingStore) Shares(context.Context, string) ([]views.Share, error) { return nil, errBoom }
func (failingStore) RevokeShare(context.Context, string, string) error     { return errBoom }
func (failingStore) AddShare(context.Context, *views.Share) error          { return errBoom }

// goneStore finds the view and then finds it already deleted.
type goneStore struct{ *fakeStore }

func (goneStore) Delete(context.Context, string) error { return views.ErrNotFound }

func TestSharingWithheld(t *testing.T) {
	store := newStore()
	mux := newServer(t, store, &fakeAssets{}, Config{MayShare: func(*access.User) bool { return false }})
	assert.Equal(t, http.StatusForbidden, call(mux, owner, http.MethodPost, "/api/v1/portal/views/v1/shares", `{"everyone":true}`).Code)
	assert.Equal(t, http.StatusCreated, call(mux, admin, http.MethodPost, "/api/v1/portal/views/v1/shares", `{"everyone":true}`).Code)
	// With no persona list, no persona share is admitted.
	assert.Equal(t, http.StatusBadRequest, call(mux, admin, http.MethodPost, "/api/v1/portal/views/v1/shares", `{"shared_with_persona":"finance"}`).Code)
	store.err = errBoom
	assert.Equal(t, http.StatusInternalServerError, call(mux, admin, http.MethodGet, "/api/v1/portal/views/v1/shares", "").Code)
}

// A run is the opener's: the reach handed to the store is theirs.
func TestRun(t *testing.T) {
	store := newStore()
	assets := &fakeAssets{}
	mux := newServer(t, store, assets, Config{})
	rec := call(mux, viewer, http.MethodGet, "/api/v1/portal/views/v1/run?limit=5&offset=2", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var res RunResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &res))
	assert.Equal(t, "v1", res.View.ID)
	assert.Equal(t, 5, res.Limit)
	assert.Equal(t, 2, res.Offset)
	require.Len(t, res.Data, 1)
	assert.Equal(t, "u3", assets.reach.Owner.UserID)
	assert.False(t, assets.reach.External)

	require.Equal(t, http.StatusOK, call(mux, guest, http.MethodGet, "/api/v1/portal/views/v1/run", "").Code)
	assert.True(t, assets.reach.External, "a guest's run is marked external")

	assert.Equal(t, http.StatusNotFound, call(mux, &access.User{UserID: "u7"}, http.MethodGet, "/api/v1/portal/views/v1/run", "").Code)
	assets.err = errBoom
	assert.Equal(t, http.StatusInternalServerError, call(mux, viewer, http.MethodGet, "/api/v1/portal/views/v1/run", "").Code)
}

// The list of views is searched, narrowed and counted for its reader, and each
// view is the request for the asset list it stands for (#3358).
func TestTheListOfViews(t *testing.T) {
	store := newStore()
	store.views["v2"] = &views.View{ID: "v2", OwnerID: "u3", OwnerEmail: "carol@example.com", Name: "Hers", Layout: views.LayoutTable}
	mux := newServer(t, store, &fakeAssets{}, Config{})
	made := call(mux, owner, http.MethodPost, "/api/v1/portal/views",
		`{"name":"Weekly","layout":"table","list":{"q":"stores","filters":{"status":["published","draft"],"every_tag":["weekly"],"kind":["csv"]},"sort":"-size"}}`)
	require.Equal(t, http.StatusCreated, made.Code, made.Body.String())
	var v views.View
	require.NoError(t, json.Unmarshal(made.Body.Bytes(), &v))
	assert.Equal(t, []string{"weekly"}, v.Filters.Tags, "what a field of a view holds stays there, for an agent and the release before")
	assert.Equal(t, "size_bytes:desc", v.Sort)
	assert.Equal(t, map[string][]string{"status": {"published", "draft"}, "every_tag": {"weekly"}, "kind": {"csv"}}, v.List.Filters)
	assert.Equal(t, "-size", v.List.Sort)
	assert.Equal(t, "stores", v.List.Query)

	var page Page
	read := func(user *access.User, query string) {
		t.Helper()
		rec := call(mux, user, http.MethodGet, "/api/v1/portal/views/list?"+query, "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		page = Page{}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page))
	}
	read(owner, "sort=name")
	require.Len(t, page.Items, 2, "carol's view is not there")
	assert.Equal(t, 2, page.All)
	assert.True(t, page.Items[0].Starred && page.Items[0].Mine)
	assert.NotNil(t, page.Items[0].SharedWith)
	assert.NotNil(t, page.Items[0].List)
	read(owner, "q=week&f.layout=table")
	assert.Equal(t, 1, page.Total)
	read(owner, "f.starred=yes")
	assert.Equal(t, "Finance", page.Items[0].Name)
	read(editor, "f.scope=shared")
	require.Len(t, page.Items, 1)
	assert.Nil(t, page.Items[0].SharedWith, "who else it is shared with is its owner's to know")
	assert.Equal(t, http.StatusBadRequest, call(mux, owner, http.MethodGet, "/api/v1/portal/views/list?f.color=red", "").Code)
	assert.Equal(t, http.StatusUnauthorized, call(mux, nil, http.MethodGet, "/api/v1/portal/views/list", "").Code)
}
