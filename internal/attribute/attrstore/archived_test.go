package attrstore

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
)

// TestAnArchivedWorkItemKeepsItsAttributes: a change to the attributes of an
// archived work item is refused with what makes it possible, before anything is
// written, and an item of another kind is not asked about (#3575).
func TestAnArchivedWorkItemKeepsItsAttributes(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	s := New(db)
	ctx := context.Background()

	mock.ExpectBegin()
	mock.ExpectQuery(`FROM project_work WHERE page_id = \$1 AND archived_at IS NOT NULL`).WithArgs("kp_1").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectRollback()
	err = s.Write(ctx, attribute.Change{Kind: "knowledge_page", ItemID: "kp_1", AddGroup: "agr_1"})
	refusal, ok := errors.AsType[*attribute.RefusedError](err)
	require.True(t, ok, "got %v", err)
	assert.Contains(t, refusal.Msg, "archived")
	assert.Contains(t, refusal.Msg, "restores it first")

	mock.ExpectBegin()
	mock.ExpectExec(`SELECT pg_advisory_xact_lock`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("SELECT id FROM attribute_groups").WillReturnError(errors.New("db down"))
	mock.ExpectRollback()
	require.ErrorContains(t, s.Write(ctx, attribute.Change{Kind: "site", ItemID: "docs", AddGroup: "agr_1"}), "db down")
	assert.NoError(t, mock.ExpectationsWereMet())
}
