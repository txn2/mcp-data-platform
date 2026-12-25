//go:build integration

package epsent

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epbinding"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epstore"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// TestSends_RealDB is a sending on a migrated database (#3534): new once, running
// until it ended, recognized after it arrived, new again after it failed or
// stalled, and gone after two days. A form's name leaves its binding's stamp as
// it was, so no replica loads the endpoint again for it.
func TestSends_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := t.Context()
	scripts := scriptstore.New(db)
	sc := &script.Script{Name: "intake", Source: "x = 1", OwnerEmail: "jane@example.com", Enabled: true}
	require.NoError(t, scripts.Create(ctx, sc, script.Author{Email: "jane@example.com"}))
	bindings := epstore.New(db)
	b := &epbinding.Binding{
		ScriptID: sc.ID, Name: "damaged-delivery", Methods: []string{"GET", "POST"}, AuthMode: epbinding.AuthPublic,
		TimeoutSeconds: 5, MaxMemoryBytes: 64 << 20, MaxBodyBytes: 1 << 20, RateLimit: 60, CallerRateLimit: 6, Enabled: true, ResponseMode: "api",
	}
	require.NoError(t, bindings.Set(ctx, b))
	s := New(db)
	var try epform.Sending
	is := func(want epform.SendState, why string) {
		t.Helper()
		got, err := s.Begin(ctx, b.ID, "one")
		require.NoError(t, err)
		assert.Equal(t, want, got.State, why)
		if want == epform.SendFresh || want == epform.SendAccepted {
			try = got
		}
	}
	end := func(as epform.SendState) {
		t.Helper()
		require.NoError(t, s.End(ctx, "one", try.Began, as))
	}
	is(epform.SendFresh, "never seen")
	is(epform.SendRunning, "being answered")
	end(epform.SendFresh)
	is(epform.SendFresh, "the first try failed")
	_, err := db.ExecContext(ctx, `UPDATE form_sends SET started_at = NOW() - INTERVAL '11 minutes'`)
	require.NoError(t, err)
	stopped := try
	is(epform.SendFresh, "its server stopped")
	require.NoError(t, s.End(ctx, "one", stopped.Began, epform.SendFresh))
	is(epform.SendRunning, "an end that comes after another try began changes nothing")

	first := try.Received
	end(epform.SendAccepted)
	for range 2 {
		is(epform.SendAccepted, "it was accepted and not stored")
		assert.True(t, first.Equal(try.Received), "it keeps the time it was first sent")
		is(epform.SendRunning, "one try stores it")
		end(epform.SendAccepted)
	}
	is(epform.SendAccepted, "it is stored now")
	_, err = db.ExecContext(ctx, `UPDATE form_sends SET started_at = NOW() - INTERVAL '11 minutes'`)
	require.NoError(t, err)
	is(epform.SendAccepted, "the server that stored it stopped")
	end(epform.SendArrived)
	is(epform.SendArrived, "it arrived")
	_, err = db.ExecContext(ctx, `UPDATE form_sends SET started_at = NOW() - INTERVAL '30 hours'`)
	require.NoError(t, err)
	n, err := s.Sweep(ctx)
	require.NoError(t, err)
	assert.Zero(t, n)
	is(epform.SendArrived, "a day later it is still recognized")
	_, err = db.ExecContext(ctx, `UPDATE form_sends SET started_at = NOW() - INTERVAL '49 hours'`)
	require.NoError(t, err)
	n, err = s.Sweep(ctx)
	require.NoError(t, err)
	assert.EqualValues(t, 1, n)

	before, err := bindings.Stamp(ctx, b.Name)
	require.NoError(t, err)
	require.NoError(t, s.KeepTitle(ctx, b.Name, "Report a damaged delivery"))
	title, err := s.Title(ctx, b.Name)
	require.NoError(t, err)
	assert.Equal(t, "Report a damaged delivery", title)
	after, err := bindings.Stamp(ctx, b.Name)
	require.NoError(t, err)
	assert.Equal(t, before, after)
	title, err = s.Title(ctx, "no-such-form")
	require.NoError(t, err)
	assert.Empty(t, title)

	require.NoError(t, bindings.Delete(ctx, b.ID))
}

// TestKnown_RealDB: a sending is known once form_submit accepted it, stored or
// not, and not while it is answered or after it failed.
func TestKnown_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := t.Context()
	scripts := scriptstore.New(db)
	sc := &script.Script{Name: "intake", Source: "x = 1", OwnerEmail: "jane@example.com", Enabled: true}
	require.NoError(t, scripts.Create(ctx, sc, script.Author{Email: "jane@example.com"}))
	b := &epbinding.Binding{
		ScriptID: sc.ID, Name: "damaged-delivery", Methods: []string{"GET", "POST"}, AuthMode: epbinding.AuthPublic,
		TimeoutSeconds: 5, MaxMemoryBytes: 64 << 20, MaxBodyBytes: 1 << 20, RateLimit: 60, CallerRateLimit: 6, Enabled: true, ResponseMode: "api",
	}
	require.NoError(t, epstore.New(db).Set(ctx, b))
	s := New(db)
	known := func() bool {
		t.Helper()
		is, err := s.Known(ctx, "one")
		require.NoError(t, err)
		return is
	}
	assert.False(t, known(), "never seen")
	for as, want := range map[epform.SendState]bool{epform.SendAccepted: true, epform.SendArrived: true, epform.SendFresh: false} {
		_, err := db.ExecContext(ctx, `DELETE FROM form_sends`)
		require.NoError(t, err)
		try, err := s.Begin(ctx, b.ID, "one")
		require.NoError(t, err)
		assert.False(t, known(), "being answered")
		require.NoError(t, s.End(ctx, "one", try.Began, as))
		assert.Equal(t, want, known())
	}
}
