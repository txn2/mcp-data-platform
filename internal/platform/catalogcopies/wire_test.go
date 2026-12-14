package catalogcopies

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// TestFollowerFor: fetch follows nothing without a database, as a nil
// interface rather than a nil finder inside one.
func TestFollowerFor(t *testing.T) {
	assert.Nil(t, FollowerFor(nil, connections(t)))

	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	f := FollowerFor(db, connections(t))
	require.NotNil(t, f)
	mock.ExpectQuery("SELECT").WillReturnError(assert.AnError)
	_, _, err = f.Current(context.Background(), catalog.DatasetRef("trino", "warehouse", "sales", "public", "orders"), everywhere)
	assert.ErrorIs(t, err, assert.AnError, "it reads the platform's catalog")
}

// TestCitePages: a page's citations ask this finder, under the caller's own
// boundary.
func TestCitePages(t *testing.T) {
	t.Cleanup(func() { knowledgepage.SetCatalogCopies(knowledgepage.CatalogCopies{}) })
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	store := knowledgepage.NewPostgresStore(db)
	ref := knowledgepage.EntityRef{TargetType: knowledgepage.RefTargetCatalog, EntityURN: analytics}

	var asked []string
	Over(db, connections(t)).CitePages(func(_ context.Context, r string) bool { asked = append(asked, r); return false })
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"reference"}).AddRow(warehouse))
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"one"}).AddRow(1))
	require.NoError(t, store.ValidateRefTargets(context.Background(), []knowledgepage.EntityRef{ref}))
	assert.Equal(t, []string{warehouse}, asked)
}
