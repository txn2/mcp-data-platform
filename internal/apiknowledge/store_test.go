package apiknowledge

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
)

var now = time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)

func mockDB(t *testing.T) (*sql.DB, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db, mock
}

var sourceCols = []string{
	"catalog_id", "url", "hold_changes", "refresh_interval_seconds", "etag", "vendor_name", "entry_slug",
	"next_check_at", "last_checked_at", "last_result", "last_error", "last_applied_at", "updated_by", "updated_at",
}

func sourceRow(rows *sqlmock.Rows) *sqlmock.Rows {
	return rows.AddRow("vectorline", "https://kb.example/vl.zip?key=k", true, 86400, `"v1"`, "Vectorline", "overview",
		now, now, ResultApplied, "", now, "ana@example.com", now)
}

func automationRows() *sqlmock.Rows {
	return sqlmock.NewRows([]string{"catalog_id", "name", "version", "kind", "description", "source", "params", "recordings", "current", "created_at"})
}

var changeCols = []string{"id", "catalog_id", "status", "trigger_kind", "report", "created_by", "created_at", "decided_by", "decided_at"}

func TestStore_Sources(t *testing.T) {
	ctx := context.Background()
	db, mock := mockDB(t)
	s := &Store{DB: db}

	mock.ExpectQuery("FROM api_catalog_knowledge WHERE catalog_id").WithArgs("vectorline").WillReturnRows(sourceRow(sqlmock.NewRows(sourceCols)))
	src, err := s.Get(ctx, "vectorline")
	require.NoError(t, err)
	assert.True(t, src.Hold)
	assert.Equal(t, now, *src.LastAppliedAt)

	mock.ExpectQuery("FROM api_catalog_knowledge WHERE catalog_id").WillReturnRows(sqlmock.NewRows(sourceCols))
	_, err = s.Get(ctx, "none")
	require.ErrorIs(t, err, ErrNotFound)
	mock.ExpectQuery("FROM api_catalog_knowledge WHERE catalog_id").WillReturnError(errDown)
	_, err = s.Get(ctx, "x")
	require.ErrorIs(t, err, errDown)

	mock.ExpectQuery("FROM api_catalog_knowledge ORDER BY").WillReturnRows(sourceRow(sqlmock.NewRows(sourceCols)))
	all, err := s.Sources(ctx)
	require.NoError(t, err)
	assert.Len(t, all, 1)
	mock.ExpectQuery("FROM api_catalog_knowledge ORDER BY").WillReturnError(errDown)
	_, err = s.Sources(ctx)
	require.ErrorIs(t, err, errDown)
	mock.ExpectQuery("FROM api_catalog_knowledge ORDER BY").WillReturnRows(sqlmock.NewRows([]string{"catalog_id"}).AddRow("x"))
	_, err = s.Sources(ctx)
	require.Error(t, err, "a row that does not scan")

	u := "https://kb.example/new.zip"
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT updated_by, updated_at FROM api_catalog_knowledge").WillReturnRows(sqlmock.NewRows([]string{"updated_by", "updated_at"}).AddRow("ana@example.com", now))
	mock.ExpectExec("INSERT INTO api_catalog_knowledge").WithArgs("vectorline", sql.NullString{String: u, Valid: true}, false, 3600, "ana@example.com").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, s.Put(ctx, "vectorline", Settings{URL: &u, Interval: 3600}, "ana@example.com"))
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT updated_by, updated_at FROM api_catalog_knowledge").WillReturnRows(sqlmock.NewRows([]string{"updated_by", "updated_at"}).AddRow("ana@example.com", now))
	mock.ExpectRollback()
	var stale *basedon.StaleError
	require.ErrorAs(t, s.Put(basedon.With(ctx, "1"), "vectorline", Settings{}, "ben@example.com"), &stale, "changed since the page was read")
	assert.Equal(t, "ana@example.com", stale.By)
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT updated_by, updated_at FROM api_catalog_knowledge").WillReturnRows(sqlmock.NewRows([]string{"updated_by", "updated_at"}).AddRow("ana@example.com", now))
	mock.ExpectExec("INSERT INTO api_catalog_knowledge").WithArgs("vectorline", sql.NullString{}, true, 0, "").WillReturnError(errDown)
	mock.ExpectRollback()
	require.ErrorIs(t, s.Put(ctx, "vectorline", Settings{Hold: true}, ""), errDown, "a nil URL keeps the stored one")

	mock.ExpectQuery("SELECT catalog_id FROM api_catalog_knowledge").WillReturnRows(sqlmock.NewRows([]string{"catalog_id"}).AddRow("a").AddRow("b"))
	due, err := s.Due(ctx, now)
	require.NoError(t, err)
	assert.Equal(t, []string{"a", "b"}, due)
	mock.ExpectQuery("SELECT catalog_id FROM api_catalog_knowledge").WillReturnError(errDown)
	_, err = s.Due(ctx, now)
	require.ErrorIs(t, err, errDown)

	tag := `"v2"`
	mock.ExpectExec("UPDATE api_catalog_knowledge SET last_checked_at").
		WithArgs("vectorline", ResultApplied, "", sql.NullString{String: tag, Valid: true}, "Vectorline", "overview", true).
		WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.Record(ctx, "vectorline", Outcome{Result: ResultApplied, ETag: &tag, Vendor: "Vectorline", Entry: "overview", Applied: true}))
	mock.ExpectExec("UPDATE api_catalog_knowledge SET last_checked_at").WillReturnError(errDown)
	require.ErrorIs(t, s.Record(ctx, "vectorline", Outcome{}), errDown)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_DeleteAndItems(t *testing.T) {
	ctx := context.Background()
	db, mock := mockDB(t)
	s := &Store{DB: db}

	mock.ExpectBegin()
	mock.ExpectQuery("SELECT updated_by, updated_at FROM api_catalog_knowledge").WillReturnRows(sqlmock.NewRows([]string{"updated_by", "updated_at"}).AddRow("ana@example.com", now))
	mock.ExpectExec("DELETE FROM api_catalog_knowledge WHERE").WithArgs("vectorline").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("DELETE FROM api_catalog_knowledge_items").WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectExec("SET status = 'discarded'").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("UPDATE vendor_automations SET current = FALSE").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	removed, err := s.Delete(ctx, "vectorline")
	require.NoError(t, err)
	assert.True(t, removed)

	mock.ExpectBegin()
	mock.ExpectQuery("SELECT updated_by, updated_at FROM api_catalog_knowledge").WillReturnRows(sqlmock.NewRows([]string{"updated_by", "updated_at"}).AddRow("ana@example.com", now))
	mock.ExpectExec("DELETE FROM api_catalog_knowledge WHERE").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("DELETE FROM api_catalog_knowledge_items").WillReturnError(errDown)
	mock.ExpectRollback()
	_, err = s.Delete(ctx, "vectorline")
	require.ErrorIs(t, err, errDown)
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT updated_by, updated_at FROM api_catalog_knowledge").WillReturnRows(sqlmock.NewRows([]string{"updated_by", "updated_at"}).AddRow("ana@example.com", now))
	mock.ExpectExec("DELETE FROM api_catalog_knowledge WHERE").WillReturnError(errDown)
	mock.ExpectRollback()
	_, err = s.Delete(ctx, "vectorline")
	require.ErrorIs(t, err, errDown)
	mock.ExpectBegin().WillReturnError(errDown)
	_, err = s.Delete(ctx, "vectorline")
	require.ErrorIs(t, err, errDown)

	mock.ExpectBegin()
	mock.ExpectExec("DELETE FROM api_catalog_knowledge_items").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("INSERT INTO api_catalog_knowledge_items").WithArgs("vectorline", KindPage, "limits", StatusHeld, "why").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, s.ReplaceItems(ctx, "vectorline", []Item{{Kind: KindPage, Name: "limits", Status: StatusHeld, Reason: "why"}}))
	mock.ExpectBegin()
	mock.ExpectExec("DELETE FROM api_catalog_knowledge_items").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("INSERT INTO api_catalog_knowledge_items").WillReturnError(errDown)
	mock.ExpectRollback()
	require.ErrorIs(t, s.ReplaceItems(ctx, "vectorline", []Item{{}}), errDown)
	mock.ExpectBegin()
	mock.ExpectExec("DELETE FROM api_catalog_knowledge_items").WillReturnError(errDown)
	mock.ExpectRollback()
	require.ErrorIs(t, s.ReplaceItems(ctx, "vectorline", nil), errDown)
	mock.ExpectBegin().WillReturnError(errDown)
	require.ErrorIs(t, s.ReplaceItems(ctx, "vectorline", nil), errDown)

	mock.ExpectQuery("FROM api_catalog_knowledge_items").WillReturnRows(sqlmock.NewRows([]string{"kind", "name", "status", "reason"}).
		AddRow(KindPage, "limits", StatusServing, ""))
	items, err := s.Items(ctx, "vectorline")
	require.NoError(t, err)
	assert.Equal(t, []Item{{Kind: KindPage, Name: "limits", Status: StatusServing}}, items)
	mock.ExpectQuery("FROM api_catalog_knowledge_items").WillReturnError(errDown)
	_, err = s.Items(ctx, "vectorline")
	require.ErrorIs(t, err, errDown)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_Changes(t *testing.T) {
	ctx := context.Background()
	db, mock := mockDB(t)
	s := &Store{DB: db}
	report := Report{Pages: []ItemChange{{Name: "limits", Change: Added}}}
	arc := &Archive{Vendor: "Vectorline", Entry: "overview", Recordings: map[string][]byte{"r1": []byte("rec")}}

	mock.ExpectBegin()
	mock.ExpectExec("SET status = 'superseded'").WithArgs("vectorline").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO api_catalog_knowledge_changes").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	id, err := s.AddChange(ctx, Change{Catalog: "vectorline", Status: ChangePending, Trigger: TriggerManual, Report: report}, arc, `"v2"`)
	require.NoError(t, err)
	assert.Contains(t, id, "kc_")

	mock.ExpectBegin()
	mock.ExpectExec("SET status = 'superseded'").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("INSERT INTO api_catalog_knowledge_changes").WillReturnError(errDown)
	mock.ExpectRollback()
	_, err = s.AddChange(ctx, Change{Catalog: "vectorline"}, nil, "")
	require.ErrorIs(t, err, errDown)
	mock.ExpectBegin()
	mock.ExpectExec("SET status = 'superseded'").WillReturnError(errDown)
	mock.ExpectRollback()
	_, err = s.AddChange(ctx, Change{Catalog: "vectorline"}, nil, "")
	require.ErrorIs(t, err, errDown)
	mock.ExpectBegin().WillReturnError(errDown)
	_, err = s.AddChange(ctx, Change{Catalog: "vectorline"}, nil, "")
	require.ErrorIs(t, err, errDown)

	reportJSON, err := json.Marshal(report)
	require.NoError(t, err)
	mock.ExpectQuery("FROM api_catalog_knowledge_changes").WithArgs("vectorline", 50).WillReturnRows(sqlmock.NewRows(changeCols).
		AddRow("kc_1", "vectorline", ChangeApplied, TriggerSchedule, reportJSON, "", now, "ana@example.com", now))
	hist, err := s.History(ctx, "vectorline", 50)
	require.NoError(t, err)
	require.Len(t, hist, 1)
	assert.Equal(t, report, hist[0].Report)
	assert.Equal(t, now, *hist[0].DecidedAt)
	mock.ExpectQuery("FROM api_catalog_knowledge_changes").WillReturnError(errDown)
	_, err = s.History(ctx, "vectorline", 50)
	require.ErrorIs(t, err, errDown)
	mock.ExpectQuery("FROM api_catalog_knowledge_changes").WillReturnRows(sqlmock.NewRows(changeCols).
		AddRow("kc_1", "vectorline", ChangeApplied, TriggerSchedule, []byte("{"), "", now, "", nil))
	_, err = s.History(ctx, "vectorline", 50)
	require.Error(t, err, "a report that does not parse")

	arcJSON, err := json.Marshal(arc)
	require.NoError(t, err)
	mock.ExpectQuery("status = 'pending'").WillReturnRows(sqlmock.NewRows(append(changeCols, "pending", "pending_etag")).
		AddRow("kc_2", "vectorline", ChangePending, TriggerManual, reportJSON, "", now, "", nil, arcJSON, `"v2"`))
	c, err := s.Pending(ctx, "vectorline")
	require.NoError(t, err)
	assert.Equal(t, "kc_2", c.ID)
	assert.Equal(t, []byte("rec"), c.Held.Recordings["r1"], "the held archive round-trips")
	assert.Equal(t, `"v2"`, c.HeldETag)
	mock.ExpectQuery("status = 'pending'").WillReturnRows(sqlmock.NewRows(append(changeCols, "pending", "pending_etag")))
	_, err = s.Pending(ctx, "vectorline")
	require.ErrorIs(t, err, ErrNotFound)
	mock.ExpectQuery("status = 'pending'").WillReturnError(errDown)
	_, err = s.Pending(ctx, "vectorline")
	require.ErrorIs(t, err, errDown)
	mock.ExpectQuery("status = 'pending'").WillReturnRows(sqlmock.NewRows(append(changeCols, "pending", "pending_etag")).
		AddRow("kc_2", "vectorline", ChangePending, TriggerManual, reportJSON, "", now, "", nil, []byte("{"), ""))
	_, err = s.Pending(ctx, "vectorline")
	require.Error(t, err)

	waits := func() *sqlmock.Rows {
		return sqlmock.NewRows(append(changeCols, "pending", "pending_etag")).
			AddRow("kc_2", "vectorline", ChangePending, TriggerManual, reportJSON, "", now, "", nil, []byte("{}"), "")
	}
	yes := Verdict{Status: ChangeApplied, By: "ana@example.com"}
	mock.ExpectBegin()
	mock.ExpectQuery("status = 'pending' FOR UPDATE").WillReturnRows(waits())
	mock.ExpectExec("UPDATE api_catalog_knowledge_changes SET status = \\$2").WithArgs("kc_2", ChangeApplied, "ana@example.com").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, s.Decide(ctx, "vectorline", "kc_2", yes, nil))
	mock.ExpectBegin()
	mock.ExpectQuery("status = 'pending' FOR UPDATE").WillReturnRows(waits())
	mock.ExpectRollback()
	require.ErrorIs(t, s.Decide(ctx, "vectorline", "", yes, func(*Change) error { return errDown }), errDown, "what could not be applied still waits")
	mock.ExpectBegin()
	mock.ExpectQuery("status = 'pending' FOR UPDATE").WillReturnRows(waits())
	mock.ExpectExec("UPDATE api_catalog_knowledge_changes SET status = \\$2").WillReturnError(errDown)
	mock.ExpectRollback()
	require.ErrorIs(t, s.Decide(ctx, "vectorline", "", yes, nil), errDown)
	mock.ExpectBegin()
	mock.ExpectQuery("status = 'pending' FOR UPDATE").WillReturnError(errDown)
	mock.ExpectRollback()
	require.ErrorIs(t, s.Decide(ctx, "vectorline", "kc_2", yes, nil), errDown)
	mock.ExpectBegin().WillReturnError(errDown)
	require.ErrorIs(t, s.Decide(ctx, "vectorline", "kc_2", yes, nil), errDown)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_Automations(t *testing.T) {
	ctx := context.Background()
	db, mock := mockDB(t)
	s := &Store{DB: db}
	params := []byte(`[{"name":"connection","type":"connection","required":true}]`)

	mock.ExpectQuery("WHERE current AND catalog_id = ANY").WillReturnRows(automationRows().
		AddRow("vectorline", "embed", 2, KindTemplate, "Embeds.", "def main():\n    pass\n", params, []byte(`{"r1":"cmVj"}`), true, now))
	cur, err := s.CurrentAutomations(ctx, []string{"vectorline"})
	require.NoError(t, err)
	require.Len(t, cur, 1)
	assert.Equal(t, "connection", cur[0].Params[0].Name)
	assert.Equal(t, []byte("rec"), cur[0].Recordings["r1"])
	mock.ExpectQuery("WHERE current AND catalog_id = ANY").WillReturnError(errDown)
	_, err = s.CurrentAutomations(ctx, nil)
	require.ErrorIs(t, err, errDown)
	mock.ExpectQuery("WHERE current AND catalog_id = ANY").WillReturnRows(automationRows().
		AddRow("vectorline", "embed", 2, KindTemplate, "", "", []byte("{"), []byte("{}"), true, now))
	_, err = s.CurrentAutomations(ctx, nil)
	require.Error(t, err, "parameters that do not parse")
	mock.ExpectQuery("WHERE current AND catalog_id = ANY").WillReturnRows(automationRows().
		AddRow("vectorline", "embed", 2, KindTemplate, "", "", []byte("null"), []byte("["), true, now))
	_, err = s.CurrentAutomations(ctx, nil)
	require.Error(t, err, "recordings that do not parse")

	mock.ExpectQuery("AND version = \\$3").WithArgs("vectorline", "batching", 1).WillReturnRows(automationRows().
		AddRow("vectorline", "batching", 1, KindLibrary, "", libSource, []byte("null"), []byte("null"), false, now))
	a, err := s.Automation(ctx, "vectorline", "batching", 1)
	require.NoError(t, err)
	assert.Equal(t, []any{}, toAny(a.Params), "no parameters is an empty list")
	mock.ExpectQuery("AND current").WithArgs("vectorline", "batching").WillReturnRows(automationRows())
	_, err = s.Automation(ctx, "vectorline", "batching", 0)
	require.ErrorIs(t, err, ErrNotFound)
	mock.ExpectQuery("AND current").WillReturnError(errDown)
	_, err = s.Automation(ctx, "vectorline", "batching", 0)
	require.ErrorIs(t, err, errDown)

	mock.ExpectBegin()
	mock.ExpectExec("UPDATE vendor_automations SET current = FALSE").WithArgs("vectorline", "batching", 2).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO vendor_automations").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, s.PutAutomation(ctx, VendorAutomation{Catalog: "vectorline", Name: "batching", Version: 2, Kind: KindLibrary, Source: libSource}))
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE vendor_automations SET current = FALSE").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("INSERT INTO vendor_automations").WillReturnError(errDown)
	mock.ExpectRollback()
	require.ErrorIs(t, s.PutAutomation(ctx, VendorAutomation{}), errDown)
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE vendor_automations SET current = FALSE").WillReturnError(errDown)
	mock.ExpectRollback()
	require.ErrorIs(t, s.PutAutomation(ctx, VendorAutomation{}), errDown)
	mock.ExpectBegin().WillReturnError(errDown)
	require.ErrorIs(t, s.PutAutomation(ctx, VendorAutomation{}), errDown)

	mock.ExpectExec("name <> ALL").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.RetireAutomations(ctx, "vectorline", []string{"embed"}))
	mock.ExpectExec("name <> ALL").WillReturnError(errDown)
	require.ErrorIs(t, s.RetireAutomations(ctx, "vectorline", nil), errDown)

	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_AutomationVersionsAndLoaders(t *testing.T) {
	ctx := context.Background()
	db, mock := mockDB(t)
	s := &Store{DB: db}

	mock.ExpectQuery("SELECT source_hash").WillReturnRows(sqlmock.NewRows([]string{"source_hash"}).AddRow("abc"))
	h, err := s.VersionHash(ctx, "vectorline", "batching", 1)
	require.NoError(t, err)
	assert.Equal(t, "abc", h)
	mock.ExpectQuery("SELECT source_hash").WillReturnRows(sqlmock.NewRows([]string{"source_hash"}))
	h, err = s.VersionHash(ctx, "vectorline", "batching", 9)
	require.NoError(t, err)
	assert.Empty(t, h, "an unpublished version")
	mock.ExpectQuery("SELECT source_hash").WillReturnError(errDown)
	_, err = s.VersionHash(ctx, "vectorline", "batching", 1)
	require.ErrorIs(t, err, errDown)

	mock.ExpectQuery("SELECT MAX\\(version\\)").WillReturnRows(sqlmock.NewRows([]string{"max"}).AddRow(3))
	v, err := s.LatestVersion(ctx, "vectorline", "batching")
	require.NoError(t, err)
	assert.Equal(t, 3, v)
	mock.ExpectQuery("SELECT MAX\\(version\\)").WillReturnError(errDown)
	_, err = s.LatestVersion(ctx, "vectorline", "batching")
	require.ErrorIs(t, err, errDown)

	mock.ExpectQuery("unnest\\(library_loads\\)").WithArgs("vectorline/batching").
		WillReturnRows(sqlmock.NewRows([]string{"v", "n"}).AddRow(1, 4).AddRow(2, 1))
	loaders, err := s.Loaders(ctx, "vectorline", "batching")
	require.NoError(t, err)
	assert.Equal(t, map[int]int{1: 4, 2: 1}, loaders)
	mock.ExpectQuery("unnest\\(library_loads\\)").WillReturnError(errDown)
	_, err = s.Loaders(ctx, "vectorline", "batching")
	require.ErrorIs(t, err, errDown)
	mock.ExpectQuery("unnest\\(library_loads\\)").WillReturnRows(sqlmock.NewRows([]string{"v", "n"}).AddRow("x", 1))
	_, err = s.Loaders(ctx, "vectorline", "batching")
	require.Error(t, err)

	mock.ExpectQuery("SELECT DISTINCT s.id").WithArgs("vectorline").WillReturnRows(sqlmock.NewRows([]string{"id", "name", "owner_email"}).
		AddRow("s1", "nightly", "dana@example.com").AddRow("s2", "orphan", ""))
	owners, err := s.LoaderOwners(ctx, "vectorline")
	require.NoError(t, err)
	assert.Equal(t, Owners{"dana@example.com": {{ID: "s1", Name: "nightly", Owner: "dana@example.com"}}}, owners, "an ownerless script is told to nobody")
	mock.ExpectQuery("SELECT DISTINCT s.id").WillReturnError(errDown)
	_, err = s.LoaderOwners(ctx, "vectorline")
	require.ErrorIs(t, err, errDown)
	mock.ExpectQuery("SELECT DISTINCT s.id").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("s1"))
	_, err = s.LoaderOwners(ctx, "vectorline")
	require.Error(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func toAny[T any](in []T) []any {
	out := make([]any, 0, len(in))
	for _, v := range in {
		out = append(out, v)
	}
	return out
}

// TestStore_FailuresNameWhatTheyWereDoing: a commit that fails and a row scan
// that ends in an error both come back naming the step, and the item list is
// never reported saved.
func TestStore_FailuresNameWhatTheyWereDoing(t *testing.T) {
	db, mock := mockDB(t)
	s := &Store{DB: db}
	ctx := context.Background()

	mock.ExpectBegin()
	mock.ExpectExec("DELETE FROM api_catalog_knowledge_items").WithArgs("vectorline").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit().WillReturnError(sql.ErrConnDone)
	err := s.ReplaceItems(ctx, "vectorline", nil)
	require.ErrorIs(t, err, sql.ErrConnDone)
	assert.Contains(t, err.Error(), "knowledge store, recording the items")

	mock.ExpectQuery("FROM api_catalog_knowledge_items").WithArgs("vectorline").
		WillReturnRows(sqlmock.NewRows([]string{"kind", "name", "status", "reason"}).
			AddRow("page", "overview", "applied", "").RowError(0, sql.ErrConnDone))
	_, err = s.Items(ctx, "vectorline")
	require.ErrorIs(t, err, sql.ErrConnDone)
	assert.Contains(t, err.Error(), "knowledge store, reading the items")
	require.NoError(t, mock.ExpectationsWereMet())
}
