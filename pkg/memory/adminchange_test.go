package memory

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const adminAddress = "dana@example.com"

func TestAdminChangeIsKeptOnlyForAnAdministrator(t *testing.T) {
	given := map[string]any{"topic": "sales"}
	assert.Equal(t, given, withAdminChange(context.Background(), given))
	assert.Nil(t, withAdminChange(context.Background(), nil), "a change by its author writes no metadata of its own")
	assert.Nil(t, withAdminChange(ByAdministrator(context.Background(), ""), nil), "nobody is not an administrator")

	kept := withAdminChange(ByAdministrator(context.Background(), adminAddress), given)
	assert.Len(t, given, 1, "what the caller holds is left as it was")
	by, at, ok := (&Record{Metadata: kept}).AdminChange()
	assert.True(t, ok)
	assert.Equal(t, adminAddress, by)
	assert.WithinDuration(t, time.Now(), at, time.Minute)
	assert.Equal(t, "sales", kept["topic"])
}

// An author cannot write that an administrator changed something.
func TestAdminChangeIsNotTheAuthorsToWrite(t *testing.T) {
	assert.Empty(t, OwnMetadata(map[string]any{MetaKeyAdminChangedBy: adminAddress, MetaKeyAdminChangedAt: "2026-12-01T09:00:00Z"}))
}

func TestLastChangeByAnAdministrator(t *testing.T) {
	changed := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	r := Record{CreatedBy: "ana@example.com", UpdatedAt: changed, Metadata: map[string]any{
		MetaKeyAdminChangedBy: adminAddress, MetaKeyAdminChangedAt: changed.Format(time.RFC3339Nano),
		metaReviewedBy: "boss@example.com", metaReviewedAt: changed.Add(-time.Hour).Format(time.RFC3339Nano),
	}}
	by, at := r.LastChange()
	assert.Equal(t, adminAddress, by)
	assert.True(t, changed.Equal(at))

	r.UpdatedAt = changed.Add(time.Hour)
	by, _ = r.LastChange()
	assert.Equal(t, "ana@example.com", by, "its author changed it after the administrator")

	r.Metadata[metaReviewedAt] = r.UpdatedAt.Format(time.RFC3339Nano)
	by, _ = r.LastChange()
	assert.Equal(t, "boss@example.com", by, "it was decided after the administrator changed it")
}

// A change that moves nothing else still moves the version, or a page opened
// before it would write over who made it.
func TestVersionMovesWithAnAdministratorsChange(t *testing.T) {
	was := Record{Content: "Sales are net.", Metadata: map[string]any{}}
	now := Record{Content: "Sales are net.", Metadata: map[string]any{MetaKeyAdminChangedBy: adminAddress, MetaKeyAdminChangedAt: "2026-12-01T09:00:00Z"}}
	assert.NotEqual(t, was.Version(), now.Version())
}

func TestCheckUpdate(t *testing.T) {
	for _, status := range []string{InsightStatusApproved, InsightStatusApplied} {
		r := Record{Content: "Sales are net.", Dimension: DimensionKnowledge, Metadata: map[string]any{MetaKeyInsightStatus: status}}
		assert.ErrorIs(t, r.CheckUpdate(RecordUpdate{Content: "Sales are gross."}), ErrReviewed)
		assert.ErrorIs(t, r.CheckUpdate(RecordUpdate{Dimension: DimensionEvent}), ErrReviewed)
		assert.ErrorIs(t, r.CheckUpdate(RecordUpdate{Metadata: map[string]any{MetaKeySuggestedActions: []any{}}}), ErrReviewed)
		assert.NoError(t, r.CheckUpdate(RecordUpdate{Content: r.Content, Category: CategoryGeneral, Status: StatusArchived}))
	}
	waiting := Record{Content: "Sales are net.", Metadata: map[string]any{MetaKeyInsightStatus: InsightStatusPending}}
	assert.NoError(t, waiting.CheckUpdate(RecordUpdate{Content: "Sales are gross."}))
}

// Who archived a record is written by the statement that archives it.
func TestDeleteByAnAdministratorIsOneStatement(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup
	mock.ExpectExec(`^UPDATE memory_records SET status = \$1, updated_at = \$2, metadata = .+ \|\| \$3::jsonb WHERE id = \$4$`).
		WithArgs(StatusArchived, sqlmock.AnyArg(), sqlmock.AnyArg(), "m1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, NewPostgresStore(db).Delete(ByAdministrator(context.Background(), adminAddress), "m1"))
	assert.NoError(t, mock.ExpectationsWereMet())
}
