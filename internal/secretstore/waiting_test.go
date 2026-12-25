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

// waitingRow is a secret an administrator created with no value (#3199).
func waitingRow(kind string) *sqlmock.Rows {
	now := time.Now()
	return sqlmock.NewRows(metaCols).AddRow("pw", "", "{grid}", "{finance}", "", "", now, now, kind, "", 0, 0, true, false)
}

// waitingValueRow is waitingRow with the value column, which is NULL.
func waitingValueRow(kind, personas string) *sqlmock.Rows {
	now := time.Now()
	return sqlmock.NewRows(append(append([]string(nil), metaCols...), "value")).
		AddRow("pw", "", "{grid}", personas, "", "", now, now, kind, "", 0, 0, true, false, nil)
}

func TestValidateAWaitingSecret(t *testing.T) {
	ok := Write{Name: "pw", Waiting: true, AllowConnections: []string{"grid"}}
	require.NoError(t, Validate(ok, true))
	seed := ok
	seed.Kind = KindTOTP
	require.NoError(t, Validate(seed, true))

	both := ok
	both.Value = new("hunter22")
	require.ErrorIs(t, Validate(both, true), ErrInvalid)
	assert.ErrorContains(t, Validate(both, true), "not both")
	nowhere := ok
	nowhere.AllowConnections = nil
	require.ErrorContains(t, Validate(nowhere, true), "allow_connections must name at least one connection")
	for _, kind := range []string{KindValue, KindTOTP} {
		silent := Write{Name: "pw", Kind: kind, AllowConnections: []string{"grid"}}
		require.ErrorContains(t, Validate(silent, true), "send waiting to enter it later", kind)
	}
}

func TestPutCreatesAWaitingSecretAndFillsIt(t *testing.T) {
	ctx := context.Background()
	s, mock := newMock(t, prefixEncryptor{})
	mock.ExpectQuery(`FROM gateway_secrets WHERE name`).WithArgs("pw").WillReturnError(sql.ErrNoRows)
	mock.ExpectExec(`INSERT INTO gateway_secrets`).
		WithArgs("pw", "", sql.NullString{}, `{"grid"}`, "{}", "", "value", "", 0, 0, false, "").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`FROM gateway_secrets WHERE name`).WithArgs("pw").WillReturnRows(waitingRow("value"))
	sec, did, err := s.Put(ctx, Write{Name: "pw", Waiting: true, AllowConnections: []string{"grid"}})
	require.NoError(t, err)
	assert.Equal(t, Outcome{Created: true}, did)
	assert.True(t, sec.Waiting)

	// Rescoping it leaves it waiting, whether or not the write says so again,
	// and its kind may still change: there is no value of the old kind.
	for _, waiting := range []bool{false, true} {
		mock.ExpectQuery(`FROM gateway_secrets WHERE name`).WithArgs("pw").WillReturnRows(waitingRow("value"))
		mock.ExpectExec(`UPDATE gateway_secrets SET`).
			WithArgs("pw", "", sql.NullString{}, `{"grid"}`, "{}", "", "totp", "", 0, 0, "").WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectQuery(`FROM gateway_secrets WHERE name`).WithArgs("pw").WillReturnRows(waitingRow("totp"))
		sec, did, err = s.Put(ctx, Write{Name: "pw", Kind: KindTOTP, Waiting: waiting, AllowConnections: []string{"grid"}})
		require.NoError(t, err)
		assert.Equal(t, Outcome{}, did, "a rescope fills nothing")
		assert.Nil(t, sec.TOTP, "a seed not entered yet has no parameters")
	}

	mock.ExpectQuery(`FROM gateway_secrets WHERE name`).WithArgs("pw").WillReturnRows(waitingRow("value"))
	mock.ExpectExec(`UPDATE gateway_secrets SET`).
		WithArgs("pw", "", "enc:hunter22", `{"grid"}`, "{}", "", "value", "", 0, 0, "").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`FROM gateway_secrets WHERE name`).WithArgs("pw").WillReturnRows(metaRow(time.Now()))
	_, did, err = s.Put(ctx, Write{Name: "pw", Value: new("hunter22"), AllowConnections: []string{"grid"}})
	require.NoError(t, err)
	assert.Equal(t, Outcome{Filled: true}, did)
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestPutRefusesToWaitWhereItCannot: a secret that has a value cannot go back
// to waiting, which would drop it, and a deployment that could not seal the
// value later refuses the secret now.
func TestPutRefusesToWaitWhereItCannot(t *testing.T) {
	ctx := context.Background()
	s, mock := newMock(t, prefixEncryptor{})
	mock.ExpectQuery(`FROM gateway_secrets WHERE name`).WithArgs("pw").WillReturnRows(metaRow(time.Now()))
	_, _, err := s.Put(ctx, Write{Name: "pw", Waiting: true, AllowConnections: []string{"grid"}})
	require.ErrorIs(t, err, ErrInvalid)
	require.ErrorContains(t, err, "already has a value")
	require.NoError(t, mock.ExpectationsWereMet())

	for name, enc := range map[string]Encryptor{"no encryptor": nil, "no key": prefixEncryptor{disabled: true}} {
		keyless, mock := newMock(t, enc)
		mock.ExpectQuery(`FROM gateway_secrets WHERE name`).WithArgs("pw").WillReturnError(sql.ErrNoRows)
		_, _, err := keyless.Put(ctx, Write{Name: "pw", Waiting: true, AllowConnections: []string{"grid"}})
		require.ErrorIs(t, err, ErrCannotEncrypt, name)
		require.NoError(t, mock.ExpectationsWereMet(), name)
	}
}

func TestWaitingListsTheNames(t *testing.T) {
	ctx := context.Background()
	s, mock := newMock(t, nil)
	mock.ExpectQuery(`application = '' AND value IS NULL`).WillReturnRows(sqlmock.NewRows([]string{"names"}).AddRow("{a,b}"))
	got, err := s.Waiting(ctx)
	require.NoError(t, err)
	assert.Equal(t, []string{"a", "b"}, got)
	mock.ExpectQuery(`value IS NULL`).WillReturnRows(sqlmock.NewRows([]string{"names"}).AddRow("{}"))
	got, err = s.Waiting(ctx)
	require.NoError(t, err)
	assert.Equal(t, []string{}, got)
	mock.ExpectQuery(`value IS NULL`).WillReturnError(errors.New("down"))
	_, err = s.Waiting(ctx)
	require.ErrorContains(t, err, "no value yet")
}

// TestNoFillAnswersForAWaitingSecret: every read that hands a value out
// refuses, naming the secret and the connection, and never answers "". A
// caller the secret's scope refuses is told that and not that it waits.
func TestNoFillAnswersForAWaitingSecret(t *testing.T) {
	ctx := context.Background()
	read := `, value FROM gateway_secrets`
	for name, tc := range map[string]struct {
		kind, personas string
		use            func(s *Store) (string, error)
		want           string
		waiting        bool
	}{
		"a call's placeholder": {
			"value", "{}", func(s *Store) (string, error) { return s.Lookup(ctx, "grid", "")("pw") },
			"grid was not called: its secret pw has no value yet. An administrator enters it under Admin, Secrets.", true,
		},
		"a one-time code": {
			"totp", "{}", func(s *Store) (string, error) { return s.Lookup(ctx, "grid", "")(secretref.TOTPName("pw")) },
			"grid was not called: its secret pw has no value yet.", true,
		},
		"a connection's credential": {
			"value", "{}", func(s *Store) (string, error) { return s.ConnectionValue(ctx, "pw", "grid") },
			"grid was not called: its secret pw has no value yet.", true,
		},
		"the current code": {"totp", "{}", func(s *Store) (string, error) {
			c, err := s.Code(ctx, "pw")
			return c.Code, err
		}, "secret pw has no value yet.", true},
		"another connection": {
			"value", "{}", func(s *Store) (string, error) { return s.Lookup(ctx, "vendor", "")("pw") },
			"may not be sent through connection", false,
		},
		"another persona": {
			"value", "{finance}", func(s *Store) (string, error) { return s.Lookup(ctx, "grid", "analyst")("pw") },
			"may not be used by persona analyst", false,
		},
		"another connection's credential": {
			"value", "{}", func(s *Store) (string, error) { return s.ConnectionValue(ctx, "pw", "vendor") },
			"may not be used by connection", false,
		},
	} {
		s, mock := newMock(t, prefixEncryptor{})
		mock.ExpectQuery(read).WithArgs("pw").WillReturnRows(waitingValueRow(tc.kind, tc.personas))
		got, err := tc.use(s)
		require.ErrorContains(t, err, tc.want, name)
		assert.Empty(t, got, name)
		assert.Equal(t, tc.waiting, secretref.Waiting(err) != nil, name)
		assert.Equal(t, tc.waiting, errors.Is(err, secretref.Waiting(err)), name)
	}
}
