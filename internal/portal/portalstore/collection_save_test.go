package portalstore

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

// TestCollectionSaveIsOneTransaction: a part that fails takes the parts
// written before it back (#3552), and no index job is owed for it.
func TestCollectionSaveIsOneTransaction(t *testing.T) {
	edit := portaldomain.CollectionEdit{
		Name: "Set", Description: "d",
		Config:   &portaldomain.CollectionConfig{ThumbnailSize: "small"},
		Sections: []portaldomain.CollectionSection{},
	}
	down := errors.New("down")
	text := func(m sqlmock.Sqlmock) {
		m.ExpectBegin()
		m.ExpectExec("SET name").WillReturnResult(sqlmock.NewResult(0, 1))
	}
	tests := []struct {
		name   string
		edit   portaldomain.CollectionEdit
		expect func(m sqlmock.Sqlmock)
		want   string
		jobs   int
	}{
		{"every part", edit, func(m sqlmock.Sqlmock) {
			text(m)
			m.ExpectExec("SET config").WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectExec("DELETE FROM portal_collection_sections").WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectPrepare("INSERT INTO portal_collection_sections")
			m.ExpectPrepare("INSERT INTO portal_collection_items")
			m.ExpectExec("SET sections_text").WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectCommit()
		}, "", 1},
		{"parts left out are not written", portaldomain.CollectionEdit{Name: "Set"}, func(m sqlmock.Sqlmock) {
			text(m)
			m.ExpectCommit()
		}, "", 1},
		{"no such collection", edit, func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			m.ExpectExec("SET name").WillReturnResult(sqlmock.NewResult(0, 0))
			m.ExpectRollback()
		}, "collection not found", 0},
		{"config fails", edit, func(m sqlmock.Sqlmock) {
			text(m)
			m.ExpectExec("SET config").WillReturnError(down)
			m.ExpectRollback()
		}, "updating config", 0},
		{"sections fail", edit, func(m sqlmock.Sqlmock) {
			text(m)
			m.ExpectExec("SET config").WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectExec("DELETE FROM portal_collection_sections").WillReturnError(down)
			m.ExpectRollback()
		}, "deleting existing sections", 0},
		{"commit fails", portaldomain.CollectionEdit{Name: "Set"}, func(m sqlmock.Sqlmock) {
			text(m)
			m.ExpectCommit().WillReturnError(down)
		}, "committing transaction", 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close() //nolint:errcheck // test cleanup
			store, enq := indexedCollectionStore(db)
			tc.expect(mock)

			saver, ok := store.(portaldomain.CollectionSaver)
			require.True(t, ok)
			err = saver.Save(context.Background(), "c1", tc.edit)
			if tc.want == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.want)
			}
			assert.Len(t, enq.keys, tc.jobs)
			assert.NoError(t, mock.ExpectationsWereMet())
		})
	}
}
