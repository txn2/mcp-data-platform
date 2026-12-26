package skipped

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/listquery"
)

var columns = []string{"position", "kind", "name", "urn", "code", "reason", "found_in"}

func ask(t *testing.T, query string) listquery.Request {
	t.Helper()
	req, err := listquery.Read(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/?"+query, http.NoBody), Fields())
	require.NoError(t, err)
	return req
}

func store(t *testing.T) (*Store, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	mock.MatchExpectationsInOrder(false)
	t.Cleanup(func() { _ = db.Close() })
	return New(db), mock
}

// Every item says where its link was found, by the name a person knows.
func TestList_SaysWhereEachWasFound(t *testing.T) {
	s, mock := store(t)
	rows := sqlmock.NewRows(columns)
	for i, r := range [][]string{
		{"dataset", "budget", "not_cataloged", "portal_knowledge_pages.body p1"},
		{"dataset", "budget", "not_cataloged", "memory_records.entity_urns m1"},
		{"dataset", "budget", "not_cataloged", "memory_records.entity_urns gone"},
		{"tag", "pii", "no_place", "mcp:dataset:(trino,warehouse,main.sales.orders) description"},
		{"dataset", "raw", "not_cataloged", "upstream of mcp:dataset:(trino,warehouse,main.sales.orders)"},
		{"schemaField", "orders", "no_column", "old_total"},
		{"dashboard", "Sales", "no_kind", ""},
		{"dataset", "raw", "not_cataloged", "upstream of nothing that is a reference"},
	} {
		rows.AddRow(i+1, r[0], r[1], "urn:li:"+r[0], r[2], "because", r[3])
	}
	mock.ExpectQuery("SELECT s.position.*FROM catalog_import_skips s").WillReturnRows(rows)
	mock.ExpectQuery("FROM portal_knowledge_pages").WillReturnRows(sqlmock.NewRows([]string{"table", "id", "kind", "place", "name"}).
		AddRow("portal_knowledge_pages", "p1", "knowledge_page", "p1", "Returns").
		AddRow("memory_records", "m1", "insight", "m1", "Refunds are booked at night"))
	got, err := s.items(t.Context(), list("i1"), ask(t, ""))
	require.NoError(t, err)
	require.Len(t, got, 8)
	assert.Equal(t, &Place{Kind: "knowledge_page", ID: "p1", Name: "Returns"}, got[0].Place)
	assert.Equal(t, &Place{Kind: "insight", ID: "m1", Name: "Refunds are booked at night"}, got[1].Place)
	assert.Nil(t, got[2].Place, "what was deleted since has no place")
	require.NotNil(t, got[3].Place)
	assert.Equal(t, "table", got[3].Place.Kind)
	assert.Equal(t, "description", got[3].Aspect)
	require.NotNil(t, got[4].Place)
	assert.Contains(t, got[4].Place.Name, "orders")
	assert.Equal(t, "orders.old_total", got[5].Name, "a column that is not there is named with its table")
	assert.Nil(t, got[6].Place)
	assert.Nil(t, got[7].Place)
}

func TestList_Fails(t *testing.T) {
	down := errors.New("down")
	s, mock := store(t)
	mock.ExpectQuery("SELECT s.position").WillReturnError(down)
	_, _, err := s.List(t.Context(), "i1", ask(t, "sort=name"))
	require.ErrorIs(t, err, down)

	s, mock = store(t)
	mock.ExpectQuery("SELECT s.position").WillReturnRows(sqlmock.NewRows(columns).AddRow(1, "dataset", "budget", "u", "c", "r", "memory_records.x m1"))
	mock.ExpectQuery("FROM portal_knowledge_pages").WillReturnError(down)
	_, _, err = s.List(t.Context(), "i1", ask(t, ""))
	require.ErrorContains(t, err, "where links were found")

	s, mock = store(t)
	mock.ExpectQuery("SELECT s.position").WillReturnRows(sqlmock.NewRows(columns))
	_, _, err = s.List(t.Context(), "i1", ask(t, ""))
	require.ErrorContains(t, err, "counting what was not imported")

	s, mock = store(t)
	mock.ExpectQuery("SELECT s.position").WillReturnRows(sqlmock.NewRows(columns).AddRow("first", "", "", "", "", "", ""))
	_, _, err = s.List(t.Context(), "i1", ask(t, ""))
	assert.Error(t, err)
}

// The download reads every item, one part after the other.
func TestEach(t *testing.T) {
	s, mock := store(t)
	mock.MatchExpectationsInOrder(true)
	full := sqlmock.NewRows(columns)
	for i := range perRead {
		full.AddRow(i+5, "dataset", "budget", "u", "c", "r", "")
	}
	mock.ExpectQuery("position > ").WithArgs("i1", 0, perRead).WillReturnRows(full)
	mock.ExpectQuery("position > ").WithArgs("i1", perRead+4, perRead).WillReturnRows(sqlmock.NewRows(columns).AddRow(perRead+9, "tag", "pii", "u", "c", "r", ""))
	var last *Item
	n := 0
	require.NoError(t, s.Each(t.Context(), "i1", func(it *Item) error { n++; last = it; return nil }))
	assert.Equal(t, perRead+1, n)
	assert.Equal(t, "pii", last.Name)
	require.NoError(t, mock.ExpectationsWereMet())

	closed := errors.New("the reader went away")
	mock.ExpectQuery("position > ").WillReturnRows(sqlmock.NewRows(columns).AddRow(1, "tag", "pii", "u", "c", "r", ""))
	require.ErrorIs(t, s.Each(t.Context(), "i1", func(*Item) error { return closed }), closed)
	mock.ExpectQuery("position > ").WillReturnError(closed)
	assert.ErrorIs(t, s.Each(t.Context(), "i1", func(*Item) error { return nil }), closed)
}
