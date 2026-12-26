package itemuses

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/portalnoop"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
)

var (
	ann = &access.User{UserID: "u-ann", Email: "ann@example.com"}
	bob = &access.User{UserID: "u-bob", Email: "bob@example.com"}
)

type assets struct{ portaldomain.AssetStore }

func (assets) Get(_ context.Context, id string) (*portaldomain.Asset, error) {
	at := time.Now()
	switch id {
	case "a":
		return &portaldomain.Asset{ID: "a", OwnerID: ann.UserID, OwnerEmail: ann.Email}, nil
	case "trashed":
		return &portaldomain.Asset{ID: "trashed", OwnerID: ann.UserID, OwnerEmail: ann.Email, DeletedAt: &at}, nil
	}
	return nil, errors.New("no rows")
}

// reads says what the reader can open: the items whose ids are in names, and
// the project p1. The two are the whole process's, so no test here runs beside
// another.
func reads(t *testing.T, names map[string]string, err error) {
	t.Helper()
	t.Cleanup(func() { linkfilter.InstallItems(nil); linkfilter.InstallRows(nil) })
	linkfilter.InstallItems(func(_ context.Context, kind string, ids []string) (map[string]project.Item, error) {
		out := map[string]project.Item{}
		for id, name := range names {
			if slices.Contains(ids, id) {
				out[id] = project.Item{Kind: kind, ID: id, Name: name, Path: "/portal/" + kind + "/" + id}
			}
		}
		return out, err
	})
	linkfilter.InstallRows(func(_ context.Context, _ string, ids []string) (map[string]linkfilter.Row, error) {
		return map[string]linkfilter.Row{ids[0]: {Projects: []project.Ref{{ID: "p1", Name: "Harbor Street"}, {ID: "p9", Name: "Since then"}}}}, err
	})
}

func ask(t *testing.T, expect func(sqlmock.Sqlmock), id string, user *access.User) *httptest.ResponseRecorder {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	mock.MatchExpectationsInOrder(false)
	expect(mock)
	mux := http.NewServeMux()
	Mount(db, assets{})(mux, access.New(access.Config{Assets: assets{}, Shares: portalnoop.NewShareStore()}))
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/portal/assets/"+id+"/uses", http.NoBody)
	if user != nil {
		r = r.WithContext(access.ContextWithUser(r.Context(), user))
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

const (
	usesOf = "FROM portal_collection_items" // what uses the asset
	usedIn = "portal_asset_sources"         // what it uses
)

func found(pairs ...string) *sqlmock.Rows {
	rows := sqlmock.NewRows([]string{"kind", "id"})
	for pair := range slices.Chunk(pairs, 2) {
		rows.AddRow(pair[0], pair[1])
	}
	return rows
}

// A reader is told the name of what they can open, and of the rest how many.
func TestUsesNameOnlyWhatTheReaderOpens(t *testing.T) {
	reads(t, map[string]string{"c2": "beta", "c1": "Alpha", "x1": "", "r1": "Prices"}, nil)
	w := ask(t, func(m sqlmock.Sqlmock) {
		m.ExpectQuery(usesOf).WithArgs("a").WillReturnRows(found(
			"prompt", "secret-prompt", "collection", "c2", "collection", "c1", "collection", "secret-coll", "asset", "x1", "project", "p1", "project", "secret-project"))
		m.ExpectQuery(usedIn).WithArgs("a").WillReturnRows(found("resource", "r1"))
	}, "a", ann)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var got Answer
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, List{Total: 7, Hidden: 3, Data: []Item{
		{Kind: "asset", ID: "x1", Name: "x1", Href: "/portal/asset/x1"},
		{Kind: "collection", ID: "c1", Name: "Alpha", Href: "/portal/collection/c1"},
		{Kind: "collection", ID: "c2", Name: "beta", Href: "/portal/collection/c2"},
		{Kind: "project", ID: "p1", Name: "Harbor Street", Href: "/portal/projects/p1"},
	}}, got.UsedBy)
	assert.NotContains(t, w.Body.String(), "secret")
	require.NotNil(t, got.Uses)
	assert.Equal(t, 1, got.Uses.Total)
	assert.Equal(t, "Prices", got.Uses.Data[0].Name)
}

func TestUsesRefusals(t *testing.T) {
	none := func(sqlmock.Sqlmock) {}
	assert.Equal(t, http.StatusUnauthorized, ask(t, none, "a", nil).Code)
	for name, w := range map[string]*httptest.ResponseRecorder{
		"somebody else's": ask(t, none, "a", bob), "not there": ask(t, none, "gone", ann), "in Trash": ask(t, none, "trashed", ann),
	} {
		assert.Equal(t, http.StatusNotFound, w.Code, name)
		assert.Contains(t, w.Body.String(), "not found", name)
	}
	w := ask(t, func(m sqlmock.Sqlmock) {
		m.ExpectQuery(usesOf).WillReturnError(errors.New("secret"))
		m.ExpectQuery(usedIn).WillReturnRows(found())
	}, "a", ann)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.Contains(t, w.Body.String(), "the usage of this item could not be loaded; try again")
	assert.NotContains(t, w.Body.String(), "secret")
}

func TestOfFile(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	reads(t, map[string]string{"s1": "Nightly"}, nil)
	mock.ExpectQuery("script_resource_pins").WithArgs("f").WillReturnRows(found("automation", "s1", "site", "shop"))
	got, err := OfFile(t.Context(), db, "f")
	require.NoError(t, err)
	assert.Nil(t, got.Uses, "a file uses nothing")
	assert.Equal(t, 1, got.UsedBy.Hidden)
	require.Len(t, got.UsedBy.Data, 1)
	assert.Equal(t, "Nightly", got.UsedBy.Data[0].Name)

	mock.ExpectQuery("script_resource_pins").WillReturnRows(found())
	got, err = OfFile(t.Context(), db, "f")
	require.NoError(t, err)
	assert.Equal(t, List{Data: []Item{}}, got.UsedBy)
}

// What cannot be read is not counted as hidden: the reader is told to try again.
func TestAFailureIsNotAHiddenItem(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	reads(t, nil, errors.New("down"))
	for _, kind := range []string{"prompt", "project"} {
		mock.ExpectQuery("script_resource_pins").WillReturnRows(found(kind, "x"))
		_, err = OfFile(t.Context(), db, "f")
		assert.ErrorContains(t, err, "down", kind)
	}
	mock.ExpectQuery("script_resource_pins").WillReturnRows(found("prompt", "x").RowError(0, errors.New("cut")))
	_, err = OfFile(t.Context(), db, "f")
	assert.ErrorContains(t, err, "cut")
}

func TestCountUsers(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	mock.MatchExpectationsInOrder(false)
	// a and b link each other and go together; the collection holds both.
	mock.ExpectQuery(usesOf).WithArgs("a").WillReturnRows(found("asset", "b", "collection", "c"))
	mock.ExpectQuery(usesOf).WithArgs("b").WillReturnRows(found("asset", "a", "asset", "other", "collection", "c", "prompt", "a"))
	n, err := CountUsers(t.Context(), db, []string{"a", "b"})
	require.NoError(t, err)
	assert.Equal(t, 3, n, "the collection, the other asset and the prompt, whose id is an asset's too")

	mock.ExpectQuery(usesOf).WillReturnError(errors.New("down"))
	_, err = CountUsers(t.Context(), db, []string{"a"})
	assert.Error(t, err)
}
