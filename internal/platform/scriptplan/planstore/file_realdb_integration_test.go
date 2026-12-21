//go:build integration

package planstore_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/runwait"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// upload saves the next version of the resource r1.
func (p *planned) upload(t *testing.T) {
	t.Helper()
	ctx, files := context.Background(), resource.NewPostgresStore(p.db)
	if _, err := files.Get(ctx, "r1"); err != nil {
		require.NoError(t, files.Insert(ctx, resource.Resource{
			ID: "r1", Scope: resource.ScopeGlobal, Path: "data", Filename: "locations.csv", DisplayName: "Locations", MIMEType: "text/csv",
			S3Key: "k", URI: "mcp://global/data/locations.csv", UploaderSub: "owner", UploaderEmail: "owner@example.com",
		}))
	}
	versions, ok := files.(resource.VersionStore)
	require.True(t, ok)
	_, err := versions.AddRevision(ctx, resource.Revision{ResourceID: "r1", MIMEType: "text/csv", S3Key: fmt.Sprint("k", time.Now().UnixNano()), UploaderSub: "owner", UploaderEmail: "owner@example.com"})
	require.NoError(t, err)
}

// waitFor runs a run up to the version it needs approved.
func (p *planned) waitFor(t *testing.T, id string, version int) (request string) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, p.runs.Enqueue(ctx, &script.Run{
		ID: id, ScriptID: p.sc.ID, VersionID: p.version.ID, Version: p.sc.Version, Trigger: script.TriggerTool, RequestedBy: "owner@example.com", Params: map[string]any{},
	}))
	claimed, err := p.runs.Claim(ctx, "worker-a", time.Minute, 3)
	require.NoError(t, err)
	_, err = p.db.Exec(`INSERT INTO script_run_files (run_id, file_kind, file_id, version, gated) VALUES ($1, 'resource', 'r1', $2, TRUE)`, id, version)
	require.NoError(t, err)
	r, err := p.queue.SubmitFile(ctx, approval.SubmitFile{
		Script: p.sc.Name, Owner: p.sc.OwnerEmail, Approvers: []string{lead.Email},
		File: approval.File{Kind: approval.FileResource, ID: "r1", Reference: "mcp:resource:r1", Name: "locations.csv", Version: version},
	})
	require.NoError(t, err)
	require.NoError(t, p.runs.Finish(ctx, claimed.Lease(), script.RunResult{Status: runwait.StatusWaiting, RequestID: r.ID}))
	return r.ID
}

// TestRealDB_OneApprovalMovesOnEveryRunThatWaits: many runs wait on one
// request for a version, and each goes on once, held to it, whoever settles it
// and however many settle it at once (#2439).
func TestRealDB_OneApprovalMovesOnEveryRunThatWaits(t *testing.T) {
	p, ctx := newPlanned(t), context.Background()
	p.upload(t)
	const runs = 12
	id := ""
	for i := range runs {
		got := p.waitFor(t, fmt.Sprint("sr_", i), 1)
		if id != "" {
			require.Equal(t, id, got, "they wait on one request")
		}
		id = got
	}
	req, err := p.queue.Get(ctx, lead, id)
	require.NoError(t, err)
	assert.Equal(t, runs, req.File.NeededBy[0].Waiting)
	p.waitFor(t, "sr_canceled", 1)
	_, now, err := p.runs.CancelRun(ctx, "sr_canceled", "owner@example.com")
	require.NoError(t, err)
	assert.Equal(t, script.RunStatusCanceled, now)
	require.NoError(t, p.plans.Sweep(ctx))
	assert.Equal(t, runwait.StatusWaiting, p.status(t, "sr_0"), "canceling one run leaves the others waiting")
	p.queue.Runs = nil
	_, err = p.queue.Decide(ctx, lead, id, approval.DecisionApprove, "")
	require.NoError(t, err)
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() { p.plans.Settle(ctx, id) })
	}
	wg.Wait()
	require.NoError(t, p.plans.Sweep(ctx))
	for i := range runs {
		assert.Equal(t, runwait.StatusApproved, p.status(t, fmt.Sprint("sr_", i)))
	}
	var started, held int
	require.NoError(t, p.db.QueryRow(`SELECT COUNT(*), COUNT(DISTINCT continues_run_id) FROM script_runs WHERE trigger_kind = 'approval'`).Scan(&started, &held))
	assert.Equal(t, []int{runs, runs}, []int{started, held}, "one run each")
	require.NoError(t, p.db.QueryRow(`SELECT COUNT(*) FROM script_run_files f JOIN script_runs r ON r.id = f.run_id WHERE r.trigger_kind = 'approval' AND f.version = 1 AND f.gated`).Scan(&held))
	assert.Equal(t, runs, held, "each held to the version approved")
}

// TestRealDB_AVersionRequestOutlivesTheScriptThatAsked: the script that asked
// first is deleted, and one that waits on the same request still goes on.
func TestRealDB_AVersionRequestOutlivesTheScriptThatAsked(t *testing.T) {
	p, ctx := newPlanned(t), context.Background()
	p.upload(t)
	id, first := p.waitFor(t, "sr_first", 1), p.sc
	p.sc = &script.Script{Name: "tidy", Source: "def main():\n    pass\n", OwnerEmail: "peer@example.com", Enabled: true}
	require.NoError(t, p.runs.Create(ctx, p.sc, script.Author{Email: "peer@example.com"}))
	v, err := p.runs.GetVersion(ctx, p.sc.ID, p.sc.Version)
	require.NoError(t, err)
	p.version = v
	require.Equal(t, id, p.waitFor(t, "sr_second", 1))
	of, err := p.queue.Store.List(ctx, approval.Filter{ScriptID: p.sc.ID})
	require.NoError(t, err)
	require.Len(t, of, 1, "it is among the requests of each script that waits on it")
	_, err = p.runs.Delete(ctx, first.ID)
	require.NoError(t, err)
	r, err := p.queue.Decide(ctx, lead, id, approval.DecisionApprove, "")
	require.NoError(t, err)
	assert.Equal(t, "add-members", r.ScriptName, "who asked is still named")
	assert.Equal(t, runwait.StatusApproved, p.status(t, "sr_second"))
}

// TestRealDB_AVersionRequestOutlivesItsRuns: a request for a version is not
// one run's. It stands while the version is the file's newest, though no run
// waits, and is withdrawn once a newer one takes its place (#2439).
func TestRealDB_AVersionRequestOutlivesItsRuns(t *testing.T) {
	p, ctx := newPlanned(t), context.Background()
	p.upload(t)
	id := p.waitFor(t, "sr_1", 1)
	_, err := p.db.Exec(`UPDATE approval_requests SET created_at = NOW() - INTERVAL '1 hour'`)
	require.NoError(t, err)
	status := func() string {
		require.NoError(t, p.plans.Sweep(ctx))
		r, err := p.queue.Get(ctx, lead, id)
		require.NoError(t, err)
		return r.Status
	}
	p.upload(t)
	assert.Equal(t, approval.StatusPending, status(), "a run waits on it, though a newer version is there")
	_, _, err = p.runs.CancelRun(ctx, "sr_1", "owner@example.com")
	require.NoError(t, err)
	assert.Equal(t, approval.StatusWithdrawn, status())

	id = p.waitFor(t, "sr_2", 2)
	_, err = p.db.Exec(`UPDATE approval_requests SET created_at = NOW() - INTERVAL '1 hour'`)
	require.NoError(t, err)
	_, _, err = p.runs.CancelRun(ctx, "sr_2", "owner@example.com")
	require.NoError(t, err)
	assert.Equal(t, approval.StatusPending, status(), "the next run asks about the same version")
	assert.Equal(t, id, p.waitFor(t, "sr_3", 2))
	_, err = p.db.Exec(`UPDATE approval_requests SET expires_at = NOW() - INTERVAL '1 minute' WHERE id = $1`, id)
	require.NoError(t, err)
	assert.Equal(t, approval.StatusExpired, status())
	assert.Equal(t, runwait.StatusExpired, p.status(t, "sr_3"))
}
