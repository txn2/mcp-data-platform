package threads

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/archivedwork"
)

// onArchived expects the read of whether what a write changes is on an
// archived work item, and answers archived.
func onArchived(mock sqlmock.Sqlmock, archived bool) {
	mock.ExpectQuery(`SELECT EXISTS \(SELECT 1 FROM (portal_threads t JOIN )?project_work`).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(archived))
}

// live expects that read, of a target that is not archived.
func live(mock sqlmock.Sqlmock) { onArchived(mock, false) }

// TestAnArchivedItemsDiscussionIsOnlyRead: every write of a thread or a
// message on an archived work item is refused before anything is written
// (#3575).
func TestAnArchivedItemsDiscussionIsOnlyRead(t *testing.T) {
	ctx := context.Background()
	answered := ThreadStatusAnswered
	writes := map[string]func(s *postgresThreadStore) error{
		"create": func(s *postgresThreadStore) error {
			_, err := s.CreateThread(ctx, Thread{ID: "thr_1", KnowledgePageID: "kp_1"}, ThreadEvent{ID: "evt_1"})
			return err
		},
		"reply": func(s *postgresThreadStore) error {
			_, err := s.AppendEvent(ctx, ThreadEvent{ID: "evt_2", ThreadID: "thr_1"})
			return err
		},
		"status": func(s *postgresThreadStore) error {
			return s.UpdateThread(ctx, "thr_1", ThreadUpdate{Status: &answered}, "u1", "u1@example.com")
		},
		"ask to validate": func(s *postgresThreadStore) error { return s.RequestValidation(ctx, "thr_1", "u1", "u1@example.com") },
		"validate": func(s *postgresThreadStore) error {
			return s.RespondValidation(ctx, "thr_1", ValidationResponse{Result: ValidationStateValidated}, "u1", "u1@example.com")
		},
		"edit": func(s *postgresThreadStore) error {
			_, err := s.EditEvent(ctx, EventEdit{ThreadID: "thr_1", EventID: "evt_1", Body: "new"})
			return err
		},
		"delete a message": func(s *postgresThreadStore) error {
			_, err := s.DeleteEvent(ctx, "thr_1", "evt_1", "u1@example.com")
			return err
		},
		"undo": func(s *postgresThreadStore) error {
			_, err := s.UndoStatusChange(ctx, undoRequest(time.Now()))
			return err
		},
	}
	for name, write := range writes {
		t.Run(name, func(t *testing.T) {
			store, mock := newThreadStoreMock(t)
			mock.ExpectBegin()
			onArchived(mock, true)
			mock.ExpectRollback()
			require.ErrorIs(t, write(store), archivedwork.ErrArchived)
			assert.NoError(t, mock.ExpectationsWereMet())
		})
	}
	store, mock := newThreadStoreMock(t)
	onArchived(mock, true)
	require.ErrorIs(t, store.SoftDeleteThread(ctx, "thr_1"), archivedwork.ErrArchived)
	assert.NoError(t, mock.ExpectationsWereMet())
}
