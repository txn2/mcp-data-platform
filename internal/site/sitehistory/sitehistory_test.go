package sitehistory

import (
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/site"
)

func newStore(t *testing.T) (*Store, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	mock.MatchExpectationsInOrder(false)
	return &Store{DB: db}, mock
}

func TestList_AViewerReadsNeitherAccessNorEnvironmentsThatAreClosedToThem(t *testing.T) {
	s, mock := newStore(t)
	at := time.Now()
	mock.ExpectQuery(`SELECT h.id.*h.kind <> .* AND NOT h.removed AND h.environments <@`).WillReturnRows(sqlmock.NewRows(
		[]string{"id", "kind", "action", "environments", "from", "to", "note", "detail", "subject", "subject_kind", "actor", "by_agent", "approver", "removed", "at"},
	).AddRow("d1", KindReleases, "promote", "{prod}", 1, 2, "Two", "", "", "", "jane@example.com", true, "ada@example.com", false, at))
	mock.ExpectQuery("(?i)count").WillReturnError(errors.New("down"))
	_, err := s.List(t.Context(), "site_a", Reader{Environments: []string{"prod"}}, listquery.Request{Page: 1, PerPage: 50})
	assert.Error(t, err, "a list without its numbers is no list")

	entries, err := s.rows(t.Context(), list("site_a", Reader{Manages: true}), listquery.Request{Page: 1, PerPage: 50})
	assert.Error(t, err)
	assert.Nil(t, entries)
	assert.ElementsMatch(t, []string{"environment", "kind", "person", "at"}, Fields().Filters)
}

func TestRecordAndLast(t *testing.T) {
	s, mock := newStore(t)
	mock.ExpectExec("INSERT INTO site_changes").WithArgs("site_a", site.ChangeDomains, "added", "{}", "a.example.org", "domain", "", "jane@example.com", "", false).
		WillReturnResult(sqlmock.NewResult(0, 1))
	s.Record(t.Context(), site.Change{SiteID: "site_a", Kind: site.ChangeDomains, Action: "added", Subject: "a.example.org", SubjectKind: "domain", Actor: "jane@example.com"})
	require.NoError(t, mock.ExpectationsWereMet())
	s.Record(t.Context(), site.Change{}) // the change stays though it is not recorded

	at := time.Now()
	mock.ExpectQuery("SELECT actor, created_at").WillReturnRows(sqlmock.NewRows([]string{"actor", "created_at"}).AddRow("mo@example.com", at))
	by, when := s.LastSetting(t.Context(), "site_a")
	assert.Equal(t, "mo@example.com", by)
	assert.Equal(t, at, when)
	by, when = s.LastFolders(t.Context(), "site_a")
	assert.Empty(t, by)
	assert.True(t, when.IsZero())
}
