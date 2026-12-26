package apiknowledgeapi

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/apiknowledge"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
)

const secretKey = "k3y-SEKRET/value+1"

var (
	errDown   = errors.New("db down")
	storedURL = "https://kb.example/vl.zip?key=" + url.QueryEscape(secretKey)
)

type fakeKnowledge struct {
	src     *apiknowledge.Source
	put     []apiknowledge.Settings
	items   []apiknowledge.Item
	autos   []apiknowledge.VendorAutomation
	pending *apiknowledge.Change
	stale   error
	removed bool
	fail    error
	// itemsErr and pendingErr fail only the read of the import's contents.
	itemsErr, pendingErr, historyErr error
}

func (f *fakeKnowledge) Get(context.Context, string) (*apiknowledge.Source, error) {
	if f.fail != nil {
		return nil, f.fail
	}
	if f.src == nil {
		return nil, apiknowledge.ErrNotFound
	}
	return f.src, nil
}

func (f *fakeKnowledge) Put(_ context.Context, _ string, set apiknowledge.Settings, _ string) error {
	f.put = append(f.put, set)
	return f.stale
}

func (f *fakeKnowledge) Delete(context.Context, string) (bool, error) { return f.removed, nil }
func (f *fakeKnowledge) Items(context.Context, string) ([]apiknowledge.Item, error) {
	return f.items, f.itemsErr
}

func (f *fakeKnowledge) History(context.Context, string, int) ([]apiknowledge.Change, error) {
	return []apiknowledge.Change{{ID: "kc_1", Status: apiknowledge.ChangeApplied}}, f.historyErr
}

func (f *fakeKnowledge) Pending(context.Context, string) (*apiknowledge.Change, error) {
	if f.pendingErr != nil {
		return nil, f.pendingErr
	}
	if f.pending == nil {
		return nil, apiknowledge.ErrNotFound
	}
	return f.pending, nil
}

func (f *fakeKnowledge) CurrentAutomations(context.Context, []string) ([]apiknowledge.VendorAutomation, error) {
	return f.autos, nil
}

func (*fakeKnowledge) Loaders(context.Context, string, string) (map[int]int, error) {
	return map[int]int{1: 3}, nil
}

type fakeService struct {
	err error
	// decided are the errors of updates that no longer wait, by id.
	decided map[string]error
}

// failure is why a decision about change is not made.
func (f *fakeService) failure(change string) error {
	if err := f.decided[change]; err != nil {
		return err
	}
	return f.err
}

func (f *fakeService) Check(context.Context, string, string, string) (apiknowledge.Result, error) {
	return apiknowledge.Result{Result: apiknowledge.ResultApplied}, f.err
}

func (f *fakeService) Accept(_ context.Context, _, change, _ string) (apiknowledge.Result, error) {
	return apiknowledge.Result{Result: apiknowledge.ResultApplied}, f.failure(change)
}

func (f *fakeService) Discard(_ context.Context, _, change, _ string) error {
	return f.failure(change)
}

type fakePages struct{ changed bool }

func (*fakePages) VendorPages(context.Context, string) ([]knowledgepage.VendorPageState, error) {
	return []knowledgepage.VendorPageState{{Slug: "limits", Title: "Limits", Summary: "How many calls are answered.", Version: 2, Hidden: true}}, nil
}

func (f *fakePages) HideVendorPage(context.Context, string, string) (bool, error) {
	return f.changed, nil
}

func (f *fakePages) RestoreVendorPage(context.Context, string, string) (bool, error) {
	return f.changed, nil
}

type audits struct {
	mu     sync.Mutex
	events []middleware.AuditEvent
}

func (a *audits) Log(_ context.Context, e middleware.AuditEvent) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.events = append(a.events, e)
	return nil
}

type env struct {
	mux   *http.ServeMux
	know  *fakeKnowledge
	svc   *fakeService
	pages *fakePages
	audit *audits
}

func newEnv(mutable bool) *env {
	e := &env{mux: http.NewServeMux(), know: &fakeKnowledge{}, svc: &fakeService{}, pages: &fakePages{changed: true}, audit: &audits{}}
	Register(e.mux, func(h http.Handler) http.Handler { return h }, Config{
		Knowledge: e.know, Service: e.svc, Pages: e.pages, Audit: e.audit, Mutable: mutable,
		Author:        func(*http.Request) string { return "ana@example.com" },
		CatalogExists: func(_ context.Context, id string) bool { return id == "vectorline" || id == catalog.AdminCatalogID },
		Connections: func(context.Context) map[string][]Connection {
			return map[string][]Connection{"vectorline": {{Name: "vl-prod", Trusted: true}, {Name: "vl-test"}}}
		},
	})
	return e
}

func (e *env) do(method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body)))
	return rec
}

const base = "/api/v1/admin/api-catalogs/vectorline/knowledge"

func TestGet(t *testing.T) {
	e := newEnv(true)
	rec := e.do(http.MethodGet, base, "")
	require.Equal(t, http.StatusOK, rec.Code)
	var v View
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &v))
	assert.False(t, v.Configured)
	assert.True(t, v.Trusted)
	assert.Len(t, v.Connections, 2)
	assert.Len(t, v.Pages, 1, "the pages of an address that was removed stay")

	checked := time.Now()
	e.know.src = &apiknowledge.Source{Catalog: "vectorline", URL: storedURL, Interval: 3600, Vendor: "Vectorline", LastCheckedAt: &checked}
	e.know.items = []apiknowledge.Item{
		{Kind: apiknowledge.KindPage, Name: "limits", Status: apiknowledge.StatusHeld, Reason: "names manage_widgets"},
		{Kind: apiknowledge.KindPage, Name: "new-page", Status: apiknowledge.StatusHeld, Reason: "holds a token"},
		{Kind: apiknowledge.KindAutomation, Name: "broken", Status: apiknowledge.StatusSkipped, Reason: "tests failed"},
	}
	e.know.autos = []apiknowledge.VendorAutomation{{Name: "batching", Kind: apiknowledge.KindLibrary, Version: 1}, {Name: "embed", Kind: apiknowledge.KindTemplate, Version: 2}}
	e.know.pending = &apiknowledge.Change{ID: "kc_2", Status: apiknowledge.ChangePending}
	rec = e.do(http.MethodGet, base, "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.NotContains(t, rec.Body.String(), "SEKRET", "the URL is never read back whole")
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &v))
	assert.Equal(t, "https://kb.example/vl.zip?key=••••••", v.URL)
	assert.Equal(t, []PageView{
		{Slug: "limits", Title: "Limits", Summary: "How many calls are answered.", Version: 2, Hidden: true, Status: apiknowledge.StatusHeld, Reason: "names manage_widgets"},
		{Slug: "new-page", Status: apiknowledge.StatusHeld, Reason: "holds a token"},
	}, v.Pages, "a held page never imported is listed with its reason")
	require.Len(t, v.Automations, 3)
	assert.Equal(t, map[string]int{"1": 3}, v.Automations[0].Loaders)
	assert.Equal(t, apiknowledge.StatusSkipped, v.Automations[2].Status)
	assert.Equal(t, "kc_2", v.Pending.ID)

	assert.Equal(t, http.StatusNotFound, e.do(http.MethodGet, "/api/v1/admin/api-catalogs/nope/knowledge", "").Code)
	e.know.fail = errDown
	assert.Equal(t, http.StatusInternalServerError, e.do(http.MethodGet, base, "").Code)
}

func TestPut(t *testing.T) {
	e := newEnv(true)
	assert.Equal(t, http.StatusBadRequest, e.do(http.MethodPut, base, `{"hold":true}`).Code, "a URL is required the first time")
	assert.Equal(t, http.StatusBadRequest, e.do(http.MethodPut, base, `{"url":"ftp://x"}`).Code)
	assert.Equal(t, http.StatusBadRequest, e.do(http.MethodPut, base, `{"url":"https://kb.example/x","refresh_interval_seconds":60}`).Code)
	assert.Equal(t, http.StatusBadRequest, e.do(http.MethodPut, base, `{"url":"https://kb.example/`+strings.Repeat("a", 2100)+`"}`).Code)
	assert.Equal(t, http.StatusBadRequest, e.do(http.MethodPut, base, `{"nope":1}`).Code)

	body, err := json.Marshal(SettingsRequest{URL: &storedURL})
	require.NoError(t, err)
	rec := e.do(http.MethodPut, base, string(body))
	require.Equal(t, http.StatusOK, rec.Code)
	require.Len(t, e.know.put, 1)
	assert.Equal(t, storedURL, *e.know.put[0].URL)
	assert.Equal(t, 86400, e.know.put[0].Interval, "a day unless set")

	e.know.src = &apiknowledge.Source{URL: storedURL}
	require.Equal(t, http.StatusOK, e.do(http.MethodPut, base, `{"hold":true,"refresh_interval_seconds":0}`).Code)
	assert.Nil(t, e.know.put[1].URL, "omitted keeps the stored URL")
	assert.Equal(t, 0, e.know.put[1].Interval)

	require.Len(t, e.audit.events, 2)
	assert.Equal(t, toolSettings, e.audit.events[0].ToolName)
	assert.Equal(t, true, e.audit.events[0].Parameters["url_changed"])
	assert.Equal(t, false, e.audit.events[1].Parameters["url_changed"])
	assertNoKey(t, e.audit.events)
}

// assertNoKey fails when the URL's key reaches an audit row as written,
// escaped, base64 or hex.
func assertNoKey(t *testing.T, events []middleware.AuditEvent) {
	t.Helper()
	raw, err := json.Marshal(events)
	require.NoError(t, err)
	quoted, err := json.Marshal(secretKey)
	require.NoError(t, err)
	for _, form := range []string{
		secretKey, url.QueryEscape(secretKey), url.PathEscape(secretKey), strings.Trim(string(quoted), `"`),
		base64.StdEncoding.EncodeToString([]byte(secretKey)), hex.EncodeToString([]byte(secretKey)),
	} {
		assert.NotContains(t, string(raw), form)
	}
}

func TestActions(t *testing.T) {
	e := newEnv(true)
	assert.Equal(t, http.StatusOK, e.do(http.MethodPost, base+"/check", "").Code)
	assert.Equal(t, http.StatusOK, e.do(http.MethodPost, base+"/accept", "").Code)
	assert.Equal(t, http.StatusNoContent, e.do(http.MethodPost, base+"/discard", "").Code)
	assert.Equal(t, http.StatusNoContent, e.do(http.MethodPost, base+"/pages/limits/hide", "").Code)
	assert.Equal(t, http.StatusNoContent, e.do(http.MethodPost, base+"/pages/limits/restore", "").Code)
	assert.Equal(t, http.StatusNotFound, e.do(http.MethodPost, base+"/pages/Bad%20Slug/hide", "").Code)
	e.pages.changed = false
	assert.Equal(t, http.StatusNotFound, e.do(http.MethodPost, base+"/pages/limits/hide", "").Code)

	e.svc.err = apiknowledge.ErrUntrusted
	assert.Equal(t, http.StatusConflict, e.do(http.MethodPost, base+"/accept", "").Code)
	e.svc.err = apiknowledge.ErrNotFound
	assert.Equal(t, http.StatusNotFound, e.do(http.MethodPost, base+"/discard", "").Code)
	e.svc.err = errDown
	rec := e.do(http.MethodPost, base+"/check", "")
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.NotContains(t, rec.Body.String(), "db down", "an internal error is logged, not shown")

	assert.Equal(t, http.StatusNotFound, e.do(http.MethodDelete, base, "").Code)
	e.know.removed = true
	assert.Equal(t, http.StatusNoContent, e.do(http.MethodDelete, base, "").Code)

	tools := make([]string, 0, len(e.audit.events))
	for _, ev := range e.audit.events {
		tools = append(tools, ev.ToolName)
		assert.Equal(t, "vectorline", ev.Parameters["catalog"])
		assert.Equal(t, "ana@example.com", ev.UserEmail)
	}
	assert.Equal(t, []string{
		toolCheck, toolAccept, toolDiscard, toolHide, toolRestore, toolHide,
		toolAccept, toolDiscard, toolCheck, toolRemove, toolRemove,
	}, tools, "every change is audited, refused ones too")
	assert.False(t, e.audit.events[6].Success)
}

func TestReadOnlyAndUnwired(t *testing.T) {
	e := newEnv(false)
	assert.Equal(t, http.StatusOK, e.do(http.MethodGet, base, "").Code)
	assert.Equal(t, http.StatusMethodNotAllowed, e.do(http.MethodPut, base, "{}").Code, "a file-mode deployment reads only")

	mux := http.NewServeMux()
	Register(mux, func(h http.Handler) http.Handler { return h }, Config{})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, base, http.NoBody))
	assert.Equal(t, http.StatusNotFound, rec.Code, "no store, no routes")
}

// TestGet_ContentsThatCannotBeReadFailTheView: a configured catalog whose
// items or held update cannot be read answers 500 rather than a view that
// leaves them out; a catalog with nothing held is an ordinary view.
func TestGet_ContentsThatCannotBeReadFailTheView(t *testing.T) {
	e := newEnv(true)
	e.know.src = &apiknowledge.Source{Catalog: "vectorline", URL: storedURL, Interval: 3600}
	require.Equal(t, http.StatusOK, e.do(http.MethodGet, base, "").Code, "nothing held is not an error")

	e.know.itemsErr = errDown
	assert.Equal(t, http.StatusInternalServerError, e.do(http.MethodGet, base, "").Code)
	e.know.itemsErr = nil
	e.know.historyErr = errDown
	assert.Equal(t, http.StatusInternalServerError, e.do(http.MethodGet, base, "").Code)
	e.know.historyErr = nil
	e.know.pendingErr = errDown
	rec := e.do(http.MethodGet, base, "")
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.NotContains(t, rec.Body.String(), "SEKRET")
}

// TestAnswersOfAnotherAdministrator (#3459): a decision or a change made since
// the page was read is refused, with who made it.
func TestAnswersOfAnotherAdministrator(t *testing.T) {
	e := newEnv(true)
	at := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	e.svc.decided = map[string]error{
		"kc_1": &basedon.StaleError{By: "ben@example.com", At: at, Asked: "kc_1", Current: "kc_2"},
		"kc_9": apiknowledge.ErrNotFound,
	}
	for _, what := range []string{"/accept", "/discard"} {
		rec := e.do(http.MethodPost, base+what+"?change=kc_1", "")
		assert.Equal(t, http.StatusConflict, rec.Code, what)
		assert.Contains(t, rec.Body.String(), "ben@example.com")
		assert.Contains(t, rec.Body.String(), "changed-since")
		assert.Contains(t, rec.Body.String(), `"latest_version":"kc_2"`)
		assert.Equal(t, http.StatusNotFound, e.do(http.MethodPost, base+what+"?change=kc_9", "").Code)
		assert.Less(t, e.do(http.MethodPost, base+what+"?change=kc_2", "").Code, 300, what)
	}
	e.know.src = &apiknowledge.Source{URL: storedURL}
	e.know.stale = &basedon.StaleError{By: "ben@example.com", At: at}
	rec := e.do(http.MethodPut, base, `{"hold":true}`)
	assert.Equal(t, http.StatusConflict, rec.Code)
	assert.Contains(t, rec.Body.String(), "ben@example.com")
}

// TestGet_WhatStaysWithoutAnAddress: the pages and the updates of an address
// that was removed are still shown, and an update of before #3459 gets the
// title of its page.
func TestGet_WhatStaysWithoutAnAddress(t *testing.T) {
	e := newEnv(true)
	e.know.pending = &apiknowledge.Change{ID: "kc_2", Status: apiknowledge.ChangePending, Report: apiknowledge.Report{
		Pages: []apiknowledge.ItemChange{{Name: "limits"}, {Name: "gone"}},
	}}
	var v View
	require.NoError(t, json.Unmarshal(e.do(http.MethodGet, base, "").Body.Bytes(), &v))
	assert.False(t, v.Configured)
	require.Len(t, v.Pages, 1)
	assert.Equal(t, "How many calls are answered.", v.Pages[0].Summary)
	assert.Len(t, v.History, 1)
	require.NotNil(t, v.Pending)
	assert.Equal(t, "Limits", v.Pending.Report.Pages[0].Title)
	assert.Empty(t, v.Pending.Report.Pages[1].Title)
}

func TestPut_BuiltInCatalog(t *testing.T) {
	e := newEnv(true)
	rec := e.do(http.MethodPut, strings.Replace(base, "vectorline", catalog.AdminCatalogID, 1), `{"url":"https://kb.example/x"}`)
	assert.Equal(t, http.StatusConflict, rec.Code)
	assert.Empty(t, e.know.put)
}
