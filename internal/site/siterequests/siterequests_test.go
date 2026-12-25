package siterequests

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siteenv"
	"github.com/txn2/mcp-data-platform/internal/site/sitestatus"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
)

const www = "www.example.org"

// world is the shop and the requests about it.
type world struct {
	*sitetest.World
	s     *Service
	mock  sqlmock.Sqlmock
	queue []approval.Request
	// moved and hidden are what the database answers.
	moved  map[string]time.Time
	hidden []string
}

func (w *world) List(context.Context, approval.Filter) ([]approval.Request, error) {
	return w.queue, nil
}

func newWorld(t *testing.T) *world {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	mock.MatchExpectationsInOrder(false)
	w := &world{World: sitetest.New(), mock: mock, moved: map[string]time.Time{}}
	w.s = &Service{Approvals: w, Domains: w.Store, DB: db, Ops: w.Ops}
	return w
}

// reads has the database answer one list.
func (w *world) reads() {
	moved := sqlmock.NewRows([]string{"environment", "max"})
	for env, at := range w.moved {
		moved.AddRow(env, at)
	}
	hidden := sqlmock.NewRows([]string{"request_id"})
	for _, id := range w.hidden {
		hidden.AddRow(id)
	}
	w.mock.ExpectQuery("FROM site_deployments").WillReturnRows(moved)
	w.mock.ExpectQuery("FROM site_requests_hidden").WillReturnRows(hidden)
}

func (w *world) open(t *testing.T) []Request {
	t.Helper()
	w.reads()
	list, err := w.s.Open(t.Context(), w.Site(), sitetest.Jane.Email)
	require.NoError(t, err)
	return list
}

func (w *world) carry(t *testing.T, by sitesvc.Actor, id string) error {
	t.Helper()
	w.reads()
	_, err := w.s.CarryOut(t.Context(), by, sitetest.Shop, id)
	return err
}

func request(id, purpose, target, stamp, status string) approval.Request {
	at := time.Now().Add(-time.Hour)
	r := approval.Request{ID: id, Purpose: purpose, Target: target, SourceSHA256: stamp, Status: status, CreatedAt: at}
	if status != approval.StatusPending {
		r.DecidedAt = &at
	}
	return r
}

func redirectStamp(to string) string {
	return sitestatus.Stamp(site.EnvironmentStatus{RedirectTo: to, KeepPath: true})
}

func TestOpen(t *testing.T) {
	w := newWorld(t)
	redirect := redirectStamp("https://sale.example.com:8443/a")
	newer, older := request("new", approval.PurposeSiteRedirect, "prod", redirect, approval.StatusPending), request("old", approval.PurposeSiteRedirect, "prod", redirect, approval.StatusApproved)
	older.CreatedAt = older.CreatedAt.Add(-time.Hour)
	long := time.Now().AddDate(0, -2, 0)
	stale := request("stale", approval.PurposeSiteRedirect, "stage", redirect, approval.StatusDenied)
	stale.DecidedAt = &long
	w.queue = []approval.Request{
		older, newer, stale, request("gone", approval.PurposeSitePromote, "removed", "", approval.StatusPending),
		request("no-domain", approval.PurposeSitePublic, www, "", approval.StatusPending), request("script", "script", "prod", "", approval.StatusPending),
		request("withdrawn", approval.PurposeSiteApplication, "prod", "", "withdrawn"),
	}
	list := w.open(t)
	require.Len(t, list, 1)
	assert.Equal(t, "new", list[0].ID)
	assert.Equal(t, "https://sale.example.com:8443/a", list[0].RedirectTo)
	assert.True(t, list[0].KeepPath)

	w.queue = []approval.Request{request("denied", approval.PurposeSiteRedirect, "prod", redirect, approval.StatusDenied)}
	require.Len(t, w.open(t), 1)
	w.hidden = []string{"denied"}
	assert.Empty(t, w.open(t))
}

func TestCarryOut(t *testing.T) {
	w := newWorld(t)
	w.Queue.Approved = true
	st := w.Store.Sites[sitetest.ShopID]
	redirect := request("r", approval.PurposeSiteRedirect, "prod", redirectStamp("https://sale.example.com"), approval.StatusApproved)
	w.queue = []approval.Request{redirect}
	_, err := w.s.CarryOut(t.Context(), sitetest.Vi, sitetest.Shop, "r")
	assert.ErrorIs(t, err, site.ErrNotAllowed)
	assert.ErrorIs(t, w.carry(t, sitetest.Jane, "none"), errNothingToDo)
	require.NoError(t, w.carry(t, sitetest.Jane, "r"))
	assert.Equal(t, site.StatusRedirect, st.Environment("prod").Status)
	w.moved["prod"] = time.Now()
	assert.ErrorIs(t, w.carry(t, sitetest.Jane, "r"), errNothingToDo, "it was carried out")

	w.Store.DomainList = []site.Domain{{Hostname: www, SiteID: sitetest.ShopID, Environment: sitetest.Stage}}
	w.queue = []approval.Request{request("p", approval.PurposeSitePublic, www, w.Store.DomainList[0].PublicStamp(), approval.StatusApproved)}
	assert.Equal(t, sitetest.Stage, w.open(t)[0].Environment)
	require.NoError(t, w.carry(t, sitetest.Jane, "p"))
	assert.True(t, w.Store.DomainList[0].Public)

	st.Environment("dev").Release = 3
	promote := request("m", approval.PurposeSitePromote, sitetest.Stage, "", approval.StatusApproved)
	promote.Version = 3
	w.queue = []approval.Request{promote}
	require.Len(t, w.open(t), 1)
	assert.Error(t, w.carry(t, sitetest.Jane, "m"), "there is no release 3")
	st.Environment("dev").Release = 4
	assert.Empty(t, w.open(t), "dev has another release by now")

	w.queue = []approval.Request{request("a", approval.PurposeSiteApplication, "prod", "", approval.StatusApproved)}
	require.Len(t, w.open(t), 1)
	assert.Error(t, w.carry(t, sitetest.Jane, "a"), "no application is part of the site")
	undecided := w.queue[0]
	undecided.DecidedAt = nil
	w.queue[0] = undecided
	assert.Empty(t, w.open(t))
}

func TestCarryOut_AFolderIsReadBackFromWhatWasAsked(t *testing.T) {
	w := newWorld(t)
	w.Queue.Approved = true
	st := w.Store.Sites[sitetest.ShopID]
	st.Media = []site.Mount{{Prefix: "/news/", Scope: "global", Folder: "news"}}
	said := "/news/ from global:news to persona/editors:approved as pages"
	ask := func(text string) {
		r := request("f", approval.PurposeSiteFolder, "prod", siteenv.FoldersStamp(st.Environment("prod").FoldersChangedAt, []string{text}), approval.StatusApproved)
		r.Rendering = text
		w.queue = []approval.Request{r}
	}
	ask(said)
	require.NoError(t, w.carry(t, sitetest.Jane, "f"))
	own := st.Environment("prod").Media
	require.Len(t, own, 1)
	assert.Equal(t, "persona/editors:approved", own[0].Library())
	assert.True(t, own[0].Content)
	ask("something else")
	assert.ErrorIs(t, w.carry(t, sitetest.Jane, "f"), errNothingToDo)
}

func TestHide(t *testing.T) {
	w := newWorld(t)
	w.queue = []approval.Request{request("denied", approval.PurposeSiteRedirect, "prod", "", approval.StatusDenied), request("open", approval.PurposeSiteRedirect, "stage", "", approval.StatusPending)}
	hide := func(id string, on bool) error {
		w.reads()
		return w.s.Hide(t.Context(), w.Site(), "Jane@example.com", id, on)
	}
	assert.ErrorContains(t, hide("open", true), "Only a declined request can be hidden.")
	w.mock.ExpectExec("INSERT INTO site_requests_hidden").WithArgs(sitetest.ShopID, "jane@example.com", "denied").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, hide("denied", true))
	w.mock.ExpectExec("DELETE FROM site_requests_hidden").WillReturnError(errors.New("down"))
	assert.Error(t, hide("denied", false))
}

func TestOpen_WhatCannotBeRead(t *testing.T) {
	w := newWorld(t)
	w.mock.ExpectQuery("FROM site_deployments").WillReturnError(errors.New("down"))
	w.mock.ExpectQuery("FROM site_requests_hidden").WillReturnRows(sqlmock.NewRows([]string{"request_id"}))
	_, err := w.s.Open(t.Context(), w.Site(), "")
	assert.Error(t, err)
}
