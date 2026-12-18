package runlooked

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// kept is one run and its script.
type kept struct {
	run       *script.Run
	sc        *script.Script
	runErr    error
	scriptErr error
}

func (k kept) GetRun(context.Context, string) (*script.Run, error) {
	if k.runErr != nil {
		return nil, k.runErr
	}
	out := *k.run
	return &out, nil
}

func (k kept) GetByID(context.Context, string) (*script.Script, error) { return k.sc, k.scriptErr }

func failedRun() kept {
	return kept{
		run: &script.Run{ID: "run_a", ScriptID: "script_a", Status: script.RunStatusFailed, RequestedBy: "asked@example.com"},
		sc:  &script.Script{ID: "script_a", Name: "refresh-inventory", OwnerEmail: "jane@example.com"},
	}
}

// service is the service over k with the write expected to answer at, and not
// expected at all when at is zero.
func service(t *testing.T, k kept, note string, at time.Time) *Service {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() {
		assert.NoError(t, mock.ExpectationsWereMet())
		_ = db.Close()
	})
	if !at.IsZero() {
		mock.ExpectQuery(regexp.QuoteMeta(lookedSQL)).WithArgs("run_a", "jane@example.com", note).
			WillReturnRows(sqlmock.NewRows([]string{"looked_at"}).AddRow(at))
	}
	return New(db, k, k)
}

func request(may bool, note string) Request {
	return Request{RunID: "run_a", Note: note, By: "jane@example.com", May: func(*script.Script) bool { return may }}
}

func TestMark_RecordsWhoWhenAndTheNote(t *testing.T) {
	at := time.Date(2026, 12, 17, 9, 24, 0, 0, time.UTC)
	s := service(t, failedRun(), "Split it by warehouse.", at)

	out, refusal := s.Answer(t.Context(), request(true, "  Split it\x00 by warehouse.\n"))

	require.Empty(t, refusal)
	assert.Equal(t, "refresh-inventory", out["name"])
	assert.Equal(t, "failed", out["status"])
	assert.Equal(t, at, out["looked_at"])
	assert.Equal(t, "jane@example.com", out["looked_by"])
	assert.Equal(t, "Split it by warehouse.", out["looked_note"])
}

func TestMark_Refusals(t *testing.T) {
	succeeded := failedRun()
	succeeded.run.Status = script.RunStatusSucceeded
	orphan := failedRun()
	orphan.sc = nil
	missing := failedRun()
	missing.runErr = script.ErrRunNotFound
	asked := request(false, "x")
	asked.By = "asked@example.com"
	visible := request(false, "x")
	visible.Visible = true
	elsewhere := request(true, "x")
	elsewhere.ScriptID = "script_b"

	for name, tc := range map[string]struct {
		k    kept
		req  Request
		want error
	}{
		"no note":                       {failedRun(), request(true, " \n "), ErrNote},
		"a note past the bound":         {failedRun(), request(true, strings.Repeat("é", MaxNote+1)), ErrNote},
		"no such run":                   {missing, request(true, "x"), ErrNotFound},
		"its script is gone":            {orphan, request(true, "x"), ErrNotFound},
		"a run of another script":       {failedRun(), elsewhere, ErrNotFound},
		"a run that did not fail":       {succeeded, request(true, "x"), ErrNotFailed},
		"somebody who cannot change it": {failedRun(), request(false, "x"), ErrNotFound},
		"who asked for the run":         {failedRun(), asked, ErrForbidden},
		"a reader shown the run":        {failedRun(), visible, ErrForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := service(t, tc.k, "", time.Time{}).Mark(t.Context(), tc.req)
			require.ErrorIs(t, err, tc.want)
			assert.True(t, Refused(err))
		})
	}
}

func TestMark_ANoteAtTheBoundIsKept(t *testing.T) {
	note := strings.Repeat("é", MaxNote)
	_, _, err := service(t, failedRun(), note, time.Now()).Mark(t.Context(), request(true, note))
	require.NoError(t, err)
}

// TestMark_TheStoreFailing is the platform's failure: the caller is told only
// that it failed.
func TestMark_TheStoreFailing(t *testing.T) {
	runs, scripts := failedRun(), failedRun()
	runs.runErr = errors.New("host=db password=x: down")
	scripts.scriptErr = runs.runErr
	for _, k := range []kept{runs, scripts} {
		_, refusal := service(t, k, "", time.Time{}).Answer(t.Context(), request(true, "x"))
		assert.Equal(t, "failed to record the run as looked at", refusal)
	}

	for want, dbErr := range map[string]error{"failed to record the run as looked at": runs.runErr} {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		mock.ExpectQuery(regexp.QuoteMeta(lookedSQL)).WillReturnError(dbErr)
		_, refusal := New(db, failedRun(), failedRun()).Answer(t.Context(), request(true, "x"))
		assert.Equal(t, want, refusal)
		_ = db.Close()
	}

	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	mock.ExpectQuery(regexp.QuoteMeta(lookedSQL)).WillReturnRows(sqlmock.NewRows([]string{"looked_at"}))
	_, refusal := New(db, failedRun(), failedRun()).Answer(t.Context(), request(true, "x"))
	assert.Equal(t, ErrNotFailed.Error(), refusal, "a run that stopped being failed under the read")
}

func TestMark_WithNowhereToKeepIt(t *testing.T) {
	assert.Nil(t, New(nil, failedRun(), failedRun()))
	_, refusal := (*Service)(nil).Answer(t.Context(), request(true, "x"))
	assert.Equal(t, ErrOff.Error(), refusal)
}

func TestFields_OfARunNobodyLookedAt(t *testing.T) {
	out := map[string]any{}
	Fields(out, nil)
	assert.Empty(t, out)
	Fields(out, &runstate.Looked{By: "jane@example.com"})
	assert.Len(t, out, 3)
}

func TestProperties_StateTheNotesLimit(t *testing.T) {
	note, ok := Properties()["note"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "string", note["type"])
	assert.Contains(t, note["description"], Command)
	assert.Contains(t, note["description"], strconv.Itoa(MaxNote))
}
