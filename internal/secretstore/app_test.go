package secretstore

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/secretref"
)

// fixedRuns answers every call as one application run.
type fixedRuns struct {
	run AppRun
	ok  bool
}

func (f fixedRuns) RunOf(context.Context) (AppRun, bool) { return f.run, f.ok }

var appCols = []string{"app_secret", "person", "kind", "updated_by", "updated_at"}

func appRow(now time.Time, person string) *sqlmock.Rows {
	return sqlmock.NewRows(appCols).AddRow("ticket-key", person, "value", "lee@example.com", now)
}

func appWrite() AppWrite {
	return AppWrite{
		Application: "app-1", AppName: "support", Secret: "ticket-key", Person: "lee@example.com",
		Value: "zd-token-123456", Connections: []string{"zendesk-api"}, Actor: "lee@example.com",
	}
}

func TestAppKeyAndName(t *testing.T) {
	assert.Equal(t, "app/app-1/ticket-key", appKey("app-1", "ticket-key", ""))
	assert.Equal(t, "app/app-1/ticket-key#lee@example.com", appKey("app-1", "ticket-key", "lee@example.com"))
	assert.Equal(t, "app/support/ticket-key", AppName("support", "ticket-key"))
	assert.False(t, secretref.ValidName(appKey("app-1", "x", "")), "no admin secret can be named like an application's row")
}

func TestPutAppSealsTheValue(t *testing.T) {
	ctx := context.Background()
	now := time.Now()
	s, mock := newMock(t, prefixEncryptor{})
	mock.ExpectQuery(`SELECT EXISTS`).WithArgs("app-1", "ticket-key", "lee@example.com").WillReturnRows(sqlmock.NewRows([]string{"e"}).AddRow(false))
	mock.ExpectExec(`INSERT INTO gateway_secrets`).WithArgs("app/app-1/ticket-key#lee@example.com", "enc:zd-token-123456",
		`{"zendesk-api"}`, "lee@example.com", "value", "", 0, 0, "app-1", "ticket-key", "lee@example.com").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT app_secret`).WithArgs("app/app-1/ticket-key#lee@example.com", "app-1").WillReturnRows(appRow(now, "lee@example.com"))
	got, err := s.PutApp(ctx, appWrite())
	require.NoError(t, err)
	assert.Equal(t, AppSecret{
		Name: "app/support/ticket-key", Secret: "ticket-key", Person: "lee@example.com", Kind: "value",
		SetBy: "lee@example.com", SetAt: now,
	}, got)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPutAppRefusals(t *testing.T) {
	ctx := context.Background()
	s, mock := newMock(t, prefixEncryptor{})

	short := appWrite()
	short.Value = "abc"
	_, err := s.PutApp(ctx, short)
	require.ErrorIs(t, err, ErrInvalid)
	assert.NotContains(t, err.Error(), "abc")

	mock.ExpectQuery(`SELECT EXISTS`).WillReturnRows(sqlmock.NewRows([]string{"e"}).AddRow(true))
	_, err = s.PutApp(ctx, appWrite())
	require.ErrorIs(t, err, ErrInvalid)
	assert.Contains(t, err.Error(), "is the application's own")

	own := appWrite()
	own.Person = ""
	mock.ExpectQuery(`SELECT EXISTS`).WillReturnRows(sqlmock.NewRows([]string{"e"}).AddRow(true))
	_, err = s.PutApp(ctx, own)
	assert.ErrorContains(t, err, "stored for each person")

	mock.ExpectQuery(`SELECT EXISTS`).WillReturnError(errors.New("down"))
	_, err = s.PutApp(ctx, appWrite())
	require.ErrorContains(t, err, "down")

	mock.ExpectQuery(`SELECT EXISTS`).WillReturnRows(sqlmock.NewRows([]string{"e"}).AddRow(false))
	mock.ExpectExec(`INSERT INTO gateway_secrets`).WillReturnError(errors.New("disk full"))
	_, err = s.PutApp(ctx, appWrite())
	require.ErrorContains(t, err, "disk full")
	assert.NotContains(t, err.Error(), "zd-token-123456")

	noKey, mock2 := newMock(t, prefixEncryptor{fail: true})
	mock2.ExpectQuery(`SELECT EXISTS`).WillReturnRows(sqlmock.NewRows([]string{"e"}).AddRow(false))
	_, err = noKey.PutApp(ctx, appWrite())
	require.Error(t, err, "a value is never stored unsealed")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestAppSecretOfListAndDelete(t *testing.T) {
	ctx := context.Background()
	now := time.Now()
	s, mock := newMock(t, nil)

	mock.ExpectQuery(`SELECT app_secret`).WillReturnError(sql.ErrNoRows)
	_, err := s.AppSecretOf(ctx, "app-1", "support", "none", "")
	require.ErrorIs(t, err, ErrNotFound)
	mock.ExpectQuery(`SELECT app_secret`).WillReturnError(errors.New("down"))
	_, err = s.AppSecretOf(ctx, "app-1", "support", "x", "")
	require.ErrorContains(t, err, "down")

	mock.ExpectQuery(`ORDER BY app_secret, person`).WithArgs("app-1").WillReturnRows(appRow(now, ""))
	list, err := s.ListApp(ctx, "app-1", "support")
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, "app/support/ticket-key", list[0].Name)

	mock.ExpectQuery(`ORDER BY app_secret, person`).WillReturnRows(sqlmock.NewRows(appCols))
	list, err = s.ListApp(ctx, "app-1", "support")
	require.NoError(t, err)
	assert.NotNil(t, list, "an empty list is [], never null")

	mock.ExpectQuery(`ORDER BY app_secret, person`).WillReturnError(errors.New("down"))
	_, err = s.ListApp(ctx, "app-1", "support")
	require.ErrorContains(t, err, "listing application secrets")
	mock.ExpectQuery(`ORDER BY app_secret, person`).WillReturnRows(sqlmock.NewRows([]string{"x"}).AddRow("y"))
	_, err = s.ListApp(ctx, "app-1", "support")
	require.ErrorContains(t, err, "reading an application secret")
	mock.ExpectQuery(`ORDER BY app_secret, person`).WillReturnRows(appRow(now, "").RowError(0, errors.New("cut")))
	_, err = s.ListApp(ctx, "app-1", "support")
	require.ErrorContains(t, err, "listing application secrets")

	mock.ExpectExec(`DELETE FROM gateway_secrets`).WithArgs("app/app-1/ticket-key", "app-1").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.DeleteApp(ctx, "app-1", "ticket-key", ""))
	mock.ExpectExec(`DELETE FROM gateway_secrets`).WillReturnResult(sqlmock.NewResult(0, 0))
	require.ErrorIs(t, s.DeleteApp(ctx, "app-1", "ticket-key", ""), ErrNotFound)
	mock.ExpectExec(`DELETE FROM gateway_secrets`).WillReturnError(errors.New("down"))
	require.ErrorContains(t, s.DeleteApp(ctx, "app-1", "ticket-key", ""), "down")
	require.NoError(t, mock.ExpectationsWereMet())
}

func appValueRow(now time.Time, kind, value string) *sqlmock.Rows {
	return sqlmock.NewRows(append(append([]string{}, metaCols...), "value")).
		AddRow("app/app-1/ticket-key", "", "{zendesk-api}", "{}", "lee@example.com", "lee@example.com", now, now, kind, "", 0, 0, false, false, value)
}

func TestLookupFillsAnApplicationSecretOnlyInItsRun(t *testing.T) {
	ctx := context.Background()
	now := time.Now()
	run := AppRun{ID: "app-1", Name: "support", Person: "lee@example.com", Connections: []string{"zendesk-api"}}

	s, mock := newMock(t, prefixEncryptor{})
	s.WithAppRuns(fixedRuns{run: run, ok: true})
	mock.ExpectQuery(`AND person IN`).WithArgs("app-1", "ticket-key", "lee@example.com").WillReturnRows(appValueRow(now, "value", "enc:zd-token-123456"))
	got, err := s.Lookup(ctx, "zendesk-api", "")("app/support/ticket-key")
	require.NoError(t, err)
	assert.Equal(t, "zd-token-123456", got)

	_, err = s.Lookup(ctx, "github", "")("app/support/ticket-key")
	require.ErrorContains(t, err, "may not be sent through connection \"github\"; application support declares zendesk-api")

	_, err = s.Lookup(ctx, "zendesk-api", "")("app/billing/ticket-key")
	require.ErrorContains(t, err, "only that application's runs use it", "another application's run never reaches it")

	mock.ExpectQuery(`AND person IN`).WillReturnError(sql.ErrNoRows)
	_, err = s.Lookup(ctx, "zendesk-api", "")("app/support/missing")
	require.ErrorContains(t, err, "is not stored for this run")

	mock.ExpectQuery(`AND person IN`).WillReturnError(errors.New("down"))
	_, err = s.Lookup(ctx, "zendesk-api", "")("app/support/broken")
	require.ErrorContains(t, err, "down")

	mock.ExpectQuery(`AND person IN`).WillReturnRows(appValueRow(now, KindTOTP, "enc:seed"))
	_, err = s.Lookup(ctx, "zendesk-api", "")("app/support/seed")
	require.ErrorContains(t, err, "authenticator seed")
	require.NoError(t, mock.ExpectationsWereMet())

	outside, _ := newMock(t, prefixEncryptor{})
	_, err = outside.Lookup(ctx, "zendesk-api", "")("app/support/ticket-key")
	require.ErrorContains(t, err, "only that application's runs use it", "no run resolver refuses every application secret")

	none, _ := newMock(t, prefixEncryptor{})
	none.WithAppRuns(fixedRuns{run: AppRun{ID: "app-1", Name: "support"}, ok: true})
	_, err = none.Lookup(ctx, "zendesk-api", "")("app/support/ticket-key")
	require.ErrorContains(t, err, "declares no connection")
}

func TestAppFillDecryptFailure(t *testing.T) {
	s, mock := newMock(t, prefixEncryptor{fail: true})
	s.WithAppRuns(fixedRuns{run: AppRun{ID: "app-1", Name: "support", Connections: []string{"z"}}, ok: true})
	mock.ExpectQuery(`AND person IN`).WillReturnRows(appValueRow(time.Now(), "value", "enc:v"))
	_, err := s.Lookup(context.Background(), "z", "")("app/support/ticket-key")
	require.ErrorContains(t, err, "decrypting application secret")
}

func TestAdminReadsNeverReachAnApplicationSecret(t *testing.T) {
	ctx := context.Background()
	s, mock := newMock(t, nil)
	mock.ExpectQuery(`WHERE name = \$1 AND application = ''`).WithArgs("pw").WillReturnError(sql.ErrNoRows)
	_, err := s.Get(ctx, "pw")
	require.ErrorIs(t, err, ErrNotFound)
	mock.ExpectExec(`DELETE FROM gateway_secrets WHERE name = \$1 AND application = ''`).WithArgs("pw").WillReturnResult(sqlmock.NewResult(0, 0))
	require.ErrorIs(t, s.Delete(ctx, "pw"), ErrNotFound)
	require.NoError(t, mock.ExpectationsWereMet())
}
