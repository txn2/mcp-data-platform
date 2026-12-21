//go:build integration

package secretstore

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/secretref"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/totp"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
)

// TestSecretsRealDB runs a secret through its life against a migrated
// database: created with its value encrypted, rescoped without retyping the
// value, rotated, looked up in and out of scope, and deleted.
func TestSecretsRealDB(t *testing.T) {
	db := testdb.New(t)
	s := NewStore(db, prefixEncryptor{})
	ctx := context.Background()

	value := "hunter22"
	sec, created, err := s.Put(ctx, Write{Name: "portal_password", Description: "vendor portal", Value: &value, AllowConnections: []string{"grid"}, Actor: "admin@example.com"})
	require.NoError(t, err)
	assert.Equal(t, Outcome{Created: true}, created)
	assert.Equal(t, []string{}, sec.AllowPersonas)

	var stored string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT value FROM gateway_secrets WHERE name = 'portal_password'`).Scan(&stored))
	assert.Equal(t, "enc:hunter22", stored, "the value is encrypted at rest")

	_, created, err = s.Put(ctx, Write{Name: "portal_password", Description: "rescoped", AllowConnections: []string{"grid", "vendor"}, AllowPersonas: []string{"admin"}, Actor: "other@example.com"})
	require.NoError(t, err)
	assert.Equal(t, Outcome{}, created)
	got, err := s.Lookup(ctx, "vendor", "admin")("portal_password")
	require.NoError(t, err)
	assert.Equal(t, "hunter22", got, "an update without a value keeps the stored one")

	rotated := "correct-horse"
	_, _, err = s.Put(ctx, Write{Name: "portal_password", AllowConnections: []string{"grid"}, Value: &rotated})
	require.NoError(t, err)
	got, err = s.Lookup(ctx, "grid", "analyst")("portal_password")
	require.NoError(t, err, "personas cleared by the update")
	assert.Equal(t, "correct-horse", got, "a rotated value is read on the next call")

	_, err = s.Lookup(ctx, "vendor", "")("portal_password")
	require.ErrorContains(t, err, "may not be sent through connection")

	list, err := s.List(ctx)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, "admin@example.com", list[0].CreatedBy)
	assert.Equal(t, "", list[0].UpdatedBy)

	require.NoError(t, s.Delete(ctx, "portal_password"))
	require.ErrorIs(t, s.Delete(ctx, "portal_password"), ErrNotFound)
	_, err = s.Get(ctx, "portal_password")
	require.ErrorIs(t, err, ErrNotFound)
}

// TestAuthenticatorSeedRealDB runs a totp secret against a migrated
// database (#2065): saved from an otpauth URI with its parameters, the seed
// stored in canonical base32 and encrypted, a code issued once per period
// through the row every replica shares, a rescope that keeps the kind, and a
// new seed that starts its own count.
func TestAuthenticatorSeedRealDB(t *testing.T) {
	db := testdb.New(t)
	clock := &fakeClock{t: time.Unix(1_111_111_111, 0)}
	s := NewStore(db, prefixEncryptor{}).WithClock(clock.now, clock.sleep)
	ctx := context.Background()

	uri := "otpauth://totp/Vendor:ops?secret=" + strings.ToLower(rfcSeed) + "&algorithm=SHA256&digits=8&period=60"
	sec, _, err := s.Put(ctx, Write{Name: "vendor_mfa", Kind: KindTOTP, Value: &uri, AllowConnections: []string{"grid"}})
	require.NoError(t, err)
	assert.Equal(t, KindTOTP, sec.Kind)
	assert.Equal(t, &totp.Params{Algorithm: "SHA256", Digits: 8, Period: 60}, sec.TOTP)
	var stored string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT value FROM gateway_secrets WHERE name = 'vendor_mfa'`).Scan(&stored))
	assert.Equal(t, "enc:"+rfcSeed, stored)

	p := *sec.TOTP
	first, err := s.Lookup(ctx, "grid", "")(secretref.TOTPName("vendor_mfa"))
	require.NoError(t, err)
	assert.Equal(t, rfcCode(t, p, p.Counter(time.Unix(1_111_111_111, 0))), first)
	second, err := s.Lookup(ctx, "grid", "")(secretref.TOTPName("vendor_mfa"))
	require.NoError(t, err)
	assert.NotEqual(t, first, second, "the second fill in a period waited for the next")
	// A third call arriving in the first period, while the second waits,
	// finds this period and the next both issued.
	clock.t = time.Unix(1_111_111_111, 0)
	_, err = s.Lookup(ctx, "grid", "")(secretref.TOTPName("vendor_mfa"))
	require.ErrorContains(t, err, "try again after")

	_, _, err = s.Put(ctx, Write{Name: "vendor_mfa", Description: "rescoped", AllowConnections: []string{"grid", "vendor"}})
	require.NoError(t, err)
	got, err := s.Get(ctx, "vendor_mfa")
	require.NoError(t, err)
	assert.Equal(t, KindTOTP, got.Kind, "a rescope keeps the kind")

	// A new seed starts its own count: the period claimed under the old one
	// does not hold it back.
	bare := rfcSeed
	_, _, err = s.Put(ctx, Write{Name: "vendor_mfa", Kind: KindTOTP, Value: &bare, AllowConnections: []string{"grid"}})
	require.NoError(t, err)
	var last int64
	require.NoError(t, db.QueryRowContext(ctx, `SELECT totp_last_period FROM gateway_secrets WHERE name = 'vendor_mfa'`).Scan(&last))
	assert.Zero(t, last)
	current, err := s.Code(ctx, "vendor_mfa")
	require.NoError(t, err)
	assert.Len(t, current.Code, 6)
}

// TestAWaitingSecretRealDB runs a secret created with no value through its
// life against a migrated database (#3199): stored as NULL, never as an empty
// string; listed as waiting; refused where it is used; its kind changed while
// it has no value; filled, sealed and used; and refused by the database itself
// for a secret an application stored.
func TestAWaitingSecretRealDB(t *testing.T) {
	db := testdb.New(t)
	clock := &fakeClock{t: time.Unix(1_111_111_111, 0)}
	s := NewStore(db, prefixEncryptor{}).WithClock(clock.now, clock.sleep)
	ctx := context.Background()

	agent := mcpcontext.WithSource(ctx, mcpcontext.SourceMCP)
	sec, did, err := s.Put(agent, Write{Name: "ship-key", Waiting: true, AllowConnections: []string{"shipping"}, Actor: "admin@example.com"})
	require.NoError(t, err)
	assert.Equal(t, Outcome{Created: true}, did)
	assert.True(t, sec.Waiting)
	assert.True(t, sec.CreatedByAgent, "an agent created it")
	var isNull bool
	require.NoError(t, db.QueryRowContext(ctx, `SELECT value IS NULL FROM gateway_secrets WHERE name = 'ship-key'`).Scan(&isNull))
	assert.True(t, isNull)

	held := "hunter22"
	_, _, err = s.Put(ctx, Write{Name: "held", Value: &held, AllowConnections: []string{"shipping"}})
	require.NoError(t, err)
	names, err := s.Waiting(ctx)
	require.NoError(t, err)
	assert.Equal(t, []string{"ship-key"}, names)
	list, err := s.List(ctx)
	require.NoError(t, err)
	require.Len(t, list, 2)
	assert.Equal(t, []bool{false, true}, []bool{list[0].Waiting, list[1].Waiting})
	assert.Equal(t, []bool{false, true}, []bool{list[0].CreatedByAgent, list[1].CreatedByAgent})
	values, err := s.Values(ctx)
	require.NoError(t, err, "a secret with no value is not among the values searched for")
	assert.Equal(t, []string{"hunter22"}, values)
	n, err := s.ResealPlaintext(ctx)
	require.NoError(t, err)
	assert.Zero(t, n)

	_, err = s.ConnectionValue(ctx, "ship-key", "shipping")
	require.Equal(t, &secretref.WaitingError{Secret: "ship-key", Connection: "shipping"}, err)

	// It becomes an authenticator before anybody entered a value, and issues
	// a code once its seed is entered.
	_, did, err = s.Put(ctx, Write{Name: "ship-key", Kind: KindTOTP, AllowConnections: []string{"shipping"}})
	require.NoError(t, err)
	assert.Equal(t, Outcome{}, did)
	_, err = s.Lookup(ctx, "shipping", "")(secretref.TOTPName("ship-key"))
	require.Error(t, secretref.Waiting(err))
	seed := rfcSeed
	sec, did, err = s.Put(ctx, Write{Name: "ship-key", Value: &seed, AllowConnections: []string{"shipping"}})
	require.NoError(t, err)
	assert.Equal(t, Outcome{Filled: true}, did)
	assert.False(t, sec.Waiting)
	require.NotNil(t, sec.TOTP)
	code, err := s.Lookup(ctx, "shipping", "")(secretref.TOTPName("ship-key"))
	require.NoError(t, err)
	assert.Len(t, code, 6)
	var stored string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT value FROM gateway_secrets WHERE name = 'ship-key'`).Scan(&stored))
	assert.Equal(t, "enc:"+rfcSeed, stored)

	// Once it has a value it cannot go back to waiting.
	_, _, err = s.Put(ctx, Write{Name: "ship-key", Waiting: true, AllowConnections: []string{"shipping"}})
	require.ErrorIs(t, err, ErrInvalid)

	_, err = db.ExecContext(ctx, `UPDATE gateway_secrets SET application = 'app-1', app_secret = 'k', value = NULL WHERE name = 'held'`)
	require.ErrorContains(t, err, "gateway_secrets_waiting_check", "an application's secret always has a value")
	_, err = db.ExecContext(ctx, `UPDATE gateway_secrets SET value = '' WHERE name = 'held'`)
	require.ErrorContains(t, err, "gateway_secrets_waiting_check", "a value is never the empty string")
}
