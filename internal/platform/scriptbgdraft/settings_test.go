package scriptbgdraft

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptlive"
	"github.com/txn2/mcp-data-platform/internal/platform/settingsjson"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
)

// memLimits is a store of the limits in memory.
type memLimits struct {
	saved   *settingsjson.Stored[Limits]
	failGet error
}

func (m *memLimits) Get(context.Context) (settingsjson.Stored[Limits], error) {
	if m.failGet != nil {
		return settingsjson.Stored[Limits]{}, m.failGet
	}
	if m.saved == nil {
		return settingsjson.Stored[Limits]{}, settingsjson.ErrNotFound
	}
	return *m.saved, nil
}

func (m *memLimits) Set(_ context.Context, v Limits, author string) error {
	m.saved = &settingsjson.Stored[Limits]{Value: v, UpdatedBy: author, UpdatedAt: time.Now()}
	return nil
}

func limitsOf(store *memLimits, maxSeconds int) *Settings {
	return &Settings{store: store, cfg: Config{MaxSeconds: maxSeconds}}
}

// TestDecide_APersonaAllowedLongerDrafts holds #3246: a member of a persona
// allowed 300 runs 240 in the background, 900 is lowered to 300 naming the
// persona, and without a limit everyone else is held to 60.
func TestDecide_APersonaAllowedLongerDrafts(t *testing.T) {
	cfg := Config{MaxSeconds: 900}
	limit, background, note := cfg.Decide(240, false, 300*time.Second, "analyst")
	assert.Equal(t, 240*time.Second, limit)
	assert.True(t, background)
	assert.Empty(t, note)

	limit, background, note = cfg.Decide(900, false, 300*time.Second, "analyst")
	assert.Equal(t, 300*time.Second, limit)
	assert.True(t, background)
	assert.Equal(t, "timeout_seconds 900 was lowered to 300, the limit an administrator set for the analyst persona.", note)

	_, _, note = cfg.Decide(900, false, 300*time.Second, "analyst+viewer")
	assert.Equal(t, "timeout_seconds 900 was lowered to 300, the longest limit an administrator set for one of the personas analyst, viewer.", note)

	limit, background, note = cfg.Decide(240, false, 0, "viewer")
	assert.Equal(t, 60*time.Second, limit)
	assert.False(t, background)
	assert.Contains(t, note, "lowered to 60")

	limit, _, _ = Config{MaxSeconds: 200}.Decide(240, false, 300*time.Second, "analyst")
	assert.Equal(t, 200*time.Second, limit, "a persona's limit never passes scripts.draft.max_seconds")

	assert.Equal(t, 900*time.Second, cfg.Own(true, 0))
	assert.Equal(t, 300*time.Second, cfg.Own(false, 300*time.Second))
	assert.Equal(t, 60*time.Second, cfg.Own(false, 0))
}

func TestSettings_ForAPersona(t *testing.T) {
	store := &memLimits{}
	s := limitsOf(store, 600)
	assert.Zero(t, s.For(context.Background(), "analyst"), "nothing saved allows nothing")
	store.saved = &settingsjson.Stored[Limits]{Value: Limits{Personas: []PersonaLimit{{"analyst", 300}, {"data-eng", 900}}}}
	assert.Equal(t, 300*time.Second, s.For(context.Background(), "analyst"))
	assert.Equal(t, 600*time.Second, s.For(context.Background(), "data-eng"), "never past the ceiling")
	assert.Equal(t, 300*time.Second, s.For(context.Background(), "viewer+analyst"), "somebody with several personas gets the longest of theirs")
	assert.Equal(t, 600*time.Second, s.For(context.Background(), "analyst+data-eng"))
	assert.Zero(t, s.For(context.Background(), "viewer"))
	assert.Zero(t, s.For(context.Background(), ""))
	store.failGet = errors.New("down")
	assert.Zero(t, s.For(context.Background(), "analyst"), "a failed read allows nothing past the default")
	var none *Settings
	assert.Zero(t, none.For(context.Background(), "analyst"))
}

func TestLimits_Check(t *testing.T) {
	cases := map[string]Limits{
		"names a persona":                     {Personas: []PersonaLimit{{"", 120}}},
		"listed twice":                        {Personas: []PersonaLimit{{"a", 120}, {"a", 200}}},
		"more than the ceiling of 300 set by": {Personas: []PersonaLimit{{"a", 600}}},
		"remove the persona instead":          {Personas: []PersonaLimit{{"a", 60}}},
		"the persona gone does not exist":     {Personas: []PersonaLimit{{"gone", 120}}},
	}
	for want, v := range cases {
		err := v.check(300, Limits{}, func(name string) bool { return name != "gone" })
		require.Error(t, err, want)
		assert.Contains(t, err.Error(), want)
	}
	assert.NoError(t, Limits{Personas: []PersonaLimit{{"a", 300}, {"b", 61}}}.check(300, Limits{}, func(string) bool { return true }))
}

func TestLimitsRoutes(t *testing.T) {
	store := &memLimits{}
	mux := http.NewServeMux()
	RegisterSettings(mux, func(h http.Handler) http.Handler { return h }, limitsOf(store, 300), func(*http.Request) string { return "admin@example.com" }, func(name string) bool { return name != "weekend" })
	do := func(r *http.Request) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	got := do(httptest.NewRequestWithContext(context.Background(), http.MethodGet, draftLimitsPath, http.NoBody))
	require.Equal(t, http.StatusOK, got.Code)
	assert.JSONEq(t, `{"personas":[],"max_seconds":300,"default_seconds":60,"per_person":2,"per_replica":4,"unknown_personas":[]}`, got.Body.String())

	put := func(ctx context.Context, body string) *httptest.ResponseRecorder {
		return do(httptest.NewRequestWithContext(ctx, http.MethodPut, draftLimitsPath, strings.NewReader(body)))
	}
	got = put(context.Background(), `{"personas":[{"persona":"data-eng","seconds":600}]}`)
	assert.Equal(t, http.StatusBadRequest, got.Code)
	assert.Contains(t, got.Body.String(), "600 seconds is more than the ceiling of 300 set by scripts.draft.max_seconds")
	assert.Nil(t, store.saved, "a refused write saves nothing")

	got = put(selfcall.MarkTool(context.Background()), `{"personas":[{"persona":"analyst","seconds":300}]}`)
	assert.Equal(t, http.StatusForbidden, got.Code, "an agent cannot raise its own limit")
	assert.Nil(t, store.saved)

	got = put(context.Background(), `{"personas":[{"persona":"data-eng","seconds":200},{"persona":"analyst","seconds":300}]}`)
	require.Equal(t, http.StatusOK, got.Code, got.Body.String())
	assert.Contains(t, got.Body.String(), `"personas":[{"persona":"analyst","seconds":300},{"persona":"data-eng","seconds":200}]`)
	assert.Contains(t, got.Body.String(), `"updated_by":"admin@example.com"`)

	// The ceiling was lowered and a persona deleted since: both are shown, stay
	// as they are, and do not keep the others from being saved.
	store.saved.Value = Limits{Personas: []PersonaLimit{{"analyst", 900}, {"weekend", 200}}}
	got = put(context.Background(), `{"personas":[{"persona":"analyst","seconds":900},{"persona":"weekend","seconds":200},{"persona":"data-eng","seconds":100}]}`)
	require.Equal(t, http.StatusOK, got.Code, got.Body.String())
	assert.Contains(t, got.Body.String(), `"unknown_personas":["weekend"]`)
	got = put(context.Background(), `{"personas":[{"persona":"weekend","seconds":300}]}`)
	assert.Equal(t, http.StatusBadRequest, got.Code)
	assert.Contains(t, got.Body.String(), "the persona weekend does not exist")

	assert.Equal(t, http.StatusBadRequest, put(context.Background(), `nope`).Code)
	store.failGet = errors.New("down")
	assert.Equal(t, http.StatusInternalServerError, do(httptest.NewRequestWithContext(context.Background(), http.MethodGet, draftLimitsPath, http.NoBody)).Code)

	RegisterSettings(http.NewServeMux(), nil, nil, nil, nil) // no wrap, no settings: nothing mounted
	assert.Nil(t, NewSettings(nil, Config{}))
}

// TestAPersonHasAtMostTwoBackgroundDrafts: a third running draft is refused
// naming the bound, and counts nothing on the replica.
func TestAPersonHasAtMostTwoBackgroundDrafts(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	launcher := NewLauncher(NewStore(db), Config{MaxSeconds: 600})
	mock.ExpectBegin()
	mock.ExpectExec("SELECT pg_advisory_xact_lock").WithArgs("pat@example.com").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("DELETE FROM script_draft_runs").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("SELECT COUNT").WithArgs("pat@example.com", graceInterval).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(PerPerson))
	mock.ExpectRollback()
	_, err = launcher.Start(context.Background(), "pat@example.com", "flow", time.Minute, nil)
	require.ErrorIs(t, err, ErrTooMany)
	assert.Contains(t, err.Error(), "you have 2 background drafts running")
	assert.Zero(t, launcher.active.Load())
	require.NoError(t, mock.ExpectationsWereMet(), "counted and refused under the owner's lock, nothing inserted")
}

// TestCancel_OwnDraftsOnly: the owner stops their running draft, another
// person's is not found, and an ended one says so.
func TestCancel_OwnDraftsOnly(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	launcher := NewLauncher(NewStore(db), Config{})
	future := time.Now().Add(time.Hour)

	mock.ExpectQuery("FROM script_draft_runs WHERE id").WillReturnRows(rows(StatusRunning, future, nil))
	mock.ExpectExec("SET status = 'canceled'").WithArgs("dpx_1", "jane@example.com").WillReturnResult(sqlmock.NewResult(0, 1))
	out, ok, err := launcher.Cancel(context.Background(), "dpx_1", "jane@example.com")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, StatusCanceled, out["status"])

	mock.ExpectQuery("FROM script_draft_runs WHERE id").WillReturnRows(rows(StatusRunning, future, nil))
	_, ok, err = launcher.Cancel(context.Background(), "dpx_1", "bob@example.com")
	assert.True(t, ok)
	require.ErrorIs(t, err, ErrNotFound, "another person's draft is not there")

	mock.ExpectQuery("FROM script_draft_runs WHERE id").WillReturnRows(rows(StatusSucceeded, future, time.Now()))
	mock.ExpectExec("SET status = 'canceled'").WillReturnResult(sqlmock.NewResult(0, 0))
	out, _, err = launcher.Cancel(context.Background(), "dpx_1", "jane@example.com")
	require.NoError(t, err)
	assert.Equal(t, StatusSucceeded, out["status"])

	mock.ExpectQuery("FROM script_draft_runs WHERE id").WillReturnRows(rows(StatusRunning, future, nil))
	mock.ExpectExec("SET status = 'canceled'").WillReturnError(errors.New("down"))
	_, _, err = launcher.Cancel(context.Background(), "dpx_1", "jane@example.com")
	require.Error(t, err)
	mock.ExpectQuery("FROM script_draft_runs WHERE id").WillReturnRows(rows(StatusRunning, future, nil))
	mock.ExpectExec("SET status = 'canceled'").WillReturnResult(sqlmock.NewErrorResult(errors.New("no count")))
	_, _, err = launcher.Cancel(context.Background(), "dpx_1", "jane@example.com")
	require.Error(t, err)

	mock.ExpectQuery("FROM script_draft_runs WHERE id").WillReturnError(errors.New("down"))
	_, ok, err = launcher.Cancel(context.Background(), "dpx_1", "jane@example.com")
	assert.True(t, ok)
	require.Error(t, err)

	mock.ExpectQuery("FROM script_draft_runs WHERE id").WillReturnRows(rows(StatusRunning, future, nil))
	mock.ExpectExec("SET status = 'canceled'").WillReturnResult(sqlmock.NewResult(0, 1))
	out, ok = launcher.CancelOwn(context.Background(), "dpx_1", "jane@example.com")
	assert.True(t, ok)
	assert.Equal(t, StatusCanceled, out["status"])
	mock.ExpectQuery("FROM script_draft_runs WHERE id").WillReturnError(errors.New("down"))
	_, ok = launcher.CancelOwn(context.Background(), "dpx_1", "jane@example.com")
	assert.False(t, ok, "a failed read is cancel_run's to answer")

	mock.ExpectQuery("FROM script_draft_runs WHERE id").WillReturnRows(sqlmock.NewRows(draftCols))
	_, ok, _ = launcher.Cancel(context.Background(), "run_1", "jane@example.com")
	assert.False(t, ok, "a run id no draft has is cancel_run's own")
	var none *Launcher
	_, ok, _ = none.Cancel(context.Background(), "dpx_1", "jane@example.com")
	assert.False(t, ok)
	assert.Equal(t, 60*time.Second, none.Own(context.Background(), true, ""))
	_, ok = none.CancelOwn(context.Background(), "dpx_1", "jane@example.com")
	assert.False(t, ok)
}

// TestAReportOfACanceledDraftStopsIt: a report that finds the draft no
// longer running stops it.
func TestAReportOfACanceledDraftStopsIt(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	launcher := NewLauncher(NewStore(db), Config{})
	mock.ExpectExec("UPDATE script_draft_runs SET log").WillReturnResult(sqlmock.NewResult(0, 0))
	stopped := false
	require.NoError(t, launcher.report(context.Background(), "dpx_1", newLive(), func() { stopped = true }))
	assert.True(t, stopped)
	assert.Equal(t, 300*time.Second, NewLauncher(NewStore(db), Config{MaxSeconds: 600}).
		WithSettings(limitsOf(&memLimits{saved: &settingsjson.Stored[Limits]{Value: Limits{Personas: []PersonaLimit{{"analyst", 300}}}}}, 600)).
		Own(context.Background(), false, "analyst"))
}

func newLive() *scriptlive.Live { return scriptlive.New(1024, 1024) }
