package whocan

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/portalnoop"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

var (
	owner  = &access.User{UserID: "u-ann", Email: "ann@example.com"}
	editor = &access.User{UserID: "u-ed", Email: "ed@example.com"}
	viewer = &access.User{UserID: "u-vi", Email: "vi@example.com"}
	nobody = &access.User{UserID: "u-no", Email: "no@example.com"}
	admin  = &access.User{UserID: "u-ad", Email: "ad@example.com", Roles: []string{"admin"}}
)

func deleted() *time.Time { at := time.Now(); return &at }

// items is an asset store with one asset of ann and one in Trash.
type items struct{ portaldomain.AssetStore }

func (items) Get(_ context.Context, id string) (*portaldomain.Asset, error) {
	switch id {
	case "a":
		return &portaldomain.Asset{ID: "a", OwnerID: owner.UserID, OwnerEmail: owner.Email}, nil
	case "trashed":
		return &portaldomain.Asset{ID: "trashed", OwnerID: owner.UserID, OwnerEmail: owner.Email, DeletedAt: deleted()}, nil
	}
	return nil, errors.New("no rows")
}

type collections struct{ portaldomain.CollectionStore }

func (collections) Get(_ context.Context, id string) (*portaldomain.Collection, error) {
	switch id {
	case "a":
		return &portaldomain.Collection{ID: "a", OwnerID: owner.UserID, OwnerEmail: owner.Email}, nil
	case "trashed":
		return &portaldomain.Collection{ID: "trashed", OwnerID: owner.UserID, DeletedAt: deleted()}, nil
	}
	return nil, errors.New("no rows")
}

// shared lets ed change and vi read what is shared.
type shared struct{ portaldomain.ShareStore }

var given = []portaldomain.Share{
	{SharedWithUserID: editor.UserID, SharedWithEmail: editor.Email, Permission: portaldomain.PermissionEditor},
	{SharedWithUserID: viewer.UserID, SharedWithEmail: viewer.Email, Permission: portaldomain.PermissionViewer},
}

func (shared) ListByAsset(context.Context, string) ([]portaldomain.Share, error) { return given, nil }

func (shared) ListByCollection(context.Context, string) ([]portaldomain.Share, error) {
	return given, nil
}

func (shared) GetUserCollectionPermission(_ context.Context, _, userID, _ string) (portaldomain.SharePermission, error) {
	for _, s := range given {
		if s.SharedWithUserID == userID {
			return s.Permission, nil
		}
	}
	return "", nil
}

var shareColumns = []string{"email", "user", "persona", "mode", "via"}

func reader(t *testing.T) (Reader, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return Reader{DB: db, Members: func(_ context.Context, persona string) []string {
		return map[string][]string{"finance": {"Fay@example.com", "ed@example.com"}}[persona]
	}}, mock
}

func open(mock sqlmock.Sqlmock, closed ...string) {
	rows := sqlmock.NewRows([]string{"email"})
	for _, e := range closed {
		rows.AddRow(e)
	}
	mock.ExpectQuery("SELECT email FROM users WHERE no_access").WillReturnRows(rows)
}

func ask(t *testing.T, rd Reader, path string, user *access.User) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	Mount(rd, items{}, collections{})(mux, access.New(access.Config{
		Assets: items{}, Collections: collections{}, Shares: shared{portalnoop.NewShareStore()}, AdminRoles: []string{"admin"},
	}))
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/portal/"+path+"/who-can-open", http.NoBody)
	if user != nil {
		r = r.WithContext(access.ContextWithUser(r.Context(), user))
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

// The owner and an administrator are told who; somebody who can change it is
// told how many; a reader is told neither.
func TestWhoIsToldWhat(t *testing.T) {
	for _, kind := range []string{"assets", "collections"} {
		for _, tc := range []struct {
			user           *access.User
			named, counted bool
		}{{owner, true, true}, {admin, true, true}, {editor, false, true}, {viewer, false, false}} {
			t.Run(kind+" "+tc.user.Email, func(t *testing.T) {
				rd, mock := reader(t)
				mock.ExpectQuery("FROM portal_shares").WithArgs("a", tc.user.Email).WillReturnRows(sqlmock.NewRows(shareColumns).
					AddRow("ed@example.com", "u-ed", "", "restricted", "").AddRow("", "", "finance", "restricted", "").AddRow("", "", "", "public", ""))
				open(mock)
				w := ask(t, rd, kind+"/a", tc.user)
				require.Equal(t, http.StatusOK, w.Code, w.Body.String())
				var out Answer
				require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
				assert.Equal(t, tc.named, out.Named)
				assert.Equal(t, tc.counted, out.Counted)
				assert.True(t, out.Link)
				assert.False(t, out.Everyone)
				if !tc.counted {
					assert.Zero(t, out.Total)
				} else {
					assert.Equal(t, 3, out.Total)
				}
				if !tc.named {
					assert.NotContains(t, w.Body.String(), "example.com", "no address")
					assert.NotContains(t, w.Body.String(), "finance", "and no persona")
					return
				}
				assert.Equal(t, []Person{
					{Email: "ann@example.com", Why: []string{"Owner"}, Owner: true},
					{Email: "ed@example.com", Why: []string{"Shared with them", "Persona finance"}},
					{Email: "fay@example.com", Why: []string{"Persona finance"}},
				}, out.People)
				assert.Equal(t, []Persona{{Name: "finance", People: 2}}, out.Personas)
			})
		}
	}
}

// What the caller cannot open answers like what is not there, and nothing is
// read for it.
func TestWhatIsNotTheirsIsNotThere(t *testing.T) {
	for _, kind := range []string{"assets/", "collections/"} {
		rd, mock := reader(t)
		theirs, gone, trashed := ask(t, rd, kind+"a", nobody), ask(t, rd, kind+"gone", nobody), ask(t, rd, kind+"trashed", owner)
		for _, w := range []*httptest.ResponseRecorder{theirs, gone, trashed} {
			assert.Equal(t, http.StatusNotFound, w.Code)
			assert.Contains(t, w.Body.String(), "not found")
		}
		assert.Equal(t, http.StatusUnauthorized, ask(t, rd, kind+"a", nil).Code)
		assert.NoError(t, mock.ExpectationsWereMet())
	}
}

func TestAFailureSaysNothingOfIt(t *testing.T) {
	rd, mock := reader(t)
	mock.ExpectQuery("FROM portal_shares").WillReturnError(errors.New("relation secret"))
	w := ask(t, rd, "assets/a", owner)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.Contains(t, w.Body.String(), "who can open this could not be read; try again")
	assert.NotContains(t, w.Body.String(), "secret")

	mock.ExpectQuery("FROM portal_shares").WillReturnRows(sqlmock.NewRows(shareColumns))
	mock.ExpectQuery("no_access").WillReturnError(errors.New("down"))
	assert.Equal(t, http.StatusInternalServerError, ask(t, rd, "collections/a", owner).Code, "without it somebody without access could be named")
}

func TestOf(t *testing.T) {
	rd, mock := reader(t)
	open(mock, "gone@example.com")
	out, err := rd.Of(t.Context(), []Grant{
		{Email: "zoe@example.com", Why: "Shared with them"},
		{Email: " ZOE@example.com", Why: "Collection Monday pack"},
		{Email: "zoe@example.com", Why: "Shared with them"},
		{UserID: "sub-7", Why: "Shared with them"},
		{Email: "gone@example.com", Why: "Shared with them"},
		{Persona: "nobody-has-it", Why: "Persona nobody-has-it"},
		{Everyone: true},
		{Email: "ann@example.com", Owner: true, Why: "Owner"},
	}, true)
	require.NoError(t, err)
	assert.Equal(t, 3, out.Total, "one without access to the platform does not count")
	assert.Equal(t, []Person{
		{Email: "ann@example.com", Why: []string{"Owner"}, Owner: true},
		{Email: "sub-7", Why: []string{"Shared with them"}},
		{Email: "zoe@example.com", Why: []string{"Shared with them", "Collection Monday pack"}},
	}, out.People)
	assert.Equal(t, []Persona{{Name: "nobody-has-it"}}, out.Personas)
	assert.True(t, out.Everyone)
}

func TestAShareSaysWhereItComesFrom(t *testing.T) {
	rd, mock := reader(t)
	mock.ExpectQuery("FROM portal_shares").WillReturnRows(sqlmock.NewRows(shareColumns).
		AddRow("ed@example.com", "", "", "restricted", "Collection Monday pack").AddRow("", "", "", "authenticated", ""))
	open(mock)
	out, err := rd.Asset(t.Context(), "a", "ann@example.com", "ann@example.com", true)
	require.NoError(t, err)
	assert.True(t, out.Everyone)
	assert.False(t, out.Link)
	assert.Equal(t, []string{"Collection Monday pack"}, out.People[1].Why)
}

func file(t *testing.T, rd Reader, c resource.Claims, f *resource.Resource) (out Answer, code int) {
	t.Helper()
	w := httptest.NewRecorder()
	rd.WriteFile(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody), c, f)
	if w.Code == http.StatusOK {
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	}
	return out, w.Code
}

// A file is open to whom its library lets in, and to whom it is shared with.
func TestAFileIsOpenToItsLibrary(t *testing.T) {
	boss := resource.Claims{Sub: "u-ad", Email: "ad@example.com", IsAdmin: true}
	for name, tc := range map[string]struct {
		file   resource.Resource
		expect func(sqlmock.Sqlmock)
		people []Person
		all    bool
	}{
		"Global": {resource.Resource{Scope: resource.ScopeGlobal}, func(sqlmock.Sqlmock) {}, nil, true},
		"persona": {resource.Resource{Scope: resource.ScopePersona, ScopeID: "finance"}, func(sqlmock.Sqlmock) {}, []Person{
			{Email: "ed@example.com", Why: []string{"Persona finance", "Shared with them"}}, {Email: "fay@example.com", Why: []string{"Persona finance"}},
		}, false},
		"own": {resource.Resource{Scope: resource.ScopeUser, ScopeID: "u-ann"}, func(m sqlmock.Sqlmock) {
			m.ExpectQuery("identity_subjects").WithArgs("u-ann").WillReturnRows(sqlmock.NewRows([]string{"a"}).AddRow("ann@example.com"))
		}, []Person{{Email: "ann@example.com", Why: []string{"Owner"}, Owner: true}, {Email: "ed@example.com", Why: []string{"Shared with them"}}}, false},
		"project": {resource.Resource{Scope: resource.ScopeProject, ScopeID: "p1"}, func(m sqlmock.Sqlmock) {
			m.ExpectQuery("project_members").WithArgs("p1").WillReturnRows(sqlmock.NewRows([]string{"e", "p"}).AddRow("tom@example.com", "").AddRow("", "finance"))
		}, []Person{
			{Email: "ed@example.com", Why: []string{"Project team", "Shared with them"}},
			{Email: "fay@example.com", Why: []string{"Project team"}},
			{Email: "tom@example.com", Why: []string{"Project team"}},
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			rd, mock := reader(t)
			tc.expect(mock)
			rows := sqlmock.NewRows(shareColumns)
			if !tc.all {
				rows.AddRow("ed@example.com", "", "", "restricted", "")
			}
			mock.ExpectQuery("ps.resource_id").WillReturnRows(rows)
			open(mock)
			tc.file.ID = "f"
			out, code := file(t, rd, boss, &tc.file)
			require.Equal(t, http.StatusOK, code)
			assert.Equal(t, tc.all, out.Everyone)
			assert.ElementsMatch(t, tc.people, out.People)
		})
	}
}

func TestAFileNamesNobodyToAReader(t *testing.T) {
	rd, mock := reader(t)
	mock.ExpectQuery("ps.resource_id").WillReturnRows(sqlmock.NewRows(shareColumns))
	open(mock)
	out, code := file(t, rd, resource.Claims{Sub: "u-ed", Personas: []string{"finance"}}, &resource.Resource{ID: "f", Scope: resource.ScopePersona, ScopeID: "finance"})
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, Answer{People: []Person{}, Personas: []Persona{}}, out)
}

func TestALibraryThatCannotBeReadIsNotAnEmptyOne(t *testing.T) {
	boss := resource.Claims{Sub: "u-ad", IsAdmin: true}
	for name, tc := range map[string]struct {
		scope  resource.Scope
		expect func(sqlmock.Sqlmock)
	}{
		"own":  {resource.ScopeUser, func(m sqlmock.Sqlmock) { m.ExpectQuery("identity_subjects").WillReturnError(errors.New("down")) }},
		"team": {resource.ScopeProject, func(m sqlmock.Sqlmock) { m.ExpectQuery("project_members").WillReturnError(errors.New("down")) }},
		"half a team": {resource.ScopeProject, func(m sqlmock.Sqlmock) {
			m.ExpectQuery("project_members").WillReturnRows(sqlmock.NewRows([]string{"e", "p"}).AddRow("tom@example.com", "").RowError(0, errors.New("cut")))
		}},
	} {
		rd, mock := reader(t)
		tc.expect(mock)
		_, code := file(t, rd, boss, &resource.Resource{ID: "f", Scope: tc.scope, ScopeID: "x"})
		assert.Equal(t, http.StatusInternalServerError, code, name)
	}
}
