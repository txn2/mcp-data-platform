//go:build integration

package scripthandler

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epcmd"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epstore"
	"github.com/txn2/mcp-data-platform/internal/platform/callhandler"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// savedMeanwhile saves another version of the script before each approval.
type savedMeanwhile struct {
	ApprovalVersions
	save func()
}

func (v savedMeanwhile) ApproveFor(ctx context.Context, c Caller, sc *script.Script, version int) error {
	v.save()
	if err := v.ApprovalVersions.ApproveFor(ctx, c, sc, version); err != nil {
		return fmt.Errorf("approving: %w", err)
	}
	return nil
}

// Adding a tool-call handler approves the version that was read (#3584): one
// saved since refuses it with both numbers, and one saved at the same moment
// is not approved with it.
func TestRealDB_AHandlerApprovesWhatWasRead(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	scripts := scriptstore.New(db)
	sc := &script.Script{Name: "limit", Source: policySource, OwnerEmail: "jane@example.com", Enabled: true}
	require.NoError(t, scripts.Create(ctx, sc, script.Author{Email: "jane@example.com"}))
	read := sc.Version
	latest := func() *script.Script {
		cur, err := scripts.GetByID(ctx, sc.ID)
		require.NoError(t, err)
		return cur
	}
	save := func() {
		cur := latest()
		cur.Source += "# changed\n"
		require.NoError(t, scripts.UpdateWithVersion(ctx, cur, script.Author{Email: "jane@example.com"}))
	}
	approvals := &approval.Service{Store: approval.NewPostgresStore(db), Scripts: scripts}
	svc := New(db, nil, scripts, nil)
	svc.Versions = savedMeanwhile{ApprovalVersions{Approvals: approvals}, save}
	add := func(version int) error {
		_, err := svc.Set(ctx, SetRequest{
			Caller: admin, Script: latest(), Kind: KindPolicy, Approve: true, Version: version,
			Call: callhandler.Patch{Connection: new("c"), Everyone: new(true)},
		})
		return err
	}

	save()
	err := add(read)
	newer, ok := errors.AsType[*basedon.NewerError](err)
	require.True(t, ok, "%v", err)
	assert.Equal(t, []any{read, read + 1, "jane@example.com"}, []any{newer.Asked, newer.Current, newer.By})
	_, approved := approvals.HandlerRunAs(ctx, sc.ID)
	assert.False(t, approved)
	all, err := svc.Calls.ByScript(ctx, sc.ID)
	require.NoError(t, err)
	assert.Empty(t, all, "no handler was added")

	require.NoError(t, add(read+1))
	run, approved := approvals.HandlerRunAs(ctx, sc.ID)
	require.True(t, approved)
	assert.Equal(t, read+1, run.Version, "the version read, though a newer one was saved meanwhile")
	assert.Equal(t, read+2, latest().Version)
}

// Opening a form to everyone approves the version that was read (#3411), also
// when another one is approved: one saved since refuses all of it.
func TestRealDB_OpeningAFormApprovesWhatWasRead(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	scripts := scriptstore.New(db)
	sc := &script.Script{Name: "contact", OwnerEmail: "jane@example.com", Enabled: true, Source: `def form_spec(req):
    return {"title": "Contact", "fields": [{"name": "email", "type": "email"}]}

def form_submit(req, values):
    return {"ok": True}
`}
	require.NoError(t, scripts.Create(ctx, sc, script.Author{Email: "jane@example.com"}))
	latest := func() *script.Script {
		cur, err := scripts.GetByID(ctx, sc.ID)
		require.NoError(t, err)
		return cur
	}
	save := func() {
		cur := latest()
		cur.Source += "# changed\n"
		require.NoError(t, scripts.UpdateWithVersion(ctx, cur, script.Author{Email: "jane@example.com"}))
	}
	approvals := &approval.Service{Store: approval.NewPostgresStore(db), Scripts: scripts}
	svc := New(db, &epcmd.Handler{Store: epstore.New(db), Approvals: approvals}, scripts, nil)
	open := func(version int) (map[string]any, error) {
		return svc.Set(ctx, SetRequest{
			Caller: admin, Script: latest(), Kind: KindEndpoint, Version: version,
			Endpoint: epcmd.Input{Endpoint: "contact", AuthMode: "public", Methods: []string{"GET", "POST"}},
		})
	}
	approved := func() int { return approvals.Approved(ctx, sc.ID, approval.PurposeFormPublic) }

	save()
	_, err := open(1)
	newer, ok := errors.AsType[*basedon.NewerError](err)
	require.True(t, ok, "%v", err)
	assert.Equal(t, []any{1, 2, "jane@example.com"}, []any{newer.Asked, newer.Current, newer.By})
	assert.Zero(t, approved())
	held, err := svc.Endpoints.Store.ByScript(ctx, sc.ID)
	require.NoError(t, err)
	assert.Empty(t, held, "the form is not open")

	_, err = open(0)
	require.ErrorContains(t, err, "version 2 is the one it would serve")
	assert.Zero(t, approved())
	out, err := open(2)
	require.NoError(t, err)
	assert.Equal(t, []any{2, 2}, []any{out["approved_version"], approved()})
	save()
	out, err = open(0)
	require.NoError(t, err)
	assert.NotContains(t, out, "approved_version")
	assert.Equal(t, 2, approved(), "who names no version approves no later one")
	out, err = open(3)
	require.NoError(t, err)
	assert.Equal(t, []any{3, 3}, []any{out["approved_version"], approved()})
}
