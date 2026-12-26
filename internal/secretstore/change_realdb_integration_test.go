//go:build integration

package secretstore

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/auditredact"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

func TestTheValueHasItsOwnDate_RealDB(t *testing.T) {
	db := testdb.New(t)
	s := NewStore(db, prefixEncryptor{})
	ctx := context.Background()
	dates := func() Dates {
		t.Helper()
		got, err := s.Dates(ctx, "crm-key")
		require.NoError(t, err)
		require.Contains(t, got, "crm-key")
		return got["crm-key"]
	}

	_, _, err := s.Put(ctx, Write{Name: "crm-key", Waiting: true, AllowConnections: []string{"crm"}, Actor: "dana@example.com"})
	require.NoError(t, err)
	assert.Nil(t, dates().ValueSetAt, "no value was entered yet")

	sec, _, err := s.Put(ctx, Write{Name: "crm-key", Value: new("first-value"), ValueEndsOn: "2027-03-31", AllowConnections: []string{"crm"}, Actor: "lee@example.com"})
	require.NoError(t, err)
	entered := dates()
	require.NotNil(t, entered.ValueSetAt)
	assert.Equal(t, "lee@example.com", entered.ValueSetBy)
	assert.Equal(t, "2027-03-31", entered.ValueEndsOn)

	before, after, err := s.Change(basedon.With(ctx, sec.Version()), "crm-key", Change{Description: new("Reads contacts"), Actor: "dana@example.com"})
	require.NoError(t, err)
	assert.Empty(t, before.Description)
	assert.Equal(t, "Reads contacts", after.Description)
	assert.Equal(t, []string{"crm"}, after.AllowConnections)
	assert.Equal(t, entered, dates(), "another change moves neither the date nor the day it ends")
	value, err := s.Lookup(ctx, "crm", "")("crm-key")
	require.NoError(t, err)
	assert.Equal(t, "first-value", value)

	_, _, err = s.Change(basedon.With(ctx, sec.Version()), "crm-key", Change{AllowPersonas: &[]string{"sales"}, Actor: "lee@example.com"})
	var stale *basedon.StaleError
	require.ErrorAs(t, err, &stale, "somebody changed it since")
	assert.Equal(t, "dana@example.com", stale.By)
	_, _, err = s.Put(basedon.With(ctx, NotStored), Write{Name: "crm-key", Value: new("second-value"), AllowConnections: []string{"crm"}})
	require.ErrorAs(t, err, &stale, "a new secret does not replace one that is there")

	_, _, err = s.Put(ctx, Write{Name: "crm-key", Value: new("second-value"), AllowConnections: []string{"crm"}, Actor: "dana@example.com"})
	require.NoError(t, err)
	replaced := dates()
	assert.True(t, replaced.ValueSetAt.After(*entered.ValueSetAt))
	assert.Equal(t, "dana@example.com", replaced.ValueSetBy)
	assert.Empty(t, replaced.ValueEndsOn, "the day belonged to the old value")

	_, err = db.ExecContext(ctx, `UPDATE gateway_secrets SET value = 'enc:enc:second-value' WHERE name = 'crm-key'`)
	require.NoError(t, err)
	assert.Equal(t, replaced.ValueSetAt, dates().ValueSetAt, "sealing a value again does not enter it")

	_, _, err = s.Change(ctx, "nothing", Change{Actor: "dana@example.com"})
	require.ErrorIs(t, err, ErrNotFound)
	_, _, err = s.Change(ctx, "crm-key", Change{ValueEndsOn: new("tomorrow")})
	require.ErrorIs(t, err, ErrInvalid)
}

func TestAUseIsDatedAndNamedOnTheCall_RealDB(t *testing.T) {
	db := testdb.New(t)
	s := NewStore(db, prefixEncryptor{})
	ctx, sent := auditredact.WithSecretNames(context.Background())
	_, _, err := s.Put(ctx, Write{Name: "crm-key", Value: new("first-value"), AllowConnections: []string{"crm"}})
	require.NoError(t, err)

	_, err = s.Lookup(ctx, "other", "")("crm-key")
	require.Error(t, err)
	assert.Empty(t, sent.List(), "a refused secret was not sent")

	_, err = s.Lookup(ctx, "crm", "")("crm-key")
	require.NoError(t, err)
	assert.Equal(t, []string{"crm-key"}, sent.List())
	require.Eventually(t, func() bool {
		got, err := s.Dates(ctx, "")
		return err == nil && got["crm-key"].LastUsedAt != nil
	}, 5*time.Second, 10*time.Millisecond)
	got, err := s.Get(ctx, "crm-key")
	require.NoError(t, err)
	assert.Equal(t, got.CreatedAt, got.UpdatedAt, "a use is no change")
}

func TestApplicationSecretsAreListedByNameOnly_RealDB(t *testing.T) {
	s := NewStore(testdb.New(t), prefixEncryptor{})
	ctx := context.Background()
	for _, person := range []string{"dana@example.com", "lee@example.com"} {
		_, err := s.PutApp(ctx, AppWrite{Application: "app-1", AppName: "support", Secret: "ticket-key", Person: person, Kind: KindValue, Value: "zd-token-123456", Connections: []string{"desk"}, Actor: person})
		require.NoError(t, err)
	}
	_, err := s.PutApp(ctx, AppWrite{Application: "app-1", AppName: "support", Secret: "shared", Kind: KindValue, Value: "zd-token-123456", Connections: []string{"desk"}, Actor: "dana@example.com"})
	require.NoError(t, err)
	got, err := s.AppNames(ctx)
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "shared", got[0].Secret)
	assert.True(t, got[0].Own)
	assert.Equal(t, 2, got[1].People)
	assert.False(t, got[1].Own)
	dates, err := s.Dates(ctx, "")
	require.NoError(t, err)
	assert.Empty(t, dates, "an application's secret has no row among the administrators'")
}
