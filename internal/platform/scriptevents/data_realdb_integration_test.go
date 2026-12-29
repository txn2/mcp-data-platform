//go:build integration

package scriptevents

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/portalstore"
	"github.com/txn2/mcp-data-platform/internal/portal/portalversions"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// dataRig is the data event loop over the stores that keep files.
type dataRig struct {
	rig
	t        *testing.T
	db       *sql.DB
	loop     *DataEvents
	files    resource.Store
	revise   resource.VersionStore
	assets   portaldomain.AssetStore
	versions portaldomain.VersionStore
}

func newDataRig(t *testing.T) *dataRig {
	t.Helper()
	db := testdb.New(t)
	d := &dataRig{rig: rig{scripts: scriptstore.New(db), events: NewStore(db)}, t: t, db: db}
	d.loop = NewDataEvents(db, d.scripts, nil)
	d.files = resource.NewPostgresStore(db)
	d.revise, _ = d.files.(resource.VersionStore)
	d.assets, d.versions = portalstore.NewPostgresAssetStore(db, nil), portalversions.NewPostgres(db, nil, nil, nil)
	return d
}

// resource stores a resource jane uploaded, at version 1.
func (d *dataRig) resource(id string) {
	d.t.Helper()
	require.NoError(d.t, d.files.Insert(context.Background(), resource.Resource{
		ID: id, Scope: resource.ScopeUser, ScopeID: "jane", Path: "data", Filename: id + ".csv", DisplayName: id, MIMEType: "text/csv",
		S3Key: "resources/" + id, URI: "mcp://user/jane/data/" + id + ".csv", UploaderSub: "jane", UploaderEmail: "jane@example.com",
	}))
	d.save("", id)
}

// save saves the next version of a resource, as the run by when it names one.
func (d *dataRig) save(by, id string) int {
	d.t.Helper()
	ctx := context.Background()
	if by != "" {
		ctx = producedby.InRun(ctx, &producedby.Run{ID: by})
	}
	v, err := d.revise.AddRevision(ctx, resource.Revision{ResourceID: id, MIMEType: "text/csv", SizeBytes: 5, S3Key: fmt.Sprintf("resources/%s/%d", id, time.Now().UnixNano()), UploaderSub: "jane", UploaderEmail: "jane@example.com"})
	require.NoError(d.t, err)
	return v.Version
}

func (d *dataRig) handler(sc *script.Script, kind, id string, approvers ...string) DataHandler {
	d.t.Helper()
	h, _, err := d.events.AddDataHandler(context.Background(), &DataHandler{ScriptID: sc.ID, FileKind: kind, FileID: id, Approvers: approvers}, "jane@example.com", nil)
	require.NoError(d.t, err)
	return h
}

func (d *dataRig) pass() {
	d.t.Helper()
	require.NoError(d.t, d.loop.Pass(context.Background()))
}

// started are the versions a script's data event runs were started for, in
// the order they run.
func (d *dataRig) started(sc *script.Script) (versions []int, ids []string) {
	d.t.Helper()
	rows, err := d.db.Query(`SELECT id, (data->>'version')::int FROM script_runs WHERE script_id = $1 AND trigger_kind = 'data' ORDER BY 2`, sc.ID)
	require.NoError(d.t, err)
	defer func() { _ = rows.Close() }()
	versions = []int{}
	for rows.Next() {
		var id string
		var n int
		require.NoError(d.t, rows.Scan(&id, &n))
		versions, ids = append(versions, n), append(ids, id)
	}
	require.NoError(d.t, rows.Err())
	return versions, ids
}

// TestRealDB_ANewVersionStartsOneRun is #2439's first sentence: one run for
// each version saved after the handler was made, however many replicas look,
// carrying the version.
func TestRealDB_ANewVersionStartsOneRun(t *testing.T) {
	d, ctx := newDataRig(t), context.Background()
	d.resource("r1")
	sc, v := d.savedScript(ctx, t, "sync-locations")
	h := d.handler(sc, approval.FileResource, "r1", "dana@example.com")
	assert.Equal(t, "r1.csv", h.File)
	d.pass()
	got, _ := d.started(sc)
	assert.Empty(t, got, "the version that was there starts nothing")

	assert.Equal(t, 2, d.save("", "r1"))
	assert.Equal(t, 3, d.save("", "r1"))
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() { _ = d.loop.Pass(ctx) })
	}
	wg.Wait()
	d.pass()
	got, ids := d.started(sc)
	assert.Equal(t, []int{2, 3}, got)

	run, err := d.scripts.GetRun(ctx, ids[1])
	require.NoError(t, err)
	assert.Equal(t, runstate.TriggerData, run.Trigger)
	assert.Equal(t, v.ID, run.VersionID)
	assert.Equal(t, "jane@example.com", run.RequestedBy)
	assert.Equal(t, map[string]any{
		"reference": "mcp:resource:r1", "kind": "resource", "name": "r1.csv", "version": 3.0, "handler": h.ID, "approvers": []any{"dana@example.com"},
	}, run.Data)
	h, err = d.events.DataHandlerByID(ctx, h.ID)
	require.NoError(t, err)
	require.NotNil(t, h.Last)
	assert.Equal(t, 3, h.Last.Version)
	assert.Equal(t, ids[1], h.Last.RunID)
}

// TestRealDB_AnAssetStartsRunsToo is the same for a portal asset.
func TestRealDB_AnAssetStartsRunsToo(t *testing.T) {
	d, ctx := newDataRig(t), context.Background()
	save := func() {
		_, err := d.versions.CreateVersion(ctx, portaldomain.AssetVersion{ID: fmt.Sprintf("av_%d", time.Now().UnixNano()), AssetID: "a1", S3Bucket: "b", S3Key: "k", ContentType: "text/html", CreatedBy: "jane@example.com"})
		require.NoError(t, err)
	}
	require.NoError(t, d.assets.Insert(ctx, portaldomain.Asset{ID: "a1", OwnerID: "jane", OwnerEmail: "jane@example.com", Name: "Store map", ContentType: "text/html", S3Bucket: "b", S3Key: "k", Tags: []string{}}))
	save()
	sc, _ := d.savedScript(ctx, t, "publish-map")
	d.handler(sc, approval.FileAsset, "a1")
	save()
	d.pass()
	got, ids := d.started(sc)
	assert.Equal(t, []int{2}, got)
	run, err := d.scripts.GetRun(ctx, ids[0])
	require.NoError(t, err)
	assert.Equal(t, "mcp:asset:a1", run.Data["reference"])
	assert.Equal(t, []any{}, run.Data["approvers"])

	require.NoError(t, d.assets.SoftDelete(ctx, "a1"))
	hs, err := d.events.DataHandlers(ctx, sc.ID)
	require.NoError(t, err)
	require.Len(t, hs, 1)
	assert.Empty(t, hs[0].File, "a deleted file has no name")
	var target string
	require.NoError(t, d.db.QueryRow(`SELECT target FROM script_handlers WHERE id = $1`, hs[0].ID).Scan(&target))
	assert.Equal(t, "A deleted file", target)
}

// TestRealDB_AHandlerIsNotStartedByItsOwnRuns ends the loop a script that
// saves the file it watches would make, itself or through another script, and
// leaves what a person or another handler's run saves.
func TestRealDB_AHandlerIsNotStartedByItsOwnRuns(t *testing.T) {
	d, ctx := newDataRig(t), context.Background()
	d.resource("in")
	d.resource("out")
	clean, _ := d.savedScript(ctx, t, "clean")
	report, _ := d.savedScript(ctx, t, "report")
	other, _ := d.savedScript(ctx, t, "other")
	d.handler(clean, approval.FileResource, "in")
	d.handler(report, approval.FileResource, "out")
	d.handler(other, approval.FileResource, "in")

	d.save("", "in") // a person: version 2
	d.pass()
	_, cleaned := d.started(clean)
	require.Len(t, cleaned, 1)
	d.save(cleaned[0], "in") // clean rewrites what it watches: version 3
	d.save(cleaned[0], "out")
	d.pass()
	got, _ := d.started(clean)
	assert.Equal(t, []int{2}, got, "its own version starts it no more")
	got, _ = d.started(other)
	assert.Equal(t, []int{2, 3}, got, "another handler on the file is started by it")
	_, reported := d.started(report)
	require.Len(t, reported, 1)

	d.save(reported[0], "in") // round the other way: version 4
	d.pass()
	got, _ = d.started(clean)
	assert.Equal(t, []int{2}, got, "nor does one a run it led to saved")
	d.save("", "in") // a person again: version 5
	d.pass()
	got, _ = d.started(clean)
	assert.Equal(t, []int{2, 5}, got, "what a person saves next starts it")
}

// TestRealDB_AVersionThatStartsNoRun keeps why on the handler: a script that
// cannot run, and one that has as many waiting as it may.
func TestRealDB_AVersionThatStartsNoRun(t *testing.T) {
	d, ctx := newDataRig(t), context.Background()
	d.resource("r1")
	sc, _ := d.savedScript(ctx, t, "sync")
	h := d.handler(sc, approval.FileResource, "r1")
	require.NoError(t, d.setEnabled(ctx, sc.ID, false))
	d.save("", "r1")
	d.save("", "r1")
	d.pass()
	got, err := d.events.DataHandlerByID(ctx, h.ID)
	require.NoError(t, err)
	require.NotNil(t, got.NotRun)
	assert.Equal(t, []any{2, 3, "the script is disabled"}, []any{got.NotRun.Count, got.NotRun.Version, got.NotRun.Reason})
	assert.Nil(t, got.Last)

	require.NoError(t, d.setEnabled(ctx, sc.ID, true))
	d.save("", "r1")
	d.pass()
	got, err = d.events.DataHandlerByID(ctx, h.ID)
	require.NoError(t, err)
	assert.Nil(t, got.NotRun, "a run that starts clears it")
	assert.Equal(t, 4, got.Last.Version)

	// Off, it starts nothing, and nothing saved meanwhile when it is on again.
	require.NoError(t, d.events.EnableDataHandler(ctx, h.ID, false, "jane@example.com"))
	d.save("", "r1")
	d.pass()
	require.NoError(t, d.events.EnableDataHandler(ctx, h.ID, true, "jane@example.com"))
	d.pass()
	versions, _ := d.started(sc)
	assert.Equal(t, []int{4}, versions)

	// A script with as many runs waiting as it may have leaves its versions
	// where they are, and takes them once there is room.
	_, err = d.db.Exec(`INSERT INTO script_runs (id, script_id, script_version_id, version, trigger_kind, status, params, requested_by, fire_time, scheduled_for)
		SELECT 'full_' || n, r.script_id, r.script_version_id, r.version, 'data', 'pending', '{}', 'x', NOW(), NOW() FROM script_runs r, generate_series(1, $2) n WHERE r.script_id = $1 AND r.trigger_kind = 'data'`, sc.ID, DefaultMaxQueued)
	require.NoError(t, err)
	d.save("", "r1")
	d.pass()
	versions, _ = d.startedFor(sc)
	assert.Equal(t, []int{4}, versions)
	_, err = d.db.Exec(`DELETE FROM script_runs WHERE id LIKE 'full_%'`)
	require.NoError(t, err)
	d.pass()
	versions, _ = d.started(sc)
	assert.Equal(t, []int{4, 6}, versions)
}

// startedFor is started without the runs that carry no version.
func (d *dataRig) startedFor(sc *script.Script) (versions []int, ids []string) {
	d.t.Helper()
	rows, err := d.db.Query(`SELECT id, (data->>'version')::int FROM script_runs WHERE script_id = $1 AND data IS NOT NULL ORDER BY 2`, sc.ID)
	require.NoError(d.t, err)
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		var n int
		require.NoError(d.t, rows.Scan(&id, &n))
		versions, ids = append(versions, n), append(ids, id)
	}
	require.NoError(d.t, rows.Err())
	return versions, ids
}

func (g rig) setEnabled(ctx context.Context, id string, on bool) error {
	live, err := g.scripts.GetByID(ctx, id)
	if err != nil {
		return err
	}
	live.Enabled = on
	return g.scripts.Update(ctx, live)
}

// TestRealDB_AVersionIsKeptForItsRun keeps the version a run was started for
// past the file's cap until the run ends (#2439).
func TestRealDB_AVersionIsKeptForItsRun(t *testing.T) {
	d, ctx := newDataRig(t), context.Background()
	d.resource("r1")
	sc, _ := d.savedScript(ctx, t, "sync")
	d.handler(sc, approval.FileResource, "r1")
	prune := func() []int {
		_, err := d.revise.PruneVersions(ctx, "r1", resource.MinMaxVersions)
		require.NoError(t, err)
		kept, err := d.revise.ListVersions(ctx, "r1")
		require.NoError(t, err)
		var out []int
		for _, v := range kept {
			out = append(out, v.Version)
		}
		return out
	}
	d.save("", "r1")
	d.save("", "r1")
	d.save("", "r1")
	assert.Equal(t, []int{4, 3, 2}, prune(), "a version no run was started for yet is kept for it")
	d.pass()
	_, err := d.db.Exec(`DELETE FROM script_runs WHERE (data->>'version')::int > 2`)
	require.NoError(t, err)
	d.handlerOff(sc)
	d.save("", "r1")
	assert.Equal(t, []int{5, 4, 2}, prune(), "version 2 is what the run waiting reads")
	run, err := d.scripts.Claim(ctx, "w", time.Minute, 3)
	require.NoError(t, err)
	assert.Equal(t, []int{5, 4, 2}, prune(), "and while it runs")
	require.NoError(t, d.scripts.Finish(ctx, run.Lease(), script.RunResult{Status: script.RunStatusSucceeded}))
	assert.Equal(t, []int{5, 4}, prune())
}

// TestRealDB_AVersionThatIsGoneIsCounted: a version removed before its run
// could start is said on the handler, not passed in silence, whether or not a
// newer one starts a run.
func TestRealDB_AVersionThatIsGoneIsCounted(t *testing.T) {
	d, ctx := newDataRig(t), context.Background()
	d.resource("r1")
	sc, _ := d.savedScript(ctx, t, "sync")
	h := d.handler(sc, approval.FileResource, "r1")
	for range 5 {
		d.save("", "r1")
	}
	gone := func(versions ...int) {
		for _, v := range versions {
			_, err := d.db.Exec(`DELETE FROM resource_versions WHERE resource_id = 'r1' AND version = $1`, v)
			require.NoError(t, err)
		}
	}
	notRun := func() []any {
		got, err := d.events.DataHandlerByID(ctx, h.ID)
		require.NoError(t, err)
		if got.NotRun == nil {
			return nil
		}
		return []any{got.NotRun.Count, got.NotRun.Version, got.NotRun.Reason}
	}
	gone(2, 3, 5)
	d.pass()
	got, _ := d.started(sc)
	assert.Equal(t, []int{4, 6}, got)
	assert.Equal(t, []any{3, 5, notKept}, notRun())
	d.save("", "r1")
	d.pass()
	assert.Nil(t, notRun(), "the next version that starts a run clears it")

	require.NoError(t, d.setEnabled(ctx, sc.ID, false))
	d.save("", "r1") // 8
	d.save("", "r1") // 9
	gone(8)
	d.pass()
	assert.Equal(t, []any{2, 9, "the script is disabled"}, notRun(), "a script that is off counts both")
}

// handlerOff turns a script's data event handlers off.
func (d *dataRig) handlerOff(sc *script.Script) {
	d.t.Helper()
	hs, err := d.events.DataHandlers(context.Background(), sc.ID)
	require.NoError(d.t, err)
	for _, h := range hs {
		require.NoError(d.t, d.events.EnableDataHandler(context.Background(), h.ID, false, "jane@example.com"))
	}
}

// TestRealDB_AStoredFileByItsName finds a file by reference or address.
func TestRealDB_AStoredFileByItsName(t *testing.T) {
	d, ctx := newDataRig(t), context.Background()
	d.resource("r1")
	for _, ref := range []string{"mcp:resource:r1", " mcp://user/jane/data/r1.csv "} {
		f, ok, err := d.events.StoredFile(ctx, ref)
		require.NoError(t, err, ref)
		require.True(t, ok, ref)
		assert.Equal(t, StoredFile{Kind: approval.FileResource, ID: "r1", Name: "r1.csv", Owner: "jane@example.com"}, f, ref)
	}
	for _, ref := range []string{"mcp:resource:none", "mcp:asset:r1", "mcp:table:t1", "r1.csv", ""} {
		_, ok, err := d.events.StoredFile(ctx, ref)
		require.NoError(t, err, ref)
		assert.False(t, ok, ref)
	}
}
