package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
)

var errDown = errors.New("db down")

const (
	writesRequest = `UPDATE prompts\s+SET scope = `
	stamps        = `UPDATE prompt_versions\s+SET approved_by`
	readsAuthor   = `SELECT author, created_at FROM prompt_versions`
	readsChanger  = `SELECT author FROM prompt_versions`
	readBefore    = "2023-01-01T00:00:00Z"
)

// offered is a personal prompt that waits to be given to everyone.
func offered() *prompt.Prompt {
	p := newTestPrompt()
	p.ID, p.Version, p.Scope, p.Status = "uuid-123", 4, prompt.ScopePersonal, prompt.StatusDraft
	p.ReviewRequested, p.RequestedScope, p.RequestedVersion = true, prompt.ScopeGlobal, 3
	return p
}

func locked(mock sqlmock.Sqlmock, p *prompt.Prompt) {
	mock.ExpectBegin()
	expectLockPrompt(mock, p, []byte(`[]`))
}

func mockStore(t *testing.T) (*Store, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() {
		assert.NoError(t, mock.ExpectationsWereMet())
		_ = db.Close()
	})
	return New(db), mock
}

func approve(p *prompt.Prompt) error {
	p.Scope, p.Status, p.ReviewRequested, p.ApprovedBy = prompt.ScopeGlobal, prompt.StatusApproved, false, "ada@example.com"
	return nil
}

func TestARequestIsAnsweredForTheVersionThatWasRead(t *testing.T) {
	store, mock := mockStore(t)
	as := basedon.With(context.Background(), (&prompt.Prompt{UpdatedAt: testRowTime}).BaseVersion())
	locked(mock, offered())
	mock.ExpectExec(writesRequest).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(stamps).WithArgs("uuid-123", "ada@example.com", nil).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, store.ChangeRequest(as, "uuid-123", approve))

	for says, prepare := range map[string]func(){
		"name taken": func() { mock.ExpectExec(writesRequest).WillReturnError(&pq.Error{Code: pqUniqueViolation}) },
		"db down":    func() { mock.ExpectExec(writesRequest).WillReturnError(errDown) },
		"stamping": func() {
			mock.ExpectExec(writesRequest).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec(stamps).WillReturnError(errDown)
		},
	} {
		locked(mock, offered())
		prepare()
		mock.ExpectRollback()
		err := store.ChangeRequest(as, "uuid-123", approve)
		if says == "name taken" {
			require.ErrorIs(t, err, prompt.ErrNameTaken)
			continue
		}
		require.ErrorIs(t, err, errDown, says)
	}
}

func TestARequestIsNotApprovedUnread(t *testing.T) {
	store, mock := mockStore(t)
	at := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	locked(mock, offered())
	mock.ExpectQuery(readsAuthor).WithArgs("uuid-123", 4).WillReturnRows(sqlmock.NewRows([]string{"author", "at"}).AddRow("lena@example.com", at))
	mock.ExpectRollback()
	err := store.ChangeRequest(context.Background(), "uuid-123", approve)
	var refused *basedon.NewerError
	require.ErrorAs(t, err, &refused)
	assert.Equal(t, []any{"lena@example.com", at, 3, 4}, []any{refused.By, refused.At, refused.Asked, refused.Current})

	// Every way to write who a prompt is for asks the same.
	given := func() *prompt.Prompt { p := offered(); _ = approve(p); return p }
	for name, write := range map[string]func() error{
		"Update":            func() error { return store.Update(context.Background(), given()) },
		"UpdateWithVersion": func() error { return store.UpdateWithVersion(context.Background(), given(), "ada@example.com") },
	} {
		locked(mock, offered())
		mock.ExpectQuery(readsAuthor).WillReturnRows(sqlmock.NewRows([]string{"author", "at"}))
		mock.ExpectRollback()
		require.ErrorAs(t, write(), &refused, name)
		locked(mock, offered())
		mock.ExpectQuery(readsAuthor).WillReturnError(errDown)
		mock.ExpectRollback()
		require.ErrorIs(t, write(), errDown, name)
	}
}

func TestAChangeOfAnOlderPromptIsRefused(t *testing.T) {
	store, mock := mockStore(t)
	older := basedon.With(context.Background(), readBefore)
	draft := func() *prompt.Prompt { p := offered(); p.Content = "new"; return p }
	for name, write := range map[string]func() error{
		"ChangeRequest": func() error { return store.ChangeRequest(older, "uuid-123", approve) },
		"Update":        func() error { return store.Update(older, draft()) },
		"UpdateWithVersion": func() error {
			return store.UpdateWithVersion(older, draft(), "sam@example.com")
		},
		"CreateDraftVersion": func() error {
			_, err := store.CreateDraftVersion(older, "uuid-123", draft(), "sam@example.com")
			return err
		},
	} {
		locked(mock, offered())
		mock.ExpectQuery(readsChanger).WillReturnRows(sqlmock.NewRows([]string{"author"}).AddRow("lena@example.com"))
		mock.ExpectRollback()
		var stale *basedon.StaleError
		require.ErrorAs(t, write(), &stale, name)
		assert.ErrorContains(t, stale, "lena@example.com", name)
		locked(mock, offered())
		mock.ExpectQuery(readsChanger).WillReturnError(errDown)
		mock.ExpectRollback()
		require.ErrorIs(t, write(), errDown, name)
	}
}

func TestARequestThatCannotBeChanged(t *testing.T) {
	store, mock := mockStore(t)
	mock.ExpectBegin()
	mock.ExpectQuery("FROM prompts WHERE id = .+ FOR UPDATE").WillReturnRows(sqlmock.NewRows(selectColumns))
	mock.ExpectRollback()
	require.ErrorContains(t, store.ChangeRequest(context.Background(), "gone", approve), "not found")
	locked(mock, offered())
	mock.ExpectRollback()
	require.ErrorIs(t, store.ChangeRequest(context.Background(), "uuid-123", func(*prompt.Prompt) error { return errDown }), errDown)
}

func TestANameThatIsTaken(t *testing.T) {
	store, mock := mockStore(t)
	taken := &pq.Error{Code: pqUniqueViolation}
	mock.ExpectBegin()
	mock.ExpectQuery("INSERT INTO prompts").WillReturnError(taken)
	mock.ExpectRollback()
	require.ErrorIs(t, store.Create(context.Background(), newTestPrompt()), prompt.ErrNameTaken)
	p := newTestPrompt()
	p.ID, p.Status = "uuid-123", prompt.StatusDraft
	locked(mock, p)
	mock.ExpectQuery("UPDATE prompts").WillReturnError(taken)
	mock.ExpectRollback()
	require.ErrorIs(t, store.Update(context.Background(), p), prompt.ErrNameTaken)

	long := newTestPrompt()
	long.Content = strings.Repeat("a", 1<<22)
	require.Error(t, store.Create(context.Background(), long), "one that is too long is refused before the database is asked")
}

func TestAnApprovedDraftLeavesTheNameOfToday(t *testing.T) {
	store, mock := mockStore(t)
	live := newTestPrompt()
	live.ID, live.Version, live.Status, live.DisplayName, live.Tags = "uuid-123", 3, prompt.StatusApproved, "Renamed since", []string{"new"}
	draft := versionRow("v4", 4, "The new text", prompt.VersionStatusDraft)
	draft[len(draft)-1] = true // only its text waits
	locked(mock, live)
	mock.ExpectQuery("FROM prompt_versions WHERE prompt_id = .+ FOR UPDATE").WillReturnRows(sqlmock.NewRows(versionSelectColumns).AddRow(toDriverValues(draft)...))
	mock.ExpectQuery("UPDATE prompts").WillReturnRows(sqlmock.NewRows([]string{"updated_at"}).AddRow(testRowTime))
	mock.ExpectExec("UPDATE prompt_versions SET status").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE prompt_versions SET status").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()
	got, err := store.ApproveVersion(context.Background(), "uuid-123", 4, "ada@example.com")
	require.NoError(t, err)
	assert.Equal(t, []any{"The new text", "Renamed since", []string{"new"}, 4}, []any{got.Content, got.DisplayName, got.Tags, got.Version})
}

func TestACollectionThatCannotBeRenamed(t *testing.T) {
	store, mock := mockStore(t)
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT updated_at FROM prompt_collections").WillReturnError(errDown)
	mock.ExpectRollback()
	require.ErrorIs(t, store.UpdateCollection(context.Background(), "c", "Sales", ""), errDown)
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT updated_at FROM prompt_collections").WillReturnRows(sqlmock.NewRows([]string{"at"}).AddRow(testRowTime))
	mock.ExpectExec("UPDATE prompt_collections").WillReturnError(errDown)
	mock.ExpectRollback()
	require.ErrorIs(t, store.UpdateCollection(context.Background(), "c", "Sales", ""), errDown)
}
