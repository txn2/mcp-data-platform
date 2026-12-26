package sitereleases

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
)

var sweep = time.Date(2026, 12, 25, 3, 0, 0, 0, time.UTC)

// world is a shop with four releases: 4 in dev, 2 in prod, 3 not kept, and
// the files of 1 deleted.
type world struct {
	*sitetest.World
	s    *Service
	mock sqlmock.Sqlmock
}

func (w *world) KeptBy(context.Context, string) (map[int][]string, error) {
	return map[int][]string{4: {"dev"}, 2: {"prod"}}, w.Store.Err
}

// store is the shop's store with what environments keep.
type store struct {
	*sitetest.Store
	w *world
}

func (s store) KeptBy(ctx context.Context, id string) (map[int][]string, error) {
	return s.w.KeptBy(ctx, id)
}

func newWorld(t *testing.T) *world {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	mock.MatchExpectationsInOrder(false)
	w := &world{World: sitetest.New(), mock: mock}
	w.s = &Service{
		DB: db, Store: store{w.Store, w}, NextSweep: func(context.Context) (time.Time, error) { return sweep, nil },
		Default: func(context.Context, *site.Site, *site.Environment) (int, error) { return 3, nil },
		Names: func(context.Context, []string) (map[string]string, error) {
			return map[string]string{sitetest.Jane.Email: "Jane Doe"}, nil
		},
	}
	ctx := t.Context()
	for i, files := range []map[string]string{
		{"index.html": "1", "old.html": "old"}, {"index.html": "2", "old.html": "old", "_redirects": "/a /b 301\n"}, {"index.html": "3"}, {"index.html": "4", "new.css": "p{}"},
	} {
		require.Equal(t, i+1, w.Publish(ctx, []string{"One", "Two", "Three", "Four"}[i], files))
	}
	shop := w.Store.Sites[sitetest.ShopID]
	shop.Environment(site.EnvProd).Release, shop.Environment(site.EnvDev).Keep = 2, 50
	rels := w.Store.Rels[sitetest.ShopID]
	rels[3].Pruned, rels[3].PrunedAt = true, &sweep
	rels[0].Source = "crawl https://www.example.com"
	return w
}

// reads has the database answer what one list needs.
func (w *world) reads() {
	w.mock.ExpectQuery("SELECT to_release, environment").WillReturnRows(sqlmock.NewRows([]string{"to_release", "environment", "bool_or", "last"}).
		AddRow(1, "dev", false, 1).AddRow(2, "dev", true, 2).AddRow(2, "prod", false, 3).AddRow(3, "dev", false, 4).AddRow(4, "dev", false, 5))
	w.mock.ExpectQuery("array_agg").WillReturnRows(sqlmock.NewRows([]string{"release_number", "array_agg"}).AddRow(2, "{prod,dev}"))
}

func numbers(list []Release) []int {
	out := make([]int, 0, len(list))
	for _, r := range list {
		out = append(out, r.Number)
	}
	return out
}

func TestList(t *testing.T) {
	w := newWorld(t)
	all := func(who Reader, req listquery.Request) *List {
		w.reads()
		if req.Query != "" {
			w.mock.ExpectQuery("strpos").WillReturnRows(sqlmock.NewRows([]string{"number", "min"}))
		}
		req.Page, req.PerPage = 1, 50
		got, err := w.s.List(t.Context(), w.Site(), who, req)
		require.NoError(t, err)
		return got
	}
	manages := Reader{Manage: true}
	got := all(manages, listquery.Request{})
	assert.Equal(t, []int{4, 3, 2, 1}, numbers(got.Items))
	assert.Equal(t, []int{4, 2}, numbers(got.Online))
	assert.Equal(t, &Origin{Kind: "website", Name: "https://www.example.com"}, got.Items[0].Origin)
	assert.Equal(t, &Leaving{At: sweep, Environment: "dev", Keeps: 50}, got.Items[1].Leaving)
	assert.True(t, got.Items[2].ByAgent)
	assert.Equal(t, []string{"prod", "dev"}, got.Items[2].Pictures)
	assert.Nil(t, got.Items[3].Leaving, "its files are gone already")

	view := all(Reader{Open: []string{"prod"}}, listquery.Request{})
	assert.Equal(t, []int{2}, numbers(view.Online))
	assert.Nil(t, view.Items[0].Origin)
	assert.Empty(t, view.Items[0].KeptBy)
	assert.Equal(t, &Leaving{At: sweep}, view.Items[1].Leaving)
	assert.Equal(t, []string{"prod"}, view.Items[2].Pictures)

	for name, want := range map[string][]int{"kept": {4, 2}, "leaving": {3}, "deleted": {1}} {
		assert.Equal(t, want, numbers(all(manages, listquery.Request{Filters: map[string][]string{"state": {name}}}).Items))
	}
	assert.Equal(t, []int{2}, numbers(all(manages, listquery.Request{Query: "release 2"}).Items))
	assert.Equal(t, []int{4, 3, 2, 1}, numbers(all(manages, listquery.Request{Query: "jane doe"}).Items))
	assert.Contains(t, Fields().Filters, "person")
}

func TestList_FileNamesAreSearchedForManagers(t *testing.T) {
	w := newWorld(t)
	ask := func(who Reader) (*List, error) {
		w.reads()
		return w.s.List(t.Context(), w.Site(), who, listquery.Request{Query: "Unlinked.html", Page: 1, PerPage: 50})
	}
	files := func() *sqlmock.ExpectedQuery {
		return w.mock.ExpectQuery("MIN\\(f.path\\)").WithArgs(sitetest.ShopID, "Unlinked.html")
	}
	columns := []string{"number", "min"}
	files().WillReturnRows(sqlmock.NewRows(columns).AddRow(3, "a/unlinked.html"))
	got, err := ask(Reader{Manage: true})
	require.NoError(t, err)
	assert.Equal(t, []int{3}, numbers(got.Items))
	assert.Equal(t, "a/unlinked.html", got.Items[0].Match)
	got, err = ask(Reader{Open: []string{"prod"}})
	require.NoError(t, err)
	assert.Empty(t, got.Items)

	boom := errors.New("boom")
	files().WillReturnError(boom)
	_, err = ask(Reader{Manage: true})
	assert.ErrorIs(t, err, boom)
	files().WillReturnRows(sqlmock.NewRows(columns).AddRow("x", "a"))
	_, err = ask(Reader{Manage: true})
	assert.ErrorContains(t, err, "searching the files")
	files().WillReturnRows(sqlmock.NewRows(columns).AddRow(3, "a").RowError(0, boom))
	_, err = ask(Reader{Manage: true})
	assert.ErrorIs(t, err, boom)
}

func TestOne(t *testing.T) {
	w := newWorld(t)
	w.reads()
	one, err := w.s.One(t.Context(), w.Site(), Reader{Manage: true}, 3, listquery.Request{})
	require.NoError(t, err)
	assert.Equal(t, listquery.Place{Previous: "4", Next: "2", Position: 2, Total: 4}, one.Place)
	w.reads()
	_, err = w.s.One(t.Context(), w.Site(), Reader{}, 9, listquery.Request{})
	assert.ErrorIs(t, err, site.ErrNoRelease)
}

func TestEarlier(t *testing.T) {
	w := newWorld(t)
	env := w.Site().Environment(site.EnvDev)
	served := func(numbers ...int) {
		rows := sqlmock.NewRows([]string{"to_release", "max", "last"})
		for _, n := range numbers {
			rows.AddRow(n, sweep, n)
		}
		w.mock.ExpectQuery("SELECT to_release, MAX").WillReturnRows(rows)
	}
	w.reads()
	served(4, 3, 2, 1)
	got, err := w.s.Earlier(t.Context(), w.Site(), env, 0, 1)
	require.NoError(t, err)
	assert.Equal(t, 2, got.Total)
	assert.Equal(t, 1, got.Deleted)
	require.Len(t, got.Items, 1)
	assert.True(t, got.Items[0].Default)
	assert.Equal(t, 2, got.Items[0].FilesBack, "index.html and new.css")
	w.reads()
	served(4)
	got, err = w.s.Earlier(t.Context(), w.Site(), env, 0, 10)
	require.NoError(t, err)
	assert.Empty(t, got.Items)
}

func TestChangesFilesAndRedirects(t *testing.T) {
	w := newWorld(t)
	ctx, page := t.Context(), listquery.Request{Page: 1, PerPage: 50}
	got, err := w.s.Changes(ctx, w.Site(), 2, 4, page)
	require.NoError(t, err)
	assert.Equal(t, 1, got.RedirectsRemoved)
	assert.Equal(t, []string{"index.html changed", "new.css added", "old.html deleted"}, []string{
		got.Items[0].Path + " " + got.Items[0].Change, got.Items[1].Path + " " + got.Items[1].Change, got.Items[2].Path + " " + got.Items[2].Change,
	})
	got, err = w.s.Changes(ctx, w.Site(), 0, 2, page)
	require.NoError(t, err)
	assert.Equal(t, 1, got.RedirectsAdded)
	_, err = w.s.Changes(ctx, w.Site(), 1, 2, page)
	refused, ok := errors.AsType[*sitesvc.RefusedError](err)
	require.True(t, ok)
	assert.Contains(t, refused.Msg, "Release 1 cannot be compared because its files have been deleted")
	files, err := w.s.Files(ctx, w.Site(), 2, page)
	require.NoError(t, err)
	assert.Equal(t, 2, files.Total)
	_, err = w.s.Files(ctx, w.Site(), 9, page)
	assert.ErrorIs(t, err, site.ErrNoRelease)
	redirects, err := w.s.Redirects(ctx, w.Site(), 2, page)
	require.NoError(t, err)
	assert.Equal(t, "/a", redirects.Items[0].From)
	for words, want := range map[string]int{redirects.Items[0].From: 1, redirects.Items[0].To: 1, "nowhere": 0} {
		found, err := w.s.Redirects(ctx, w.Site(), 2, listquery.Request{Query: words, Page: 1, PerPage: 50})
		require.NoError(t, err)
		assert.Len(t, found.Items, want, "a search for %s", words)
	}
	_, err = w.s.Redirects(ctx, w.Site(), 9, page)
	assert.ErrorIs(t, err, site.ErrNoRelease)
	assert.Contains(t, ChangeFields().Filters, "change")
	assert.Contains(t, FileFields().Sorts, "size")
	assert.Empty(t, RedirectFields().Sorts)
}

func TestGone(t *testing.T) {
	w := newWorld(t)
	rows := sqlmock.NewRows([]string{"release_id", "there"})
	for _, r := range w.Store.Rels[sitetest.ShopID] {
		if r.Number == 2 || r.Number == 3 {
			rows.AddRow(r.ID, r.Number == 2)
		}
	}
	w.mock.ExpectQuery("SELECT f.release_id").WillReturnRows(rows)
	got, err := w.s.Gone(t.Context(), w.Site(), 4, "old.html")
	require.NoError(t, err)
	assert.Equal(t, 2, got.LastIn)
	assert.Equal(t, 3, got.DeletedIn)
	assert.Equal(t, sitetest.Jane.Email, got.DeletedBy)
}

func TestPictureKeyAndOrigin(t *testing.T) {
	w := newWorld(t)
	for answer, want := range map[string]string{"{}": "", "{tiles/a}": "tiles/a"} {
		w.mock.ExpectQuery("SELECT ARRAY").WillReturnRows(sqlmock.NewRows([]string{"array"}).AddRow(answer))
		key, err := w.s.PictureKey(t.Context(), sitetest.ShopID, 2, "dev")
		require.NoError(t, err)
		assert.Equal(t, want, key)
	}
	assert.Equal(t, &Origin{Kind: "branch", Name: "finder", Release: 3}, originOf("branch finder release 3"))
	assert.Equal(t, &Origin{Kind: "site", Name: "other"}, originOf("copy from other"))
	assert.Nil(t, originOf("copy"))
}

func TestService_WhatCannotBeRead(t *testing.T) {
	w := newWorld(t)
	ctx, env := t.Context(), w.Site().Environment("dev")
	_, err := w.s.List(ctx, w.Site(), Reader{}, listquery.Request{})
	assert.Error(t, err, "the database answers nothing")
	_, err = w.s.One(ctx, w.Site(), Reader{}, 1, listquery.Request{})
	assert.Error(t, err)
	_, err = w.s.Earlier(ctx, w.Site(), env, 0, 1)
	assert.Error(t, err)
	_, err = w.s.Gone(ctx, w.Site(), 1, "a")
	assert.Error(t, err)
	_, err = w.s.PictureKey(ctx, "s", 1, "dev")
	assert.Error(t, err)
}
