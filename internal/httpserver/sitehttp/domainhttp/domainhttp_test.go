package domainhttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/whotest"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitedomain"
	"github.com/txn2/mcp-data-platform/internal/site/siterequests"
	"github.com/txn2/mcp-data-platform/internal/site/sitestore"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
	"github.com/txn2/mcp-data-platform/internal/site/sitewire"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

const www = "www.example.org"

type names struct{}

func (names) Names(context.Context, []string) (map[string]string, error) {
	return map[string]string{}, nil
}

type noRequests struct{}

func (noRequests) List(context.Context, approval.Filter) ([]approval.Request, error) { return nil, nil }

// world is the shop with its routes. What the runtime reads from the database
// is the domains of the shop's own store.
type world struct {
	*sitetest.World
	mock sqlmock.Sqlmock
	d    Deps
}

func newWorld(t *testing.T) *world {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	mock.MatchExpectationsInOrder(false)
	w := &world{World: sitetest.New(), mock: mock}
	w.d = Deps{
		Sites: w.Service, Who: whotest.Who, Fail: sitetest.Fail, Requests: &siterequests.Service{Approvals: noRequests{}, Domains: w.Store, DB: db, Ops: w.Ops},
		Runtime: &sitewire.Runtime{Store: sitestore.New(db), Live: w.Service.Live, People: names{}},
		Domains: &sitedomain.Service{
			Ops: w.Ops, Rows: w.Store, Target: func() string { return "edge.example.net" }, Addresses: func() []string { return nil },
			Keep: func(context.Context, undo.Step) (*undo.Ticket, error) { return &undo.Ticket{ID: "undo_1"}, nil },
		},
	}
	Register(w.Mux, w.d)
	RegisterAdmin(w.Mux, func(h http.Handler) http.Handler { return h }, Admin{Deps: w.d, Author: func(*http.Request) string { return sitetest.Ada.Email }})
	return w
}

// stored has the database answer the shop's domains once.
func (w *world) stored() {
	rows := sqlmock.NewRows([]string{"hostname", "site_id", "site", "environment", "application_id", "application", "created_by", "created_at", "public", "changed", "primary", "mode", "redirects_to", "primary_public"})
	for _, d := range w.Store.DomainList {
		rows.AddRow(d.Hostname, d.SiteID, sitetest.Shop, d.Environment, "", "", d.CreatedBy, time.Now(), d.Public, time.Now(), d.Primary, d.Mode, d.RedirectsTo, false)
	}
	w.mock.ExpectQuery("d.hostname").WillReturnRows(rows)
}

func (w *world) admin(t *testing.T, method, path, body string) (status int, answer string) {
	t.Helper()
	rec := httptest.NewRecorder()
	w.Mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, adminBase+path, strings.NewReader(body)))
	return rec.Code, rec.Body.String()
}

func TestDomains(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	assert.Empty(t, w.Refuses(ctx, "GET /domains/check", "POST /domains/add", "POST /domains/a.example.org/change", "POST /domains/a.example.org/move", "POST /domains/a.example.org/remove"))
	do := func(method, path string, body any) (int, string) {
		return w.Do(ctx, sitetest.Jane, method, "/domains"+path, body)
	}

	_, body := do(http.MethodGet, "/check?hostname=https://WWW.example.org/a", nil)
	assert.Contains(t, body, `"available":true`)
	assert.Contains(t, body, `"edge.example.net"`)
	status, body := do(http.MethodPost, "/add", AddBody{Hostname: www, Environment: site.EnvProd})
	require.Equal(t, http.StatusCreated, status, body)
	assert.Contains(t, body, `"undo_1"`)
	_, body = do(http.MethodGet, "/check?hostname="+www, nil)
	assert.Contains(t, body, `"available":false`)
	_, body = do(http.MethodGet, "/check?hostname=", nil)
	assert.Contains(t, body, `"reason"`)

	list := func(by sitesvc.Actor) (out List) {
		w.stored()
		w.mock.ExpectQuery("FROM site_deployments").WillReturnRows(sqlmock.NewRows([]string{"environment", "max"}))
		w.mock.ExpectQuery("FROM site_requests_hidden").WillReturnRows(sqlmock.NewRows([]string{"request_id"}))
		status, body := w.Do(ctx, by, http.MethodGet, "/domains/list", nil)
		require.Equal(t, http.StatusOK, status, body)
		require.NoError(t, json.Unmarshal([]byte(body), &out))
		return out
	}
	got := list(sitetest.Jane)
	assert.True(t, got.RecordKnown)
	assert.Equal(t, sitedomain.StateUnchecked, got.Items[0].State.Kind)
	assert.Len(t, got.Items[0].Records, 1)

	for path, in := range map[string]any{"/change": ChangeBody{Mode: site.DomainServe}, "/move": MoveBody{Environment: sitetest.Stage}} {
		w.stored()
		status, body = do(http.MethodPost, "/"+www+path, in)
		assert.Equal(t, http.StatusOK, status, body)
	}
	assert.Empty(t, list(sitetest.Vi).Items, "a domain of an environment they cannot open")
	for _, path := range []string{"/change", "/move"} {
		w.stored()
		status, _ = do(http.MethodPost, "/"+www+path, "{")
		assert.Equal(t, http.StatusBadRequest, status)
	}
	w.stored()
	status, _ = do(http.MethodPost, "/"+www+"/change", ChangeBody{Reason: strings.Repeat("é", maxReason+1)})
	assert.Equal(t, http.StatusUnprocessableEntity, status)
	w.stored()
	status, _ = do(http.MethodPost, "/"+www+"/remove", nil)
	assert.Equal(t, http.StatusOK, status)
	assert.Empty(t, w.Store.DomainList)

	w.Store.DomainList = []site.Domain{{Hostname: www, SiteID: "site_b", Environment: "prod"}}
	w.stored()
	status, _ = do(http.MethodPost, "/"+www+"/remove", nil)
	assert.Equal(t, http.StatusNotFound, status, "the domain of another site")
	w.stored()
	status, _ = do(http.MethodPost, "/add", AddBody{Hostname: www, Environment: "prod"})
	assert.Equal(t, http.StatusConflict, status)
}

func TestAdmin(t *testing.T) {
	w := newWorld(t)
	status, body := w.admin(t, http.MethodPost, "/add", `{"hostname":"www.example.org","site":"shop","environment":"prod"}`)
	require.Equal(t, http.StatusCreated, status, body)
	_, body = w.admin(t, http.MethodGet, "/check?hostname="+www, "")
	assert.Contains(t, body, "shop")
	for query, want := range map[string]string{"": www, "?view=addresses": `"items":[]`} {
		w.stored()
		w.mock.ExpectQuery("FROM sites").WillReturnRows(sqlmock.NewRows([]string{"id"}))
		status, body = w.admin(t, http.MethodGet, "/list"+query, "")
		require.Equal(t, http.StatusOK, status, body)
		assert.Contains(t, body, want)
		assert.Contains(t, body, `"need_attention":1`)
	}
	w.stored()
	status, _ = w.admin(t, http.MethodPost, "/"+www+"/connect", "")
	assert.Equal(t, http.StatusNotFound, status, "no routing script is chosen")
	status, _ = w.admin(t, http.MethodPost, "/"+www+"/remove", "")
	assert.Equal(t, http.StatusOK, status)
	for path, want := range map[string]int{"/www.example.org/remove": http.StatusNotFound, "/add": http.StatusBadRequest, "/a.example.org/check": http.StatusInternalServerError, "/a.example.org/connect": http.StatusInternalServerError} {
		status, _ = w.admin(t, http.MethodPost, path, "{")
		assert.Equal(t, want, status, path)
	}
	for _, path := range []string{"/list?sort=none", "/list"} {
		status, _ = w.admin(t, http.MethodGet, path, "")
		assert.GreaterOrEqual(t, status, 400, path)
	}
}

func TestRestore(t *testing.T) {
	w := newWorld(t)
	in := false
	back := As(func(ctx context.Context) (context.Context, sitesvc.Actor, bool) { return ctx, sitetest.Jane, in }, w.d.Domains.Restore)
	assert.ErrorIs(t, back(t.Context(), "", sitetest.ShopID, json.RawMessage(`{}`)), undo.ErrNotAllowed)
	in = true
	assert.NoError(t, back(t.Context(), "", sitetest.ShopID, json.RawMessage(`{}`)))
}
