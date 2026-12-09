package oauthclient

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

var cols = []string{"client_id", "name", "redirect_uris", "managed", "dcr", "created_at", "registered_by", "revoked_at", "revoked_by"}

func row() *sqlmock.Rows {
	return sqlmock.NewRows(cols).AddRow("mcp_1", "Gemini", []byte(`["https://app.example.com/cb"]`), true, false, time.Now(), "jane@example.com", nil, "")
}

func mocked(t *testing.T) (*Store, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	s := New(db, []string{"claude-desktop"})
	s.cost = bcrypt.MinCost
	return s, mock
}

func gemini() Input {
	return Input{Name: " Gemini ", RedirectURIs: []string{"https://app.example.com/cb"}}
}

// hashOnly matches the argument stored as a secret: a hash, kept to check.
type hashOnly struct{ got *string }

func (h hashOnly) Match(v driver.Value) bool {
	*h.got, _ = v.(string)
	return strings.HasPrefix(*h.got, "$2")
}

func TestRegister_ShowsTheSecretAndKeepsItsHash(t *testing.T) {
	s, mock := mocked(t)
	var stored string
	mock.ExpectQuery("INSERT INTO oauth_clients").WithArgs(sqlmock.AnyArg(), hashOnly{&stored}, "Gemini", []byte(`["https://app.example.com/cb"]`), "jane@example.com").WillReturnRows(row())
	made, err := s.Register(context.Background(), gemini(), "jane@example.com")
	require.NoError(t, err)
	assert.Equal(t, SourcePortal, made.Source)
	assert.GreaterOrEqual(t, len(made.ClientSecret), 43)
	require.NoError(t, bcrypt.CompareHashAndPassword([]byte(stored), []byte(made.ClientSecret)))

	listed, err := json.Marshal(made.Client)
	require.NoError(t, err)
	assert.NotContains(t, string(listed), "secret")
}

func TestInputRefused(t *testing.T) {
	s, _ := mocked(t)
	ok := "https://app.example.com/cb"
	many := make([]string, maxURIs+1)
	for i := range many {
		many[i] = ok + strings.Repeat("a", i)
	}
	for want, in := range map[string]Input{
		"name is required":  {Name: " ", RedirectURIs: []string{ok}},
		"at most 100":       {Name: strings.Repeat("a", 101), RedirectURIs: []string{ok}},
		"1 to 10":           {Name: "a"},
		"has 1 to 10":       {Name: "a", RedirectURIs: many},
		"at most 2000":      {Name: "a", RedirectURIs: []string{ok + strings.Repeat("a", 2000)}},
		"given twice":       {Name: "a", RedirectURIs: []string{ok, ok}},
		"cannot hold *":     {Name: "a", RedirectURIs: []string{"https://*.example.com"}},
		"unless it is on l": {Name: "a", RedirectURIs: []string{"http://app.example.com"}},
	} {
		var bad *InvalidError
		_, err := s.Register(context.Background(), in, "jane")
		require.ErrorAs(t, err, &bad)
		require.ErrorContains(t, err, want)
		_, err = s.Update(context.Background(), "mcp_1", in)
		require.ErrorAs(t, err, &bad)
	}
}

func TestList_SaysWhereEachCameFrom(t *testing.T) {
	s, mock := mocked(t)
	at := time.Now()
	mock.ExpectQuery("SELECT client_id").WillReturnRows(sqlmock.NewRows(cols).
		AddRow("mcp_1", "Gemini", []byte(`["https://a.example.com"]`), true, false, at, "jane", nil, "").
		AddRow("claude-desktop", "claude-desktop", []byte(`null`), false, false, at, "", nil, "").
		AddRow("old", "old", []byte(`[]`), false, false, at, "", nil, "").
		AddRow("dyn", "dyn", []byte(`[]`), false, true, at, "", at, "kim"))
	got, err := s.List(context.Background())
	require.NoError(t, err)
	sources := make([]string, 0, len(got))
	for _, c := range got {
		sources = append(sources, c.Source)
	}
	assert.Equal(t, []string{SourcePortal, SourceConfiguration, SourceRemoved, SourceSelf}, sources)
	assert.NotNil(t, got[1].RedirectURIs)
	assert.Equal(t, "kim", got[3].RevokedBy)

	mock.ExpectQuery("SELECT client_id").WillReturnError(errors.New("down"))
	_, err = s.List(context.Background())
	require.Error(t, err)
	mock.ExpectQuery("SELECT client_id").WillReturnRows(sqlmock.NewRows(cols).AddRow("a", "a", []byte(`{`), true, false, at, "", nil, ""))
	_, err = s.List(context.Background())
	require.ErrorContains(t, err, "redirect URIs")
}

func TestChange(t *testing.T) {
	ctx := context.Background()
	s, mock := mocked(t)

	_, err := s.Update(ctx, "claude-desktop", gemini())
	require.ErrorIs(t, err, ErrReadOnly)
	_, err = s.NewSecret(ctx, "claude-desktop")
	require.ErrorIs(t, err, ErrReadOnly)

	mock.ExpectQuery("UPDATE oauth_clients SET name").WithArgs("mcp_1", "Gemini", sqlmock.AnyArg()).WillReturnRows(row())
	c, err := s.Update(ctx, "mcp_1", gemini())
	require.NoError(t, err)
	assert.Equal(t, "mcp_1", c.ClientID)

	var stored string
	mock.ExpectQuery("UPDATE oauth_clients SET client_secret").WithArgs("mcp_1", hashOnly{&stored}).WillReturnRows(row())
	made, err := s.NewSecret(ctx, "mcp_1")
	require.NoError(t, err)
	require.NoError(t, bcrypt.CompareHashAndPassword([]byte(stored), []byte(made.ClientSecret)))

	none := func() *sqlmock.Rows { return sqlmock.NewRows([]string{"active"}) }
	for name, tc := range map[string]struct {
		rows *sqlmock.Rows
		want error
	}{
		"one that registered itself": {none().AddRow(true), ErrNotManaged},
		"one that was revoked":       {none().AddRow(false), ErrNotFound},
		"no such client":             {none(), ErrNotFound},
	} {
		mock.ExpectQuery("UPDATE oauth_clients SET client_secret").WillReturnError(sql.ErrNoRows)
		mock.ExpectQuery("SELECT active").WillReturnRows(tc.rows)
		_, err := s.NewSecret(ctx, "x")
		require.ErrorIs(t, err, tc.want, name)
	}
	mock.ExpectQuery("UPDATE oauth_clients SET client_secret").WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery("SELECT active").WillReturnError(errors.New("down"))
	_, err = s.NewSecret(ctx, "x")
	require.ErrorContains(t, err, "down")
	mock.ExpectQuery("UPDATE oauth_clients SET name").WillReturnError(errors.New("down"))
	_, err = s.Update(ctx, "x", gemini())
	require.ErrorContains(t, err, "down")
	mock.ExpectQuery("INSERT").WillReturnError(errors.New("down"))
	_, err = s.Register(ctx, gemini(), "jane")
	require.ErrorContains(t, err, "down")
}

func TestRevoke(t *testing.T) {
	ctx := context.Background()
	s, mock := mocked(t)
	_, err := s.Revoke(ctx, "claude-desktop", "jane")
	require.ErrorIs(t, err, ErrReadOnly)

	mock.ExpectBegin()
	mock.ExpectQuery("UPDATE oauth_clients SET active = FALSE").WithArgs("mcp_1", "jane").WillReturnRows(row())
	mock.ExpectExec("DELETE FROM oauth_refresh_tokens").WithArgs("mcp_1").WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectExec("DELETE FROM oauth_authorization_codes").WithArgs("mcp_1").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()
	_, err = s.Revoke(ctx, "mcp_1", "jane")
	require.NoError(t, err)

	mock.ExpectBegin()
	mock.ExpectQuery("UPDATE").WillReturnError(sql.ErrNoRows)
	mock.ExpectRollback()
	_, err = s.Revoke(ctx, "gone", "jane")
	require.ErrorIs(t, err, ErrNotFound)

	for fail := range 4 {
		step := func(n int) error {
			if n == fail {
				return errors.New("down")
			}
			return nil
		}
		begin := mock.ExpectBegin()
		if err := step(0); err != nil {
			begin.WillReturnError(err)
		} else if q := mock.ExpectQuery("UPDATE"); step(1) != nil {
			q.WillReturnError(step(1))
			mock.ExpectRollback()
		} else {
			q.WillReturnRows(row())
			if d := mock.ExpectExec("DELETE"); step(2) != nil {
				d.WillReturnError(step(2))
				mock.ExpectRollback()
			} else {
				d.WillReturnResult(sqlmock.NewResult(0, 0))
				mock.ExpectExec("DELETE").WillReturnResult(sqlmock.NewResult(0, 0))
				mock.ExpectCommit().WillReturnError(step(3))
			}
		}
		_, err := s.Revoke(ctx, "mcp_1", "jane")
		require.ErrorContains(t, err, "down")
	}
	require.NoError(t, mock.ExpectationsWereMet())
}
