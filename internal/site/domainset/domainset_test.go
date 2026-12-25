package domainset

import (
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
)

func newMock(t *testing.T) (*Set, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return New(db), mock
}

func TestSwapDomains(t *testing.T) {
	had := []site.Domain{{Hostname: "a.example.org", Environment: "stage", Mode: "serve"}}
	want := []site.Domain{{Hostname: "a.example.org", Environment: "prod", Mode: "serve"}}
	for name, c := range map[string]struct {
		stored []site.Domain
		wrote  int64
		taken  bool
		is     error
	}{
		"swapped":                     {had, 1, false, nil},
		"changed meanwhile":           {want, 0, false, site.ErrDomainsChanged},
		"another site has the domain": {had, 0, true, site.ErrDomainTaken},
	} {
		t.Run(name, func(t *testing.T) {
			s, mock := newMock(t)
			rows := sqlmock.NewRows([]string{"hostname", "environment", "public", "is_primary", "mode"})
			for _, d := range c.stored {
				rows.AddRow(d.Hostname, d.Environment, d.Public, d.Primary, d.Mode)
			}
			mock.ExpectBegin()
			mock.ExpectQuery("SELECT id FROM sites").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("site_a"))
			mock.ExpectQuery("FROM site_domains WHERE site_id").WillReturnRows(rows)
			if !errors.Is(c.is, site.ErrDomainsChanged) {
				mock.ExpectExec("DELETE FROM site_domains").WillReturnResult(sqlmock.NewResult(0, 0))
				mock.ExpectExec("SET is_primary = FALSE").WillReturnResult(sqlmock.NewResult(0, 0))
				mock.ExpectExec("INSERT INTO site_domains").WillReturnResult(sqlmock.NewResult(0, c.wrote))
			}
			if c.wrote == 0 && c.taken {
				mock.ExpectQuery("SELECT EXISTS").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
			}
			if c.is == nil {
				mock.ExpectCommit()
			} else {
				mock.ExpectRollback()
			}
			assert.ErrorIs(t, s.SwapDomains(t.Context(), "site_a", had, want), c.is)
			assert.NoError(t, mock.ExpectationsWereMet())
		})
	}
	s, mock := newMock(t)
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT id FROM sites").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectRollback()
	assert.ErrorIs(t, s.SwapDomains(t.Context(), "site_a", nil, nil), site.ErrNotFound)
}
