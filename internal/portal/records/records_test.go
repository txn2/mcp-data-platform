package records

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	sq "github.com/Masterminds/squirrel"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/sharedtx"
	"github.com/txn2/mcp-data-platform/pkg/memory"
)

const orders = "mcp:dataset:(trino,warehouse,hive.sales.orders)"

var began = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

var columns = []string{
	"id", "created_by", "persona", "created_at", "updated_at", "text", "dimension", "sink", "category", "confidence", "refs", "columns", "meta",
	"status", "stale_reason", "stale_at", "last_verified", "sum", "by_name", "reviewer",
}

// row is a memory of ann's with this text.
func row(rows *sqlmock.Rows, id, by, text, meta string) *sqlmock.Rows {
	return rows.AddRow(id, by, "analyst", began, began, text, "preference", "", "business_context", "high", `["`+orders+`"]`, `[]`, meta,
		memory.StatusActive, "", nil, nil, "", "Ann", "")
}

func database(t *testing.T) (*sql.DB, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db, mock
}

func TestReadFillsWhatOldRowsDoNotSay(t *testing.T) {
	db, mock := database(t)
	mock.ExpectQuery("FROM memory_records").WithArgs("m1").WillReturnRows(row(sqlmock.NewRows(columns), "m1", "ann@example.com", "Orders are net.", "null"))
	got, err := One(t.Context(), sharedtx.Over(db), "m1")
	require.NoError(t, err)
	assert.Equal(t, memory.DeriveSinkClass("preference", true), got.Sink)
	assert.NotNil(t, got.Meta, "a note can be kept with it")
	assert.Equal(t, []Table{{Reference: orders, Name: "orders"}}, got.Tables())
	assert.Equal(t, "Ann", got.ByName)

	mock.ExpectQuery("FROM memory_records").WillReturnRows(sqlmock.NewRows(columns))
	got, err = One(t.Context(), sharedtx.Over(db), "gone")
	require.NoError(t, err)
	assert.Nil(t, got)
}

// A list reads the beginning of a text and has the version of the whole one.
func TestAListHasTheVersionOfTheWholeText(t *testing.T) {
	db, mock := database(t)
	const text = "Orders are net of tax. Returns are in another table."
	mock.ExpectQuery("SELECT .* m.content, .* FOR UPDATE OF m").WillReturnRows(row(sqlmock.NewRows(columns), "m1", "ann@example.com", text, "{}"))
	whole, err := Read(t.Context(), sharedtx.Over(db), sq.Eq{"m.id": "m1"}, true, true)
	require.NoError(t, err)
	mock.ExpectQuery(`left\(m.content, 700\)`).WillReturnRows(sqlmock.NewRows(columns).AddRow("m1", "ann@example.com", "analyst", began, began, "Orders are net", "preference",
		"", "business_context", "high", `["`+orders+`"]`, `[]`, `{}`, memory.StatusActive, "", nil, nil, memory.TextSum(text), "Ann", ""))
	begun, err := Read(t.Context(), sharedtx.Over(db), sq.Eq{"m.id": "m1"}, false, false)
	require.NoError(t, err)
	assert.Equal(t, whole[0].Version(), begun[0].Version())
	assert.Equal(t, "m1@"+whole[0].Version(), whole[0].Event())
	begun[0].textSum = memory.TextSum(text + " More.")
	assert.NotEqual(t, whole[0].Version(), begun[0].Version())
}

func TestReadAnswersNoHalfList(t *testing.T) {
	db, mock := database(t)
	for name, rows := range map[string]*sqlmock.Rows{
		"cut off":  row(row(sqlmock.NewRows(columns), "m1", "a", "x", "{}"), "m2", "a", "x", "{}").RowError(1, errors.New("cut")),
		"not JSON": row(sqlmock.NewRows(columns), "m1", "a", "x", "{"),
		"no id":    sqlmock.NewRows(columns[:1]).AddRow("m1"),
	} {
		mock.ExpectQuery("memory_records").WillReturnRows(rows)
		_, err := Read(t.Context(), sharedtx.Over(db), sq.Eq{"m.id": "m1"}, true, false)
		assert.Error(t, err, name)
	}
	mock.ExpectQuery("memory_records").WillReturnError(errors.New("down"))
	_, err := One(t.Context(), sharedtx.Over(db), "m1")
	assert.ErrorContains(t, err, "down")
	_, err = Read(t.Context(), sharedtx.Over(db), sq.Expr("?", sq.Expr("m.id = ?")), true, false)
	assert.Error(t, err, "a condition that is not one asks nothing")
}

func TestWhatARecordSays(t *testing.T) {
	reviewed := began.Add(time.Hour)
	r := &Record{
		ID: "k1", By: "ann@example.com", UpdatedAt: began, Dimension: memory.DimensionKnowledge, Status: memory.StatusActive,
		Text: "Orders are net of tax. Returns are apart.",
		Meta: map[string]any{"reviewed_by": "rae@example.com", "reviewed_at": reviewed.Format(time.RFC3339Nano), "n": 3},
	}
	assert.True(t, r.Insight())
	assert.Equal(t, "Orders are net of tax", r.Name())
	assert.Empty(t, r.Said("n"), "a number is not a text")
	assert.Nil(t, r.When("reviewed_by"))
	assert.Equal(t, reviewed, *r.When("reviewed_at"))
	by, at := r.LastChange()
	assert.Equal(t, "rae@example.com", by)
	assert.Equal(t, reviewed, at)
	assert.Equal(t, memory.InsightStatusPending, r.ReviewStatus())
	assert.Equal(t, memory.AudienceReviewers, r.Audience().Who)
	assert.False(t, r.TakenBack())
	r.Status = memory.StatusArchived
	assert.True(t, r.TakenBack())
	r.Meta[memory.MetaKeyInsightStatus] = "rejected"
	assert.False(t, r.TakenBack(), "a reviewer declined it")
}

// Who can read an insight that waits: whoever wrote it, reviewers and
// administrators, nobody else.
func TestReadable(t *testing.T) {
	r := &Record{By: "ann@example.com", Dimension: memory.DimensionKnowledge, Status: memory.StatusActive}
	assert.True(t, r.Readable(memory.Reader{Email: "ann@example.com"}))
	assert.True(t, r.Readable(memory.Reader{Email: "rae@example.com", Reviews: true}))
	assert.True(t, r.Readable(memory.Reader{All: true}))
	assert.False(t, r.Readable(memory.Reader{Email: "bob@example.com"}))
	assert.False(t, r.Readable(memory.Reader{}))
	own := &Record{Dimension: "preference", Status: memory.StatusActive}
	assert.False(t, own.Readable(memory.Reader{}), "nobody without an address wrote one that says nobody")
}

func TestReplacedBy(t *testing.T) {
	for given, want := range map[string]string{"": "", "k2": "mcp:insight:k2", "mcp:knowledge_page:p": "mcp:knowledge_page:p"} {
		assert.Equal(t, want, (&Record{Meta: map[string]any{"superseded_by": given}}).ReplacedBy())
	}
	id, ok := InsightID("mcp:insight:k2")
	assert.True(t, ok)
	assert.Equal(t, "k2", id)
	_, ok = InsightID(orders)
	assert.False(t, ok)
	assert.Empty(t, (&Record{References: []string{"mcp:insight:k2", "not one"}}).Tables())
}

func TestSaveWritesNoNulls(t *testing.T) {
	db, mock := database(t)
	mock.ExpectExec("UPDATE memory_records").WithArgs("m1", "Text", "preference", "s", "c", []byte("[]"), []byte("[]"), []byte(`{"k":"v"}`),
		memory.StatusActive, "", nil, nil, began).WillReturnResult(sqlmock.NewResult(0, 1))
	r := &Record{ID: "m1", Text: "Text", Dimension: "preference", Sink: "s", Category: "c", Meta: map[string]any{"k": "v"}, Status: memory.StatusActive, UpdatedAt: began}
	require.NoError(t, Save(t.Context(), sharedtx.Over(db), r))
	mock.ExpectExec("UPDATE memory_records").WillReturnError(errors.New("down"))
	assert.ErrorContains(t, Save(t.Context(), sharedtx.Over(db), r), "down")
	r.Meta["bad"] = func() {}
	assert.Error(t, Save(t.Context(), sharedtx.Over(db), r))
}

// What is deleted for good is not kept in a step to take a change of it back.
func TestRemoveForgetsTheStepsToo(t *testing.T) {
	db, mock := database(t)
	mock.ExpectExec("DELETE FROM memory_records .* DELETE FROM undo_steps").WithArgs("m1", `{"record-own","insight-decision"}`, []byte(`[{"was":{"id":"m1"}}]`)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, Remove(t.Context(), sharedtx.Over(db), "m1"))
	mock.ExpectExec("DELETE").WillReturnError(errors.New("down"))
	assert.Error(t, Remove(t.Context(), sharedtx.Over(db), "m1"))
}

func TestTablesOf(t *testing.T) {
	db, mock := database(t)
	mock.ExpectQuery("catalog_entities").WillReturnRows(sqlmock.NewRows([]string{"r", "at"}).AddRow(orders, nil).AddRow("old", began))
	got, err := TablesOf(t.Context(), sharedtx.Over(db), []string{orders, "old", "never"})
	require.NoError(t, err)
	assert.Equal(t, map[string]*time.Time{orders: nil, "old": &began}, got, "one the catalog never had is not among them")
	mock.ExpectQuery("catalog_entities").WillReturnError(errors.New("down"))
	_, err = TablesOf(t.Context(), sharedtx.Over(db), nil)
	assert.Error(t, err)
	mock.ExpectQuery("catalog_entities").WillReturnRows(sqlmock.NewRows([]string{"r", "at"}).AddRow(orders, nil).RowError(0, errors.New("cut")))
	_, err = TablesOf(t.Context(), sharedtx.Over(db), nil)
	assert.Error(t, err)
}

func TestTrimmedAndDistinct(t *testing.T) {
	assert.Equal(t, "a\nb", Trimmed("  a\r\nb \r\n"))
	assert.Equal(t, []string{"a", "b"}, Distinct([]string{" a", "", "b", "a "}))
}
