//go:build integration

package catalogimportapi

import (
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/catalogimport"
	"github.com/txn2/mcp-data-platform/internal/platform/catalogimport/skipped"
	"github.com/txn2/mcp-data-platform/internal/platform/catalogstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

type auditLog struct {
	audit.Logger
	mu     sync.Mutex
	events []audit.Event
}

func (l *auditLog) Log(_ context.Context, e audit.Event) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, e)
	return nil
}

// dataHub is a DataHub with one table that is here and tables that are not. A
// read of the first waits for hold, when there is one.
type dataHub struct {
	missing int
	hold    chan struct{}
	check   error
}

func (d *dataHub) Check(context.Context) error { return d.check }

func (*dataHub) Definitions(context.Context) ([]catalogimport.Definition, error) {
	return []catalogimport.Definition{{URN: "urn:li:tag:pii", Kind: catalog.KindTag, Name: "pii"}}, nil
}

func (d *dataHub) DatasetHeads(context.Context) ([]catalogimport.DatasetHead, error) {
	out := []catalogimport.DatasetHead{{URN: table("hive.sales.receipts")}}
	for i := range d.missing {
		out = append(out, catalogimport.DatasetHead{URN: table(fmt.Sprintf("hive.old.t%d", i))})
	}
	return out, nil
}

func (d *dataHub) Dataset(ctx context.Context, urn string) (*catalogimport.DatasetRecord, error) {
	if d.hold != nil {
		select {
		case <-d.hold:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return &catalogimport.DatasetRecord{URN: urn, Aspects: catalog.Aspects{Description: "One line for each receipt."}}, nil
}

func table(name string) string { return "urn:li:dataset:(urn:li:dataPlatform:trino," + name + ",PROD)" }

type imports struct {
	db     *sql.DB
	hub    *dataHub
	runner *catalogimport.Runner
	audit  *auditLog
	mux    *http.ServeMux
}

const configuredHub = "https://datahub.example.com:8080"

func newImports(t *testing.T) *imports {
	t.Helper()
	db := testdb.New(t)
	store := catalogstore.New(db)
	ref := catalog.DatasetRef("trino", "warehouse", "hive", "sales", "receipts")
	_, err := store.PutDataset(t.Context(), catalog.DatasetInput{Ref: ref, Type: catalog.DatasetTable})
	require.NoError(t, err)
	_, err = db.ExecContext(t.Context(), `INSERT INTO portal_knowledge_pages (id, title, body) VALUES ('kp1', 'Returns', 'See `+table("kafka.x.returns")+`')`)
	require.NoError(t, err)
	im := &imports{db: db, hub: &dataHub{missing: 700}, audit: &auditLog{}, mux: http.NewServeMux()}
	im.runner = catalogimport.NewRunner(db, catalogimport.New(store, catalogimport.NewStore(db), catalogimport.Options{}),
		catalogimport.NewRewriter(db), func(string, string) (catalogimport.Source, error) { return im.hub, nil })
	im.runner.Configure(&catalogimport.SourceConfig{URL: configuredHub, Token: "t"})
	Register(im.mux, func(h http.Handler) http.Handler { return h }, Config{
		Runner: im.runner, Skipped: skipped.New(db), Audit: im.audit, Author: func(*http.Request) string { return "ana@example.com" },
	})
	return im
}

func (im *imports) call(t *testing.T, want int, method, path, body string, out any) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	im.mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, importsPath+path, strings.NewReader(body)))
	require.Equal(t, want, rec.Code, rec.Body.String())
	if out != nil {
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), out))
	}
	return rec
}

func (im *imports) until(t *testing.T, id string, ready func(RunRow) bool) RunRow {
	t.Helper()
	var row RunRow
	require.Eventually(t, func() bool {
		row = RunRow{}
		im.call(t, 200, http.MethodGet, "/"+id, "", &row)
		return ready(row)
	}, 2*time.Minute, 50*time.Millisecond)
	return row
}

func TestAnImportSaysWhatItLeftOut_RealDB(t *testing.T) {
	im := newImports(t)
	var run catalogimport.Run
	im.call(t, 202, http.MethodPost, "", "", &run)
	row := im.until(t, run.ID, func(r RunRow) bool { return r.Status == catalogimport.StatusFinished })
	assert.Equal(t, 701, row.NotImported)
	assert.Equal(t, 700, row.Report.SkippedByCode["not_cataloged"])
	assert.False(t, row.StartsAgain)

	var page SkippedPage
	im.call(t, 200, http.MethodGet, "/"+run.ID+"/skipped?q=t699", "", &page)
	require.Len(t, page.Items, 1)
	assert.Equal(t, 701, page.All, "all of them, not the first 500")
	assert.Equal(t, "hive.old.t699", page.Items[0].Name)
	assert.Equal(t, "dataset", page.Items[0].Kind)
	im.call(t, 200, http.MethodGet, "/"+run.ID+"/skipped?f.code=not_imported", "", &page)
	require.Len(t, page.Items, 1)
	assert.Equal(t, &skipped.Place{Kind: "knowledge_page", ID: "kp1", Name: "Returns"}, page.Items[0].Place)
	im.call(t, 400, http.MethodGet, "/"+run.ID+"/skipped?f.colour=red", "", nil)
	im.call(t, 404, http.MethodGet, "/none/skipped", "", nil)
	im.call(t, 404, http.MethodGet, "/none", "", nil)

	lines, err := csv.NewReader(im.call(t, 200, http.MethodGet, "/"+run.ID+"/skipped.csv", "", nil).Body).ReadAll()
	require.NoError(t, err)
	assert.Len(t, lines, 702)
	im.call(t, 409, http.MethodPost, "/"+run.ID+"/stop", "", nil)
	im.call(t, 404, http.MethodPost, "/none/stop", "", nil)

	var runs RunPage
	im.call(t, 200, http.MethodGet, "/list?f.started_by=ana@example.com", "", &runs)
	assert.Equal(t, 1, runs.Total)
	assert.True(t, runs.Imported)
	assert.Equal(t, "Finished", runs.Filters["status"][0].Label)
	assert.Empty(t, runs.Items[0].Report.Skipped, "the list does not carry what was skipped")

	lines, err = csv.NewReader(im.call(t, 200, http.MethodGet, "/list/export?sort=-started", "", nil).Body).ReadAll()
	require.NoError(t, err)
	require.Len(t, lines, 2)
	assert.Equal(t, runColumns, lines[0])
	assert.Equal(t, []string{"Finished", "ana@example.com"}, lines[1][3:5])
	assert.Equal(t, strconv.Itoa(runs.Items[0].NotImported), lines[1][10])
	lines, err = csv.NewReader(im.call(t, 200, http.MethodGet, "/list/export?f.status=failed", "", nil).Body).ReadAll()
	require.NoError(t, err)
	assert.Len(t, lines, 1)
	im.call(t, 400, http.MethodGet, "/list/export?f.colour=red", "", nil)
}

func TestAnImportIsStoppedAndInterrupted_RealDB(t *testing.T) {
	im := newImports(t)
	im.hub.hold = make(chan struct{})
	var run catalogimport.Run
	im.call(t, 202, http.MethodPost, "", "", &run)
	row := im.until(t, run.ID, func(r RunRow) bool { return r.Progress != nil && r.Progress.Total == 1 })
	assert.Equal(t, catalogimport.Progress{Step: 2, Steps: 3, Detail: "datasets", Total: 1}, *row.Progress)
	im.call(t, 409, http.MethodPost, "", "", nil)
	im.call(t, 202, http.MethodPost, "/"+run.ID+"/stop", "", nil)
	row = im.until(t, run.ID, func(r RunRow) bool { return !r.Running })
	assert.Equal(t, catalogimport.StatusStopped, row.Status)
	assert.Equal(t, "ana@example.com", row.StoppedBy)
	assert.True(t, row.StartsAgain, "the DataHub of the configuration is not imported yet")

	im.call(t, 202, http.MethodPost, "", `{"url":"https://other.example.com","token":"t"}`, &run)
	im.runner.Stop()
	row = im.until(t, run.ID, func(r RunRow) bool { return !r.Running })
	assert.Equal(t, catalogimport.StatusInterrupted, row.Status)
	assert.False(t, row.StartsAgain)
}

func TestADataHubThatCannotBeUsedStartsNothing_RealDB(t *testing.T) {
	im := newImports(t)
	other := `{"url":"https://other.example.com","token":"secret-token"}`
	for _, c := range []struct {
		err              error
		body, kind, says string
	}{
		{fmt.Errorf("401: %w", catalogimport.ErrToken), other, problemRefused, "DataHub rejected this token. Create a new token in DataHub and enter it here."},
		{fmt.Errorf("401: %w", catalogimport.ErrToken), "", problemRefused, "DataHub rejected the token in the configuration of this portal."},
		{errors.New("dial tcp: refused"), other, problemAddress, "DataHub could not be reached at this address. Check the address."},
		{errors.New("dial tcp: refused"), "", problemAddress, "The DataHub in the configuration of this portal could not be reached."},
	} {
		im.hub.check = c.err
		var p struct{ Type, Detail string }
		im.call(t, 400, http.MethodPost, "", c.body, &p)
		assert.Equal(t, c.kind, p.Type)
		assert.Contains(t, p.Detail, c.says)
		assert.NotContains(t, p.Detail, "dial tcp")
	}
	var runs RunPage
	im.call(t, 200, http.MethodGet, "/list", "", &runs)
	assert.Zero(t, runs.All)
	require.Len(t, im.audit.events, 4)
	assert.Equal(t, "ana@example.com", im.audit.events[0].UserEmail)
	assert.Equal(t, map[string]any{"address": "https://other.example.com"}, im.audit.events[0].Parameters, "the token is not recorded")
	assert.False(t, im.audit.events[0].Success)
}

// TestAnAddressIsShownWithoutASecret_RealDB: no answer, file, search or log has
// the password or the query of a stored address.
func TestAnAddressIsShownWithoutASecret_RealDB(t *testing.T) {
	im := newImports(t)
	const address = "https://ana:hunter2@datahub.example.com:8080/gms?token=t0ps3cret"
	im.runner.Configure(&catalogimport.SourceConfig{URL: address, Token: "t"})
	_, err := im.db.ExecContext(t.Context(), `INSERT INTO catalog_imports (source_url, started_by, finished_at, error)
		VALUES ($1, 'bo@example.com', NOW(), 'reading '||$1::text||' failed')`, address)
	require.NoError(t, err)
	answers := []string{}
	keep := func(rec *httptest.ResponseRecorder) { answers = append(answers, rec.Body.String()) }
	keep(im.call(t, 200, http.MethodGet, "", "", nil))
	var page RunPage
	keep(im.call(t, 200, http.MethodGet, "/list", "", &page))
	require.Len(t, page.Items, 1)
	assert.Equal(t, "https://datahub.example.com:8080/gms", page.Configured)
	assert.Equal(t, page.Configured, page.Items[0].SourceURL)
	assert.True(t, page.Items[0].StartsAgain, "it is still the configured one")
	keep(im.call(t, 200, http.MethodGet, "/list/export", "", nil))
	keep(im.call(t, 200, http.MethodGet, "/"+page.Items[0].ID, "", nil))
	for _, words := range []string{"hunter2", "t0ps3cret"} {
		var found RunPage
		im.call(t, 200, http.MethodGet, "/list?q="+words, "", &found)
		assert.Zero(t, found.Total, "a search does not say whether a secret is right")
	}
	var run catalogimport.Run
	keep(im.call(t, 202, http.MethodPost, "", "", &run))
	im.until(t, run.ID, func(r RunRow) bool { return r.Status == catalogimport.StatusFinished })
	logged, err := json.Marshal(im.audit.events)
	require.NoError(t, err)
	for _, text := range append(answers, string(logged)) {
		assert.NotContains(t, text, "hunter2")
		assert.NotContains(t, text, "t0ps3cret")
	}
}
