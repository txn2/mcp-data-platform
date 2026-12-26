package resourcelimits

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/settingsjson"
	"github.com/txn2/mcp-data-platform/internal/unarchive"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// memStore keeps the section in memory.
type memStore struct {
	saved          *settingsjson.Stored[Settings]
	getErr, setErr error
}

func (m *memStore) Get(context.Context) (settingsjson.Stored[Settings], error) {
	switch {
	case m.getErr != nil:
		return settingsjson.Stored[Settings]{}, m.getErr
	case m.saved == nil:
		return settingsjson.Stored[Settings]{}, settingsjson.ErrNotFound
	}
	return *m.saved, nil
}

func (m *memStore) Set(_ context.Context, v Settings, author string) error {
	if m.setErr != nil {
		return m.setErr
	}
	m.saved = &settingsjson.Stored[Settings]{Value: v, UpdatedBy: author, UpdatedAt: time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)}
	return nil
}

// events records what is audited.
type events struct {
	got []middleware.AuditEvent
	err error
}

func (e *events) Log(_ context.Context, ev middleware.AuditEvent) error {
	e.got = append(e.got, ev)
	return e.err
}

// TestLimits_SavedOverConfigOverDefault: a saved limit wins, one that is not
// comes from the configuration file, else the default; two readers over one
// store see a save at once; the ratio is the file's alone.
func TestLimits_SavedOverConfigOverDefault(t *testing.T) {
	ctx := context.Background()
	mem := &memStore{}
	cfg := Config{MaxUploadBytes: 200 << 20, Extract: unarchive.Limits{MaxMembers: 50, MaxRatio: 9}}
	one, other := &Limits{store: mem, cfg: cfg}, &Limits{store: mem, cfg: cfg}
	assert.Equal(t, int64(200<<20), one.MaxUploadBytes(ctx))
	assert.Equal(t, DefaultZipMaxBytes, one.ZipMaxBytes(ctx))
	assert.Equal(t, unarchive.Limits{
		MaxMembers: 50, MaxMemberBytes: unarchive.DefaultMaxMemberBytes, MaxTotalBytes: unarchive.DefaultMaxTotalBytes, MaxRatio: 9,
	}, one.Extract(ctx))

	require.NoError(t, mem.Set(ctx, Settings{
		ZipMaxBytes: 1 << 30, MaxUploadBytes: 20 << 20, ExtractMaxMembers: 7, ExtractMaxMemberBytes: 2 << 20, ExtractMaxTotalBytes: 3 << 20,
	}, "admin"))
	assert.Equal(t, int64(20<<20), other.MaxUploadBytes(ctx))
	assert.Equal(t, int64(1<<30), other.ZipMaxBytes(ctx))
	assert.Equal(t, unarchive.Limits{MaxMembers: 7, MaxMemberBytes: 2 << 20, MaxTotalBytes: 3 << 20, MaxRatio: 9}, other.Extract(ctx))

	mem.getErr = errors.New("db down")
	assert.Equal(t, int64(200<<20), one.MaxUploadBytes(ctx), "a read that fails answers the configuration file's")

	var none *Limits
	assert.Equal(t, int64(resource.MaxUploadBytes), none.MaxUploadBytes(ctx))
	assert.Equal(t, unarchive.Limits{}.Normalized(), none.Extract(ctx))
}

func TestNew(t *testing.T) {
	assert.Equal(t, int64(5<<20), New(nil, Config{MaxUploadBytes: 5 << 20}).MaxUploadBytes(context.Background()), "without a database the file's")
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	mock.ExpectQuery(`FROM platform_settings`).WithArgs(Section).
		WillReturnRows(sqlmock.NewRows([]string{"value", "updated_by", "updated_at"}).AddRow([]byte(`{"zip_max_bytes":1048576}`), "admin", time.Now()))
	assert.Equal(t, int64(1<<20), New(db, Config{}).ZipMaxBytes(context.Background()), "a section saved before #3572 is read")
}

// routes mounts the section and returns a caller of it.
func routes(t *testing.T, d Deps) func(method, body string) (int, map[string]any) {
	t.Helper()
	mux := http.NewServeMux()
	if d.Wrap == nil {
		d.Wrap = func(h http.Handler) http.Handler { return h }
	}
	d.Author = func(*http.Request) string { return "admin@example.com" }
	Mount(mux, d)
	return func(method, body string) (int, map[string]any) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, Path, strings.NewReader(body)))
		out := map[string]any{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
}

func limitOf(out map[string]any, name string) map[string]any {
	limits, _ := out["limits"].(map[string]any)
	l, _ := limits[name].(map[string]any)
	return l
}

// TestRoutes: the section says each limit in force and where it comes from; a
// save keeps what it leaves out, clears what it sets to 0, and is audited with
// the old and new values.
func TestRoutes(t *testing.T) {
	log := &events{}
	l := &Limits{store: &memStore{}, cfg: Config{MaxUploadBytes: 200 << 20}}
	do := routes(t, Deps{Limits: l, Audit: log})

	code, out := do(http.MethodGet, "")
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, map[string]any{
		"value": float64(200 << 20), "source": SourceConfig, "unset_value": float64(200 << 20), "unset_source": SourceConfig,
		"min": float64(1 << 20), "max": float64(50 << 30), "config_key": "resources.managed.max_upload_bytes",
	}, limitOf(out, "max_upload_bytes"))
	assert.Equal(t, SourceDefault, limitOf(out, "extract_max_members")["source"])
	assert.NotContains(t, limitOf(out, "zip_max_bytes"), "config_key", "the zip limit has no key in the file")
	assert.NotContains(t, out, "updated_by")

	code, _ = do(http.MethodPut, `{"max_upload_bytes":20971520,"extract_max_members":7}`)
	require.Equal(t, http.StatusOK, code)
	code, out = do(http.MethodPut, `{"max_upload_bytes":31457280}`)
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, SourceSettings, limitOf(out, "max_upload_bytes")["source"])
	assert.InDelta(t, 7, out["extract_max_members"], 0, "a limit left out keeps what is saved")
	assert.Equal(t, "admin@example.com", out["updated_by"])
	require.Len(t, log.got, 2)
	assert.Equal(t, map[string]any{"max_upload_bytes": map[string]any{"from": int64(20 << 20), "to": int64(30 << 20)}}, log.got[1].Parameters)
	assert.Equal(t, "resource_settings_set", log.got[1].ToolName)
	assert.Equal(t, "admin@example.com", log.got[1].UserEmail)
	assert.True(t, log.got[1].Success)

	_, out = do(http.MethodPut, `{"max_upload_bytes":0}`)
	assert.Equal(t, SourceConfig, limitOf(out, "max_upload_bytes")["source"], "a cleared limit is the file's again")
}

// TestRoutes_OneOfTheArchivesLimits: a caller that sets one limit alone, as
// before #3520, is not held to the other; naming both holds them together with
// what a cleared one goes back to.
func TestRoutes_OneOfTheArchivesLimits(t *testing.T) {
	do := routes(t, Deps{Limits: &Limits{store: &memStore{}}})
	for _, tc := range []struct {
		body string
		want int
	}{
		{`{"extract_max_total_bytes":2097152}`, http.StatusOK},
		{`{"extract_max_total_bytes":0}`, http.StatusOK},
		{`{"extract_max_member_bytes":10737418240}`, http.StatusOK},
		{`{"extract_max_member_bytes":0,"extract_max_total_bytes":2097152}`, http.StatusBadRequest},
		{`{"extract_max_member_bytes":2097152,"extract_max_total_bytes":2097152}`, http.StatusOK},
	} {
		code, out := do(http.MethodPut, tc.body)
		assert.Equal(t, tc.want, code, "%s: %v", tc.body, out)
	}
}

// TestRoutes_Refusals: a limit out of range is refused with the range and
// saves nothing; so is a field that is not one of the limits.
func TestRoutes_Refusals(t *testing.T) {
	mem := &memStore{}
	log := &events{}
	do := routes(t, Deps{Limits: &Limits{store: mem}, Audit: log})
	for body, want := range map[string]string{
		`{"zip_max_bytes":10}`:                                                   "zip_max_bytes is 0 (not set here) or from 1 MB to 1 TB",
		`{"max_upload_bytes":-1}`:                                                "from 1 MB to 50 GB",
		`{"max_upload_bytes":53687091201}`:                                       "from 1 MB to 50 GB",
		`{"extract_max_members":500001}`:                                         "from 1 to 500,000",
		`{"extract_max_total_bytes":2199023255552}`:                              "from 1 MB to 1 TB",
		`{"extract_max_member_bytes":2097152,"extract_max_total_bytes":1048576}`: "all files together have to be at least as large as the largest file",
		`{"extract_max_ratio":1000000}`:                                          "not a JSON object of the Resources limits",
		`{"max_upload_bytes":"20 MB"}`:                                           "each a whole number",
		`nonsense`:                                                               "not a JSON object",
	} {
		code, out := do(http.MethodPut, body)
		assert.Equal(t, http.StatusBadRequest, code, body)
		assert.Contains(t, out["detail"], want, body)
	}
	assert.Nil(t, mem.saved)
	assert.Empty(t, log.got)
}

// TestRoutes_Failures: a failed read or save says so without the database's
// words, and a failed save is audited as one.
func TestRoutes_Failures(t *testing.T) {
	mem := &memStore{setErr: errors.New("db down")}
	log := &events{err: errors.New("audit down")}
	do := routes(t, Deps{Limits: &Limits{store: mem}, Audit: log})
	code, out := do(http.MethodPut, `{"zip_max_bytes":1048576}`)
	assert.Equal(t, http.StatusInternalServerError, code)
	assert.NotContains(t, out["detail"], "db down")
	require.Len(t, log.got, 1)
	assert.False(t, log.got[0].Success)
	assert.NotContains(t, log.got[0].ErrorMessage, "db down")

	mem.getErr = errors.New("db down")
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		code, _ = do(method, `{"zip_max_bytes":1048576}`)
		assert.Equal(t, http.StatusInternalServerError, code, method)
	}

	noAudit := routes(t, Deps{Limits: &Limits{store: &memStore{}}})
	code, _ = noAudit(http.MethodPut, `{"zip_max_bytes":1048576}`)
	assert.Equal(t, http.StatusOK, code)
}

// TestMount_NothingWithoutAGate: no administrator gate or no database mounts
// no route.
func TestMount_NothingWithoutAGate(t *testing.T) {
	open := func(h http.Handler) http.Handler { return h }
	for _, d := range []Deps{{Limits: &Limits{store: &memStore{}}}, {Wrap: open}, {Wrap: open, Limits: New(nil, Config{})}} {
		mux := http.NewServeMux()
		Mount(mux, d)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, Path, http.NoBody))
		assert.Equal(t, http.StatusNotFound, rec.Code)
	}
}
