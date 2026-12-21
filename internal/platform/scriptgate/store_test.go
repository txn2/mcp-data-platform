package scriptgate

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/runwait"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

func mocked(t *testing.T) (*PostgresStore, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return NewStore(db), mock
}

func TestStoreHeld(t *testing.T) {
	columns := []string{"file_kind", "file_id", "version", "size_bytes", "mime_type", "bucket", "object_key"}
	s, mock := mocked(t)
	mock.ExpectQuery("FROM script_run_files f").WithArgs("sr_1").WillReturnRows(sqlmock.NewRows(columns).
		AddRow("resource", "r1", 7, 48, "text/csv", "", "resources/r1/7").AddRow("asset", "a1", 2, 9, "text/html", "portal", "a1/2"))
	held, err := s.Held(context.Background(), "sr_1")
	require.NoError(t, err)
	assert.Equal(t, []Held{
		{Kind: "resource", ID: "r1", At: producedby.HeldVersion{Version: 7, SizeBytes: 48, ContentType: "text/csv", Key: "resources/r1/7"}},
		{Kind: "asset", ID: "a1", At: producedby.HeldVersion{Version: 2, SizeBytes: 9, ContentType: "text/html", Bucket: "portal", Key: "a1/2"}},
	}, held)

	mock.ExpectQuery("FROM script_run_files f").WillReturnRows(sqlmock.NewRows(columns).AddRow("asset", "a1", 2, nil, nil, nil, nil))
	_, err = s.Held(context.Background(), "sr_1")
	var gone *GoneError
	require.ErrorAs(t, err, &gone, "a held version whose row is gone is never read as another")

	mock.ExpectQuery("FROM script_run_files f").WillReturnError(errors.New("down"))
	_, err = s.Held(context.Background(), "sr_1")
	require.ErrorContains(t, err, "held to: down")
	mock.ExpectQuery("FROM script_run_files f").WillReturnRows(sqlmock.NewRows([]string{"x"}).AddRow(1))
	_, err = s.Held(context.Background(), "sr_1")
	require.Error(t, err)
	mock.ExpectQuery("FROM script_run_files f").WillReturnRows(sqlmock.NewRows(columns).
		AddRow("asset", "a1", 2, 9, "text/html", "portal", "a1/2").RowError(0, errors.New("cut")))
	_, err = s.Held(context.Background(), "sr_1")
	require.ErrorContains(t, err, "cut")
}

func TestStoreHoldAndVersion(t *testing.T) {
	s, mock := mocked(t)
	mock.ExpectExec("INSERT INTO script_run_files").WithArgs("sr_1", "resource", "r1", 7).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.Hold(context.Background(), "sr_1", "resource", "r1", 7))
	mock.ExpectExec("INSERT INTO script_run_files").WillReturnError(errors.New("down"))
	require.ErrorContains(t, s.Hold(context.Background(), "sr_1", "resource", "r1", 7), "down")

	columns := []string{"version", "size_bytes", "mime_type", "bucket", "object_key", "sha256", "saved_by", "saved_at", "name"}
	at := time.Unix(1_700_000_000, 0)
	mock.ExpectQuery("FROM file_versions").WithArgs("resource", "r1", 7).
		WillReturnRows(sqlmock.NewRows(columns).AddRow(7, 48, "text/csv", "", "k", "41d0", owner, at, "locations.csv"))
	row, kept, err := s.Version(context.Background(), "resource", "r1", 7)
	require.NoError(t, err)
	assert.True(t, kept)
	assert.Equal(t, Row{At: producedby.HeldVersion{Version: 7, SizeBytes: 48, ContentType: "text/csv", Key: "k"}, Name: "locations.csv", SHA256: "41d0", SavedBy: owner, SavedAt: at}, row)

	mock.ExpectQuery("FROM file_versions").WillReturnRows(sqlmock.NewRows(columns))
	_, kept, err = s.Version(context.Background(), "resource", "r1", 7)
	require.NoError(t, err)
	assert.False(t, kept)
	mock.ExpectQuery("FROM file_versions").WillReturnError(errors.New("down"))
	_, _, err = s.Version(context.Background(), "resource", "r1", 7)
	require.ErrorContains(t, err, "down")
}

// recorder is an exporter that also records what an export tool wrote.
type recorder struct {
	*world
	outputs []script.RunOutput
}

func (r *recorder) RecordToolOutput(_ context.Context, out script.RunOutput) {
	r.outputs = append(r.outputs, out)
}

// TestPassesThrough: what the wrappers do not follow still reaches what they
// wrap.
func TestPassesThrough(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	rec := &recorder{world: w}
	wrapped := (&wrote{p: &Pass{m: w.m, watched: true}, unknown: map[string]bool{}}).over(scriptrun.Options{Caller: w, Exporter: rec})
	outputs, ok := wrapped.Exporter.(scriptrun.ToolOutputRecorder)
	require.True(t, ok)
	outputs.RecordToolOutput(ctx, script.RunOutput{Name: "x"})
	assert.Len(t, rec.outputs, 1)
	declarer, ok := wrapped.Caller.(scriptrun.ReadOnlyDeclarer)
	require.True(t, ok)
	readOnly, known := declarer.DeclaresReadOnly(ctx, "vendor__read")
	assert.True(t, readOnly && known)
	bare := &caller{next: callerFunc(nil)}
	_, known = bare.DeclaresReadOnly(ctx, "vendor__read")
	assert.False(t, known)
	(&exporter{next: w}).RecordToolOutput(ctx, script.RunOutput{})
}

type callerFunc func()

func (callerFunc) CallTool(context.Context, string, map[string]any) (map[string]any, error) {
	return map[string]any{}, nil
}

// TestAsksTwice lists a file once, with what it came to last.
func TestAsksTwice(t *testing.T) {
	w := newWorld(t)
	w.approve(stores, 7)
	w.approve(sheet, 2)
	r := firstRun()
	r.Data = map[string]any{"reference": sheet, "version": 2}
	res := w.run(r, `def main():
    platform.require_approved("mcp:resource:r1")
    platform.require_approved("mcp:asset:a1")
    platform.require_approved("mcp:resource:r1")
`)
	require.Equal(t, script.RunStatusSucceeded, res.Status, res.Error)
	assert.Equal(t, []runwait.File{
		{Reference: stores, Name: "locations.csv", Version: 7, Approved: true}, {Reference: sheet, Name: "locations.csv", Version: 2, Approved: true},
	}, res.Metrics.Files)
}
