package workpage

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
)

var errDB = errors.New("db down")

func begun(t *testing.T) (*sql.Tx, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	mock.ExpectBegin()
	tx, err := db.BeginTx(context.Background(), nil)
	require.NoError(t, err)
	return tx, mock
}

// TestInsertWritesEveryPart: the pages, their versions, their places and their
// group, a statement each for both pages; the first that fails is returned.
func TestInsertWritesEveryPart(t *testing.T) {
	parts := []string{"INSERT INTO portal_knowledge_pages ", "INSERT INTO portal_knowledge_page_versions", "INSERT INTO project_work", "INSERT INTO item_attribute_groups"}
	in := Pages{Kind: "work_item", Group: "agr_1", By: "dana@example.com", List: []Page{
		{ID: "kp_a", Project: "prj_1", Title: "A", Epic: "kp_e", Number: 2}, {ID: "kp_b", Project: "prj_1", Title: "B", Epic: "kp_e", Number: 3},
	}}
	for failing := range len(parts) + 1 {
		tx, mock := begun(t)
		for i, q := range parts[:min(failing+1, len(parts))] {
			if i == failing {
				mock.ExpectExec(q).WillReturnError(errDB)
				continue
			}
			mock.ExpectExec(q).WillReturnResult(sqlmock.NewResult(0, 2))
		}
		err := Insert(context.Background(), tx, in)
		if failing < len(parts) {
			require.ErrorIs(t, err, errDB, parts[failing])
		} else {
			require.NoError(t, err)
		}
		require.NoError(t, mock.ExpectationsWereMet())
	}
}

func TestRetext(t *testing.T) {
	ctx := context.Background()
	const q = "UPDATE portal_knowledge_pages SET title"
	cols := []string{"v", "title", "body"}
	by := Edit{Page: "kp_a", By: "dana@example.com"}

	tx, mock := begun(t)
	mock.ExpectQuery(q).WithArgs("kp_a", "New", nil, by.By).WillReturnRows(sqlmock.NewRows(cols).AddRow(4, "New", "kept"))
	mock.ExpectExec("INSERT INTO portal_knowledge_page_versions").
		WithArgs(sqlmock.AnyArg(), "kp_a", 4, "New", "kept", by.By, "Edited", sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
	n, err := Retext(ctx, tx, by, new("New"), nil)
	require.NoError(t, err)
	require.Equal(t, 4, n)
	mock.ExpectQuery(q).WillReturnRows(sqlmock.NewRows(cols))
	_, err = Retext(ctx, tx, by, nil, nil)
	require.ErrorIs(t, err, ErrNoPage)
	mock.ExpectQuery(q).WillReturnError(errDB)
	_, err = Retext(ctx, tx, by, nil, nil)
	require.ErrorIs(t, err, errDB)
	mock.ExpectQuery(q).WillReturnRows(sqlmock.NewRows(cols).AddRow(5, "T", "B"))
	mock.ExpectExec("INSERT INTO portal_knowledge_page_versions").WillReturnError(errDB)
	_, err = Retext(ctx, tx, by, nil, nil)
	require.ErrorIs(t, err, errDB)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestNumbersAreTakenFromTheProject(t *testing.T) {
	tx, mock := begun(t)
	const q = "UPDATE projects SET work_next"
	mock.ExpectQuery(q).WithArgs("prj_1", 3).WillReturnRows(sqlmock.NewRows([]string{"n"}).AddRow(7))
	n, err := Numbers(context.Background(), tx, "prj_1", 3)
	require.NoError(t, err)
	assert.Equal(t, 7, n)
	mock.ExpectQuery(q).WillReturnError(sql.ErrNoRows)
	_, err = Numbers(context.Background(), tx, "prj_gone", 1)
	require.ErrorIs(t, err, project.ErrNotFound)
	mock.ExpectQuery(q).WillReturnError(errDB)
	_, err = Numbers(context.Background(), tx, "prj_1", 1)
	require.ErrorIs(t, err, errDB)
}
