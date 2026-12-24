package trino

import (
	"context"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	trinoclient "github.com/txn2/mcp-trino/pkg/client"
)

// timedDeps are an export's dependencies under cfg.
func timedDeps(cfg ExportConfig) (ExportDeps, *mockExportS3Client) {
	s3 := &mockExportS3Client{}
	return ExportDeps{
		AssetStore: &mockExportAssetStore{}, VersionStore: &mockExportVersionStore{}, S3Client: s3,
		S3Bucket: "b", S3Prefix: "p", Config: cfg,
		GetUserContext: func(context.Context) *ExportUserContext {
			return &ExportUserContext{UserID: "u1", UserEmail: "a@example.com", SessionID: "s1"}
		},
	}, s3
}

// An export runs for the timeout it resolved, asked for or the deployment's
// default, on a connection whose own timeout is far shorter than the query
// (#3565).
func TestExportOutlivesTheConnectionTimeout(t *testing.T) {
	for name, args := range map[string]map[string]any{
		"asked for":   {"timeout_seconds": 30},
		"the default": {},
	} {
		t.Run(name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close() //nolint:errcheck // test cleanup
			mock.ExpectQuery("SELECT").WillDelayFor(50 * time.Millisecond).
				WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1).AddRow(2))
			tk := &Toolkit{name: "test", manager: singleClient(trinoclient.NewWithDB(db, trinoclient.Config{Timeout: time.Millisecond}))}
			deps, s3 := timedDeps(ExportConfig{DefaultTimeout: time.Minute, MaxTimeout: time.Minute})
			tk.SetExportDeps(deps)

			call := map[string]any{"sql": "SELECT id FROM orders", "format": "csv", "name": "Orders"}
			maps.Copy(call, args)
			result, _ := callExport(t, tk, call)
			require.False(t, result.IsError, "%v", result.Content)
			assert.Equal(t, "id\n1\n2\n", string(s3.lastData))
		})
	}
}

// An export its deadline stops says which limit that was and what to pass, in
// place of the client's "context deadline exceeded" (#3565).
func TestExportStoppedByItsDeadlineNamesTheLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body) // the server sees a client leave only once the body is read
		<-r.Context().Done()
	}))
	defer srv.Close()
	tk := rereadToolkit(t, srv)
	deps, s3 := timedDeps(ExportConfig{DefaultTimeout: 20 * time.Millisecond, MaxTimeout: time.Minute})
	tk.SetExportDeps(deps)

	result, _ := callExport(t, tk, map[string]any{"sql": "SELECT 1", "format": "csv", "name": "Orders"})
	assert.True(t, result.IsError)
	for _, want := range []string{"stopped after 1 second", "portal.export.default_timeout", "timeout_seconds, up to 60 "} {
		assertResultContains(t, result, want)
	}
	assert.Nil(t, s3.lastData)
}

// Only the export's own deadline is reported as one.
func TestStoppedByDeadline(t *testing.T) {
	live := context.Background()
	canceled, cancel := context.WithCancel(live)
	cancel()
	expired, stop := context.WithDeadline(live, time.Unix(0, 0))
	defer stop()
	deadline := errors.Join(errors.New("query failed"), context.DeadlineExceeded)
	for name, tc := range map[string]struct {
		call, query context.Context
		err         error
		want        bool
	}{
		"its deadline":                          {live, expired, deadline, true},
		"the call was canceled":                 {canceled, canceled, context.Canceled, false},
		"the call ran out of its own time":      {expired, expired, deadline, false},
		"a query error":                         {live, live, errors.New("line 1:8: column x not found"), false},
		"a query error as the deadline passed":  {live, expired, errors.New("line 1:8: column x not found"), false},
		"a network timeout before the deadline": {live, live, deadline, false},
	} {
		t.Run(name, func(t *testing.T) { assert.Equal(t, tc.want, stoppedByDeadline(tc.call, tc.query, tc.err)) })
	}
}
