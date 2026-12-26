package collectionapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/assetlist"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/portalnoop"
	"github.com/txn2/mcp-data-platform/internal/portal/whocan"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

var (
	owner  = &access.User{UserID: "u-ann", Email: "ann@example.com"}
	editor = &access.User{UserID: "u-ed", Email: "ed@example.com"}
	viewer = &access.User{UserID: "u-vi", Email: "vi@example.com"}
	nobody = &access.User{UserID: "u-no", Email: "no@example.com"}
)

// collections holds ann's pack, of two sections and three assets, and one in
// Trash.
type collections struct{ portaldomain.CollectionStore }

func (collections) Get(_ context.Context, id string) (*portaldomain.Collection, error) {
	at := time.Now()
	switch id {
	case "pack":
		return &portaldomain.Collection{ID: "pack", OwnerID: owner.UserID, OwnerEmail: owner.Email, Name: "Monday pack", Sections: []portaldomain.CollectionSection{
			{ID: "s1", Title: "Key figures", Items: make([]portaldomain.CollectionItem, 2)}, {ID: "s2", Title: "Notes", Items: make([]portaldomain.CollectionItem, 1)},
		}}, nil
	case "trashed":
		return &portaldomain.Collection{ID: "trashed", OwnerID: owner.UserID, DeletedAt: &at}, nil
	}
	return nil, errors.New("no rows")
}

type shares struct{ portaldomain.ShareStore }

func (shares) GetUserCollectionPermission(_ context.Context, _, userID, _ string) (portaldomain.SharePermission, error) {
	switch userID {
	case editor.UserID:
		return portaldomain.PermissionEditor, nil
	case viewer.UserID:
		return portaldomain.PermissionViewer, nil
	}
	return "", nil
}

func (shares) ListByCollection(context.Context, string) ([]portaldomain.Share, error) {
	return []portaldomain.Share{
		{SharedWithUserID: editor.UserID, SharedWithEmail: editor.Email, Permission: portaldomain.PermissionEditor},
		{SharedWithUserID: viewer.UserID, SharedWithEmail: viewer.Email, Permission: portaldomain.PermissionViewer},
	}, nil
}

type server struct {
	mock sqlmock.Sqlmock
	mux  *http.ServeMux
}

func serve(t *testing.T, with ...func(*access.Config)) *server {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	mock.MatchExpectationsInOrder(false)
	s := &server{mock: mock, mux: http.NewServeMux()}
	projects := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{}`) })
	cfg := access.Config{Collections: collections{}, Shares: shares{portalnoop.NewShareStore()}}
	for _, set := range with {
		set(&cfg)
	}
	Mount(Config{
		Collections: collections{}, Lists: &assetlist.Store{DB: db}, DB: db, Who: whocan.Reader{DB: db}, Undo: undo.New(db), Projects: projects,
	})(s.mux, access.New(cfg))
	return s
}

func (s *server) ask(t *testing.T, method, target, body string, user *access.User) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), method, root+target, strings.NewReader(body))
	if user != nil {
		r = r.WithContext(access.ContextWithUser(r.Context(), user))
	}
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, r)
	return w
}

// opens is what the page of a collection reads: who can open it and who
// changed it.
func (s *server) opens(sharedBy string) {
	s.mock.ExpectQuery("ps.collection_id = \\$1").WillReturnRows(sqlmock.NewRows([]string{"e", "u", "p", "m", "v"}).
		AddRow(editor.Email, "", "", "restricted", "").AddRow(viewer.Email, "", "", "restricted", ""))
	s.mock.ExpectQuery("no_access").WillReturnRows(sqlmock.NewRows([]string{"email"}))
	s.mock.ExpectQuery("SELECT pc.updated_by").WillReturnRows(sqlmock.NewRows([]string{"by", "shared"}).AddRow("ed@example.com", sharedBy))
}

func pageOf(t *testing.T, w *httptest.ResponseRecorder) Page {
	t.Helper()
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var out Page
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	return out
}

func TestPageForEachReader(t *testing.T) {
	for _, tc := range []struct {
		user             *access.User
		mine, edit, mana bool
		total            int
	}{{owner, true, true, true, 3}, {editor, false, true, false, 3}, {viewer, false, false, false, 0}} {
		t.Run(tc.user.Email, func(t *testing.T) {
			s := serve(t)
			s.opens("ann@example.com")
			got := pageOf(t, s.ask(t, http.MethodGet, "pack/page", "", tc.user))
			assert.Equal(t, []bool{tc.mine, tc.edit, tc.mana}, []bool{got.Mine, got.CanEdit, got.CanManage})
			assert.Equal(t, 3, got.Assets)
			assert.Equal(t, []Section{{ID: "s1", Title: "Key figures", Assets: 2}, {ID: "s2", Title: "Notes", Assets: 1}}, got.Sections)
			assert.Equal(t, "ed@example.com", got.UpdatedBy)
			assert.Equal(t, "ann@example.com", got.SharedBy)
			assert.Equal(t, tc.total, got.Who.Total, "a reader is not told how many can open it")
			assert.Equal(t, tc.mana, len(got.Who.People) > 0, "and only the owner who")
		})
	}
}

// Whoever changed a collection last is not named to a person from outside, who
// is told only its owner and who shared it with them.
func TestPageForAPersonFromOutside(t *testing.T) {
	s := serve(t, func(c *access.Config) {
		c.PortalPermissions = func([]string) persona.PortalAccess { return persona.PortalAccess{External: true} }
	})
	s.opens("ann@example.com")
	w := s.ask(t, http.MethodGet, "pack/page", "", viewer)
	got := pageOf(t, w)
	assert.Empty(t, got.UpdatedBy)
	assert.Equal(t, "ann@example.com", got.SharedBy)
	assert.NotContains(t, w.Body.String(), "ed@example.com")

	s.opens("ed@example.com")
	assert.Equal(t, "ed@example.com", pageOf(t, s.ask(t, http.MethodGet, "pack/page", "", viewer)).UpdatedBy, "somebody they know is named")
}

func TestWhatCannotBeOpenedIsNotThere(t *testing.T) {
	s := serve(t)
	for _, tc := range []struct{ method, rest string }{{http.MethodGet, "/page"}, {http.MethodGet, "/assets/list"}, {http.MethodDelete, "/items/i1"}} {
		assert.Equal(t, http.StatusUnauthorized, s.ask(t, tc.method, "pack"+tc.rest, "", nil).Code, tc.rest)
		for id, user := range map[string]*access.User{"pack": nobody, "gone": owner, "trashed": owner} {
			w := s.ask(t, tc.method, id+tc.rest, "", user)
			assert.Equal(t, http.StatusNotFound, w.Code, id+tc.rest)
			assert.Contains(t, w.Body.String(), "collection not found")
		}
	}
	assert.NoError(t, s.mock.ExpectationsWereMet())
}

func TestPageThatCannotBeRead(t *testing.T) {
	s := serve(t)
	s.mock.ExpectQuery("ps.collection_id = \\$1").WillReturnError(errors.New("secret"))
	s.mock.ExpectQuery("SELECT pc.updated_by").WillReturnError(errors.New("secret"))
	w := s.ask(t, http.MethodGet, "pack/page", "", owner)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.Contains(t, w.Body.String(), "the collection could not be read; try again")
	assert.NotContains(t, w.Body.String(), "secret")
}

// An asset of the collection that the reader cannot open keeps its place and
// says nothing of itself.
func TestAssetsOfACollection(t *testing.T) {
	cols := []string{"id", "section", "position", "asset", "can", "total"}
	for name, tc := range map[string]struct {
		q             string
		page, perPage int
		args          []any
	}{
		"as it opens":       {"", 1, 100, nil},
		"a page of its own": {"?page=3&per_page=20", 3, 20, nil},
		"not more than 200": {"?per_page=5000", 1, 200, nil},
		"not a number":      {"?page=x&per_page=-4", 1, 100, nil},
	} {
		t.Run(name, func(t *testing.T) {
			s := serve(t)
			s.mock.ExpectQuery("FROM portal_collection_sections").WillReturnRows(sqlmock.NewRows(cols).AddRow("i1", "s1", 0, "hidden", false, 41))
			w := s.ask(t, http.MethodGet, "pack/assets/list"+tc.q, "", viewer)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			var got Assets
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
			assert.Equal(t, []int{tc.page, tc.perPage, 41}, []int{got.Page, got.PerPage, got.Total})
			require.Len(t, got.Items, 1)
			assert.Nil(t, got.Items[0].Asset)
		})
	}
	s := serve(t)
	w := s.ask(t, http.MethodGet, "pack/assets/list?q="+strings.Repeat("a", 201), "", viewer)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "Enter up to 200 characters.")
	assert.Equal(t, http.StatusForbidden, s.ask(t, http.MethodGet, "pack/assets/list?everyone=true", "", viewer).Code)
	s.mock.ExpectQuery("FROM portal_collection_sections").WillReturnError(errors.New("down"))
	assert.Equal(t, http.StatusInternalServerError, s.ask(t, http.MethodGet, "pack/assets/list", "", viewer).Code)
}

func TestRemoveAnItem(t *testing.T) {
	s := serve(t)
	w := s.ask(t, http.MethodDelete, "pack/items/i1", "", viewer)
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Contains(t, w.Body.String(), "you do not have permission to edit this collection")
	require.NoError(t, s.mock.ExpectationsWereMet(), "nothing was started")

	held := func(s *server) *sqlmock.ExpectedQuery {
		s.mock.MatchExpectationsInOrder(true)
		s.mock.ExpectBegin()
		return s.mock.ExpectQuery("FOR UPDATE")
	}
	s = serve(t)
	held(s).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("pack"))
	s.mock.ExpectQuery("DELETE FROM portal_collection_items").WithArgs("i1", "pack").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	s.mock.ExpectRollback()
	w = s.ask(t, http.MethodDelete, "pack/items/i1", "", editor)
	assert.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "this item is not in the collection")

	s = serve(t)
	held(s).WillReturnError(errors.New("down"))
	s.mock.ExpectRollback()
	assert.Equal(t, http.StatusInternalServerError, s.ask(t, http.MethodDelete, "pack/items/i1", "", editor).Code)

	s = serve(t)
	s.mock.ExpectBegin()
	s.mock.ExpectQuery("FOR UPDATE").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("pack"))
	s.mock.ExpectQuery("DELETE FROM portal_collection_items").WithArgs("i1", "pack").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("i1"))
	s.mock.ExpectExec("UPDATE portal_collections").WillReturnResult(sqlmock.NewResult(0, 1))
	s.mock.ExpectCommit()
	s.opens("ann@example.com")
	got := pageOf(t, s.ask(t, http.MethodDelete, "pack/items/i1", "", editor))
	assert.Equal(t, "pack", got.ID, "it answers the page as it is now")
	assert.NoError(t, s.mock.ExpectationsWereMet())
}

// A change to several goes through the route of each, projects by theirs.
func TestBulk(t *testing.T) {
	s := serve(t)
	s.mux.HandleFunc("DELETE "+root+"{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") != "pack" {
			w.WriteHeader(http.StatusNotFound)
		}
	})
	w := s.ask(t, http.MethodPost, "bulk", `{"action":"trash","ids":["pack","gone"]}`, owner)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"applied":["pack"]`)
	assert.Contains(t, w.Body.String(), `"id":"gone"`)

	s.mock.ExpectQuery("project_links").WithArgs("collection", sqlmock.AnyArg(), sqlmock.AnyArg()).WillReturnRows(sqlmock.NewRows([]string{"i", "p"}))
	s.mock.ExpectExec("INSERT INTO undo_steps").WillReturnResult(sqlmock.NewResult(0, 1))
	w = s.ask(t, http.MethodPost, "bulk", `{"action":"add_to_project","ids":["pack"],"args":{"project_ids":["p1"]}}`, owner)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"applied":["pack"]`, "the routes of projects are on another mux")
	assert.Contains(t, w.Body.String(), `"undo"`)
}
