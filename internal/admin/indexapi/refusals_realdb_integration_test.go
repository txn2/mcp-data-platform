//go:build integration

package indexapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/indexjobs"
)

const under = "/api/v1/admin/index-jobs/"

func open(h http.Handler) http.Handler { return h }

func said(mux http.Handler, method, path, body string) (int, string) {
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), method, under+path, strings.NewReader(body)))
	return w.Code, w.Body.String()
}

// unreadable is a queue whose numbers cannot be read.
type unreadable struct {
	queue
	counts, coverage error
}

func (u unreadable) Counts(ctx context.Context, kind string) (*indexjobs.KindCounts, error) {
	if u.counts != nil {
		return nil, u.counts
	}
	return u.queue.Counts(ctx, kind)
}

func (u unreadable) Coverage(context.Context, string) (*indexjobs.Coverage, error) {
	return nil, u.coverage
}

// A platform without a database, a queue or an embedding service has the page
// it can have, and says that nothing is set up.
func TestLittleSetUp_RealDB(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux, open, &Config{})
	code, _ := said(mux, "GET", "overview", "")
	assert.Equal(t, http.StatusNotFound, code)

	db := testdb.New(t)
	seed(t, db)
	Register(mux, open, &Config{DB: db, Trail: adminchange.Trail{}, Admin: func(*http.Request) string { return "" }})
	var got Overview
	require.Equal(t, http.StatusOK, call(t, mux, "GET", "overview", "", &got))
	assert.Equal(t, State{State: "none"}, got.Service)
	assert.Equal(t, []Kind{}, got.Kinds)
	assert.Equal(t, 5, got.Failed, "what failed is told all the same")
	var done BulkAnswer
	require.Equal(t, http.StatusOK, call(t, mux, "POST", "failed/bulk", `{"action":"retry","keys":["resources/r1"]}`, &done))
	assert.Zero(t, done.Done)
	require.Len(t, done.Skipped, 1, "nothing would index it")
}

// What cannot be read is said so in a sentence, without the database's words,
// and never shown as nothing having failed.
func TestCannotBeRead_RealDB(t *testing.T) {
	db := testdb.New(t)
	seed(t, db)
	mux, seen := serve(t, db, provider{})

	for name, q := range map[string]unreadable{"runs": {counts: errors.New("secret-host refused")}, "covered": {coverage: errors.New("secret-host refused")}} {
		q.queue = queue{indexjobs.NewPostgresStore(db)}
		broken := http.NewServeMux()
		Register(broken, open, &Config{DB: db, Queue: q})
		code, body := said(broken, "GET", "overview", "")
		assert.Equal(t, http.StatusInternalServerError, code, name)
		assert.Contains(t, body, "Could not load what is indexed. Try again.", name)
		assert.NotContains(t, body, "secret-host", name)
	}

	_, err := db.ExecContext(t.Context(), `ALTER TABLE index_jobs RENAME TO away`)
	require.NoError(t, err)
	for _, c := range []struct{ method, path, body, want string }{
		{"GET", "overview", "", "Could not load what is indexed. Try again."},
		{"GET", "failed/list", "", "Could not load what could not be indexed. Try again."},
		{"GET", "runs/list", "", "Could not load the runs. Try again."},
		{"GET", "ended", "", "Could not load how much was indexed. Try again."},
		{"POST", "failed/bulk", `{"action":"remove","keys":["resources/r1"]}`, "The change could not be made. Try again."},
	} {
		code, body := said(mux, c.method, c.path, c.body)
		assert.Equal(t, http.StatusInternalServerError, code, c.path)
		assert.Contains(t, body, c.want, c.path)
		assert.NotContains(t, body, "index_jobs", c.path)
	}
	require.Len(t, seen.events, 1)
	assert.False(t, seen.events[0].Success, "a change that failed is recorded as failed")
	_, err = Failed(t.Context(), db)
	assert.Error(t, err)
}

func TestListRefusals_RealDB(t *testing.T) {
	mux, _ := serve(t, testdb.New(t), provider{})
	for _, path := range []string{"failed/list?sort=error", "failed/list?f.by=write", "failed/list?f.at=soon", "runs/list?f.at=soon", "runs/list?page=x"} {
		code, body := said(mux, "GET", path, "")
		assert.Equal(t, http.StatusBadRequest, code, path+body)
	}
	many := strings.TrimSuffix(strings.Repeat(`"resources/x",`, 501), ",")
	code, body := said(mux, "POST", "failed/bulk", `{"action":"retry","keys":[`+many+`]}`)
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, body, "At most 500 items can be named at once.")
	var none Failures
	require.Equal(t, http.StatusOK, call(t, mux, "GET", "failed/list", "", &none))
	assert.Equal(t, []Failure{}, none.Items)
}

// An item named twice is one item, in the answer and in the audit log.
func TestAnItemNamedTwice_RealDB(t *testing.T) {
	db := testdb.New(t)
	seed(t, db)
	mux, seen := serve(t, db, provider{})
	var got BulkAnswer
	require.Equal(t, http.StatusOK, call(t, mux, "POST", "failed/bulk", `{"action":"remove","keys":["resources/r2","resources/r1","resources/r2","resources/r2"]}`, &got))
	assert.Equal(t, 2, got.Requested)
	assert.Equal(t, []string{"resources/r1", "resources/r2"}, got.Applied)
	require.Len(t, seen.events, 1)
	assert.Equal(t, []string{"resources/r1", "resources/r2"}, seen.events[0].Parameters["items"])
}
