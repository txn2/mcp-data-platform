//go:build integration

package catalogscanapi

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/platform/catalogscan"
	"github.com/txn2/mcp-data-platform/internal/platform/catalogstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// service is a kind of connection whose operations a test decides.
type service struct {
	names []string
	fail  map[string]error
	docs  map[string][]catalogscan.Document
}

func (s *service) Connections() []catalogscan.Connection {
	out := make([]catalogscan.Connection, 0, len(s.names))
	for _, n := range s.names {
		out = append(out, catalogscan.Connection{Instance: n, Bound: n})
	}
	return out
}

func (s *service) Operations(_ context.Context, bound string) ([]catalogscan.Operation, error) {
	if err := s.fail[bound]; err != nil {
		return nil, err
	}
	return []catalogscan.Operation{{Path: []string{"pets.list"}}, {Path: []string{"pets"}}, {Path: []string{"orders", "list"}}}, nil
}

func (s *service) Documents(_ context.Context, bound string) ([]catalogscan.Document, error) {
	return s.docs[bound], nil
}

type live struct {
	service *service
	loop    *catalogscan.Loop
	done    chan struct{}
	handler http.Handler
	known   []catalogscan.ConnectionName
}

func newLive(t *testing.T) *live {
	t.Helper()
	db := testdb.New(t)
	l := &live{service: &service{names: []string{"crm", "stock"}, fail: map[string]error{"stock": errBoom}, docs: map[string][]catalogscan.Document{
		"crm": {{Key: "a", Filename: "a.yaml", MIMEType: "application/yaml", Content: []byte("openapi: 3.0.3"), MadeFrom: "wsdl", APICatalog: "cat1"}},
	}}, done: make(chan struct{}, 9)}
	store, docs := catalogscan.NewStore(db), catalogstore.New(db)
	l.loop = catalogscan.NewLoop(catalogscan.New(docs, store, store, catalogscan.NewAPISource(l.service).KeepDocuments(docs)), store, db)
	l.loop.AfterScan(func(context.Context) { l.done <- struct{}{} })
	mux := http.NewServeMux()
	Register(mux, passthrough, Config{
		Store: store, Scanner: l.loop, Documents: docs, Author: func(*http.Request) string { return "admin@example.com" },
		Known: func(context.Context) ([]catalogscan.ConnectionName, error) {
			return append(l.loop.Connections(), l.known...), nil
		},
	})
	l.handler = basedon.Guard("/api/v1/", mux)
	return l
}

func (l *live) call(t *testing.T, want int, method, path, body, version string, out any) {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	if version != "" {
		req.Header.Set("If-Match", `"`+version+`"`)
	}
	rec := httptest.NewRecorder()
	l.handler.ServeHTTP(rec, req)
	require.Equal(t, want, rec.Code, rec.Body.String())
	if out != nil {
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), out))
	}
}

func (l *live) file(t *testing.T, path string) [][]string {
	t.Helper()
	rec := httptest.NewRecorder()
	l.handler.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody))
	require.Equal(t, 200, rec.Code, rec.Body.String())
	assert.Equal(t, "text/csv; charset=utf-8", rec.Header().Get("Content-Type"))
	lines, err := csv.NewReader(rec.Body).ReadAll()
	require.NoError(t, err)
	return lines
}

func TestScansFromTheFirstToOneConnection_RealDB(t *testing.T) {
	l := newLive(t)
	var page ScanPage
	l.call(t, 200, http.MethodGet, scansPath+"/list", "", "", &page)
	assert.Equal(t, []string{resultNew, resultNew}, []string{page.Items[0].Result, page.Items[1].Result})
	assert.Nil(t, page.State.StartedAt)

	l.loop.Start(t.Context())
	defer l.loop.Stop()
	<-l.done
	page = ScanPage{}
	l.call(t, 200, http.MethodGet, scansPath+"/list", "", "", &page)
	require.Equal(t, []string{"stock", "crm"}, []string{page.Items[0].Connection, page.Items[1].Connection}, "problems first")
	assert.Equal(t, resultFailed, page.Items[0].Result)
	assert.Contains(t, page.Items[0].Error, "boom")
	assert.Equal(t, 3, page.Items[1].Found)
	assert.Nil(t, page.Running)
	require.NotNil(t, page.State.StartedAt)
	require.NotNil(t, page.State.FinishedAt)
	assert.WithinDuration(t, page.State.StartedAt.Add(6*time.Hour), page.State.NextAt, time.Second)
	page = ScanPage{}
	l.call(t, 200, http.MethodGet, scansPath+"/list?q=boom&f.result=failed", "", "", &page)
	assert.Equal(t, 1, page.Total)
	assert.Equal(t, "Failed", page.Filters["result"][0].Label)
	l.call(t, 400, http.MethodGet, scansPath+"/list?f.colour=red", "", "", nil)

	// The file holds what the list finds, and not one page of it.
	lines := l.file(t, scansPath+"/list/export?sort=name&per_page=1")
	require.Len(t, lines, 3)
	assert.Equal(t, scanColumns, lines[0])
	assert.Equal(t, []string{"crm", "API", "Complete", "3", "0", "0", "", ""}, lines[1][:8])
	assert.NotEmpty(t, lines[1][9])
	assert.Equal(t, []string{"stock", "API", "Failed"}, lines[2][:3])
	assert.Contains(t, lines[2][6], "boom")
	assert.Len(t, l.file(t, scansPath+"/list/export?f.result=failed"), 2)
	l.call(t, 400, http.MethodGet, scansPath+"/list/export?f.colour=red", "", "", nil)

	// An operation whose name has a dot is left out by its whole name.
	var parts PartList
	l.call(t, 200, http.MethodGet, scansPath+"/parts?kind=api&connection=crm&q=pets", "", "", &parts)
	assert.Equal(t, []catalogscan.Part{{Entry: "pets", Level: "operation", Found: 1}, {Entry: "pets.list", Level: "operation", Found: 1}}, parts.Items)
	l.call(t, 400, http.MethodGet, scansPath+"/parts?kind=api", "", "", nil)
	l.call(t, 200, http.MethodPut, settingsPath, `{"scan_interval":"6h","exclusions":[{"connection_kind":"api","connection":"crm","entries":["pets.list"]}]}`, "0", nil)
	delete(l.service.fail, "stock")
	l.service.docs["crm"] = nil
	l.call(t, 202, http.MethodPost, scansPath, `{"connection_kind":"api","connection":"crm"}`, "", nil)
	require.Eventually(t, func() bool {
		page = ScanPage{}
		l.call(t, 200, http.MethodGet, scansPath+"/list?q=crm", "", "", &page)
		return page.Items[0].Found == 2 && page.Items[0].Scanning == ""
	}, 10*time.Second, 20*time.Millisecond)
	assert.Equal(t, 1, page.Items[0].Removed)
	assert.Equal(t, []string{"pets.list"}, page.Items[0].LeftOut)
	page = ScanPage{}
	l.call(t, 200, http.MethodGet, scansPath+"/list?q=stock", "", "", &page)
	assert.Equal(t, resultFailed, page.Items[0].Result, "the other connection was not scanned")
	l.call(t, 404, http.MethodPost, scansPath, `{"connection_kind":"api","connection":"gone"}`, "", nil)
	l.call(t, 400, http.MethodPost, scansPath, `{`, "", nil)

	var docs DocumentPage
	l.call(t, 200, http.MethodGet, documentsPath+"/list?sort=name", "", "", &docs)
	assert.Equal(t, documentMissing, docs.Items[0].State)
	assert.Equal(t, "wsdl", docs.Items[0].MadeFrom)
	assert.Equal(t, "cat1", docs.Items[0].APICatalog)
	l.service.names = []string{"stock"}
	l.call(t, 200, http.MethodGet, documentsPath+"/list?f.state=connection_deleted", "", "", &docs)
	assert.Equal(t, 1, docs.Total)
	assert.Equal(t, "crm", docs.Filters["connection"][0].Label)
}

func TestTwoAdministratorsSaveTheScanSettings_RealDB(t *testing.T) {
	l := newLive(t)
	var set SettingsView
	l.call(t, 200, http.MethodGet, settingsPath, "", "", &set)
	assert.Equal(t, "0", set.Version)
	body := `{"scan_interval":"24h","exclusions":[{"connection_kind":"trino","connection":"old","entries":["main.tmp"]}]}`
	l.call(t, 200, http.MethodPut, settingsPath, body, set.Version, &set)
	assert.Equal(t, []catalogscan.ConnectionName{{Kind: "trino", Name: "old"}}, set.Deleted)
	assert.Equal(t, "admin@example.com", set.UpdatedBy)

	var conflict basedon.Conflict
	l.call(t, 409, http.MethodPut, settingsPath, body, "0", &conflict)
	assert.Equal(t, "admin@example.com", conflict.ChangedBy)
	l.call(t, 200, http.MethodPut, settingsPath, body, set.Version, nil)
	l.known = []catalogscan.ConnectionName{{Kind: "trino", Name: "old"}}
	l.call(t, 200, http.MethodGet, settingsPath, "", "", &set)
	assert.Empty(t, set.Deleted, "a connection that does not run is not a deleted one")
	l.call(t, 400, http.MethodPut, settingsPath, `{"scan_interval":"721h"}`, "", nil)
	l.call(t, 400, http.MethodPut, settingsPath, `{"scan_interval":"4m"}`, "", nil)
}
