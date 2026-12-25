//go:build integration

package connsignin

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

func TestASignInIsKeptForItsCodeAlone_RealDB(t *testing.T) {
	ctx := context.Background()
	s := &Store{DB: testdb.New(t)}
	in := Started{Kind: "api", Name: "shop", Service: "login.example.com", By: "ana@example.com", ReturnURL: "/portal/x", OwnWindow: true}
	require.NoError(t, s.Begin(ctx, "code-1", in))
	got, err := s.Find(ctx, "code-1")
	require.NoError(t, err)
	got.At = in.At
	assert.Equal(t, in, got)
	_, err = s.Find(ctx, "another")
	assert.ErrorIs(t, err, ErrUnknown)
	var plain int
	require.NoError(t, s.DB.QueryRow(`SELECT count(*) FROM connection_sign_ins WHERE state_hash LIKE '%code-1%'`).Scan(&plain))
	assert.Zero(t, plain, "the code itself is not kept")

	_, err = s.Again(ctx, "code-1", "api", "shop")
	assert.ErrorIs(t, err, ErrUnknown, "one that is open is not started again")
	require.NoError(t, s.End(ctx, "code-1", "denied"))
	require.NoError(t, s.End(ctx, "code-1", "worked"))
	_, err = s.Again(ctx, "code-1", "api", "other")
	assert.ErrorIs(t, err, ErrUnknown, "only for its own connection")
	got, err = s.Again(ctx, "code-1", "api", "shop")
	require.NoError(t, err)
	assert.Equal(t, "denied", got.Outcome, "the first end stands")
	_, err = s.Again(ctx, "code-1", "api", "shop")
	assert.ErrorIs(t, err, ErrUnknown, "once")

	require.NoError(t, s.Begin(ctx, "code-2", in))
	require.NoError(t, s.End(ctx, "code-2", "worked"))
	_, err = s.Again(ctx, "code-2", "api", "shop")
	assert.ErrorIs(t, err, ErrUnknown)

	_, err = s.DB.Exec(`UPDATE connection_sign_ins SET started_at = NOW() - INTERVAL '25 hours'`)
	require.NoError(t, err)
	_, err = s.Find(ctx, "code-1")
	assert.ErrorIs(t, err, ErrUnknown)
	require.NoError(t, s.Begin(ctx, "code-3", in))
	var left int
	require.NoError(t, s.DB.QueryRow(`SELECT count(*) FROM connection_sign_ins`).Scan(&left))
	assert.Equal(t, 1, left)
}
