package appidentity

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errDown = errors.New("down")

func mockStore(t *testing.T) (*PostgresStore, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return NewPostgresStore(db), mock
}

var providerCols = []string{
	"application_id", "environment", "issuer", "client_id", "client_secret_ref", "scopes", "claim_subject",
	"claim_email", "claim_name", "claim_roles", "require_verified_email", "session_seconds", "idle_seconds", "signed_out_redirect",
	"updated_by", "updated_at",
}

func providerRow(env string) []driver.Value {
	return []driver.Value{"app_1", env, "https://a", "c", "s", "{openid,email}", "sub", "email", "name", "", true, 3600, 600, "", "o@x", time.Now()}
}

var sessionCols = []string{
	"public_id", "application_id", "environment", "issuer", "subject", "email", "email_verified", "name",
	"claims", "created_at", "last_seen_at", "expires_at", "idle_seconds",
}

func sessionRow() []driver.Value {
	now := time.Now()
	return []driver.Value{"as_1", "app_1", "dev", "https://a", "u", "e@x", true, "N", []byte(`{"roles":["r"]}`), now, now, now.Add(time.Hour), 600}
}

func TestPostgresStore_Providers(t *testing.T) {
	s, mock := mockStore(t)
	ctx := context.Background()
	q := regexp.QuoteMeta
	mock.ExpectQuery(q("WHERE application_id = $1 AND environment = $2")).WithArgs("app_1", "dev").
		WillReturnRows(sqlmock.NewRows(providerCols).AddRow(providerRow("dev")...))
	p, err := s.Provider(ctx, "app_1", "dev")
	require.NoError(t, err)
	assert.Equal(t, []string{"openid", "email"}, p.Scopes)
	mock.ExpectQuery(q("WHERE application_id = $1 AND environment = $2")).WillReturnError(sql.ErrNoRows)
	_, err = s.Provider(ctx, "app_1", "x")
	assert.ErrorIs(t, err, ErrNotFound)
	mock.ExpectQuery(q("WHERE application_id = $1 AND environment = $2")).WillReturnError(errDown)
	_, err = s.Provider(ctx, "app_1", "x")
	assert.ErrorContains(t, err, "reading the identity provider")

	mock.ExpectQuery(q("ORDER BY environment")).WithArgs("app_1").
		WillReturnRows(sqlmock.NewRows(providerCols).AddRow(providerRow("dev")...).AddRow(providerRow("prod")...))
	list, err := s.Providers(ctx, "app_1")
	require.NoError(t, err)
	assert.Len(t, list, 2)
	mock.ExpectQuery(q("ORDER BY environment")).WillReturnError(errDown)
	_, err = s.Providers(ctx, "app_1")
	assert.Error(t, err)

	stored := time.Date(2026, 12, 6, 1, 2, 3, 0, time.UTC)
	held := func() {
		mock.ExpectBegin()
		mock.ExpectExec(q("FOR NO KEY UPDATE")).WithArgs("app_1", "dev").WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectQuery(q("FROM application_identity_providers")).WillReturnError(sql.ErrNoRows)
	}
	held()
	mock.ExpectQuery(q("INSERT INTO application_identity_providers")).WillReturnRows(sqlmock.NewRows([]string{"updated_at"}).AddRow(stored))
	mock.ExpectCommit()
	put := &Provider{ApplicationID: "app_1", Environment: "dev", Scopes: []string{"openid"}}
	require.NoError(t, s.PutProvider(ctx, put))
	assert.Equal(t, stored, put.UpdatedAt)
	assert.NotEmpty(t, put.Version)
	held()
	mock.ExpectQuery(q("INSERT INTO application_identity_providers")).WillReturnError(errDown)
	mock.ExpectRollback()
	assert.Error(t, s.PutProvider(ctx, &Provider{ApplicationID: "app_1", Environment: "dev"}))

	held()
	mock.ExpectExec(q("DELETE FROM application_identity_providers")).WithArgs("app_1", "dev").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectExec(q("UPDATE application_sessions SET ended_at = $3")).WillReturnResult(sqlmock.NewResult(0, 2))
	require.NoError(t, s.DeleteProvider(ctx, "app_1", "dev"))
	held()
	mock.ExpectExec(q("DELETE FROM application_identity_providers")).WillReturnError(errDown)
	mock.ExpectRollback()
	assert.Error(t, s.DeleteProvider(ctx, "app_1", "dev"))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresStore_SignIns(t *testing.T) {
	s, mock := mockStore(t)
	ctx := context.Background()
	q := regexp.QuoteMeta
	now := time.Now()
	mock.ExpectExec(q("DELETE FROM application_sign_ins WHERE expires_at < NOW()")).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(q("INSERT INTO application_sign_ins")).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.beginSignIn(ctx, pending{StateHash: "h", ExpiresAt: now}))
	mock.ExpectExec(q("DELETE FROM application_sign_ins WHERE expires_at < NOW()")).WillReturnError(errDown)
	assert.Error(t, s.beginSignIn(ctx, pending{}))
	mock.ExpectExec(q("DELETE FROM application_sign_ins WHERE expires_at < NOW()")).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(q("INSERT INTO application_sign_ins")).WillReturnError(errDown)
	assert.Error(t, s.beginSignIn(ctx, pending{}))

	cols := []string{"state_hash", "binder_hash", "application_id", "environment", "host", "nonce", "verifier", "return_to", "expires_at"}
	mock.ExpectQuery(q("DELETE FROM application_sign_ins WHERE state_hash = $1")).WithArgs("h").
		WillReturnRows(sqlmock.NewRows(cols).AddRow("h", "b", "app_1", "dev", "x", "n", "v", "/", now.Add(time.Minute)))
	p, err := s.takeSignIn(ctx, "h", now)
	require.NoError(t, err)
	assert.Equal(t, "v", p.Verifier)
	mock.ExpectQuery(q("DELETE FROM application_sign_ins WHERE state_hash = $1")).
		WillReturnRows(sqlmock.NewRows(cols).AddRow("h", "b", "app_1", "dev", "x", "n", "v", "/", now.Add(-time.Minute)))
	p, err = s.takeSignIn(ctx, "h", now)
	require.NoError(t, err)
	assert.Nil(t, p, "an expired sign-in is none")
	mock.ExpectQuery(q("DELETE FROM application_sign_ins WHERE state_hash = $1")).WithArgs("unknown").WillReturnError(sql.ErrNoRows)
	p, err = s.takeSignIn(ctx, "unknown", now)
	require.NoError(t, err)
	assert.Nil(t, p)
	mock.ExpectQuery(q("DELETE FROM application_sign_ins WHERE state_hash = $1")).WillReturnError(errDown)
	_, err = s.takeSignIn(ctx, "h", now)
	assert.Error(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresStore_Sessions(t *testing.T) {
	s, mock := mockStore(t)
	ctx := context.Background()
	q := regexp.QuoteMeta
	now := time.Now()
	se := &Session{ID: "as_1", ApplicationID: "app_1", Environment: "dev", Claims: map[string]any{}, CreatedAt: now, ExpiresAt: now.Add(time.Hour), IdleSeconds: 600}
	mock.ExpectExec(q("DELETE FROM application_sessions")).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(q("INSERT INTO application_sessions")).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.createSession(ctx, "hash", se))
	mock.ExpectExec(q("DELETE FROM application_sessions")).WillReturnError(errDown)
	assert.Error(t, s.createSession(ctx, "hash", se))
	mock.ExpectExec(q("DELETE FROM application_sessions")).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(q("INSERT INTO application_sessions")).WillReturnError(errDown)
	assert.Error(t, s.createSession(ctx, "hash", se))

	mock.ExpectQuery(q("WHERE id_hash = $1 AND ended_at IS NULL")).WithArgs("hash").WillReturnRows(sqlmock.NewRows(sessionCols).AddRow(sessionRow()...))
	got, err := s.session(ctx, "hash")
	require.NoError(t, err)
	assert.Equal(t, []any{"r"}, got.Claims["roles"])
	mock.ExpectQuery(q("WHERE id_hash = $1 AND ended_at IS NULL")).WillReturnError(sql.ErrNoRows)
	_, err = s.session(ctx, "hash")
	assert.ErrorIs(t, err, ErrNoSession)
	mock.ExpectQuery(q("WHERE id_hash = $1 AND ended_at IS NULL")).WillReturnError(errDown)
	_, err = s.session(ctx, "hash")
	assert.ErrorContains(t, err, "reading the session")

	mock.ExpectExec(q("SET last_seen_at = $2")).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.touch(ctx, "hash", now))
	mock.ExpectExec(q("SET last_seen_at = $2")).WillReturnError(errDown)
	assert.Error(t, s.touch(ctx, "hash", now))

	mock.ExpectQuery(q("ORDER BY created_at DESC LIMIT 500")).WillReturnRows(sqlmock.NewRows(sessionCols).AddRow(sessionRow()...))
	list, err := s.Sessions(ctx, "app_1", "dev", now)
	require.NoError(t, err)
	assert.Len(t, list, 1)
	mock.ExpectQuery(q("ORDER BY created_at DESC LIMIT 500")).WillReturnError(errDown)
	_, err = s.Sessions(ctx, "app_1", "dev", now)
	assert.Error(t, err)

	mock.ExpectExec(q("AND public_id = $3 AND ended_at IS NULL")).WillReturnResult(sqlmock.NewResult(0, 1))
	ok, err := s.EndSession(ctx, "app_1", "dev", "as_1", now)
	require.NoError(t, err)
	assert.True(t, ok)
	mock.ExpectExec(q("AND public_id = $3 AND ended_at IS NULL")).WillReturnError(errDown)
	_, err = s.EndSession(ctx, "app_1", "dev", "as_1", now)
	assert.Error(t, err)
	mock.ExpectExec(q("WHERE application_id = $1 AND environment = $2 AND ended_at IS NULL")).WillReturnResult(sqlmock.NewResult(0, 3))
	n, err := s.EndSessions(ctx, "app_1", "dev", now)
	require.NoError(t, err)
	assert.Equal(t, 3, n)
	mock.ExpectExec(q("WHERE application_id = $1 AND environment = $2 AND ended_at IS NULL")).WillReturnError(errDown)
	_, err = s.EndSessions(ctx, "app_1", "dev", now)
	assert.Error(t, err)
	mock.ExpectExec(q("WHERE id_hash = $1 AND ended_at IS NULL")).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.endByHash(ctx, "hash", now))
	mock.ExpectExec(q("WHERE id_hash = $1 AND ended_at IS NULL")).WillReturnError(errDown)
	assert.Error(t, s.endByHash(ctx, "hash", now))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestSession_EndsAt(t *testing.T) {
	now := time.Now()
	s := Session{LastSeenAt: now, IdleSeconds: 60, ExpiresAt: now.Add(time.Hour)}
	assert.Equal(t, now.Add(time.Minute), s.EndsAt())
	s.IdleSeconds = 7200
	assert.Equal(t, now.Add(time.Hour), s.EndsAt())
}
