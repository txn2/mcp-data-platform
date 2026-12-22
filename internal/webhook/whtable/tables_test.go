package whtable

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/trino"
)

// fakeExec records statements and fails the first that contains failOn.
type fakeExec struct {
	stmts    []string
	failOn   string
	failWith error
	scratch  map[string]trino.ScratchConfig
	readOnly bool
}

func (f *fakeExec) Exec(_ context.Context, _, sql string) error {
	f.stmts = append(f.stmts, sql)
	if f.failOn != "" && strings.Contains(sql, f.failOn) {
		return f.failWith
	}
	return nil
}

func (f *fakeExec) ScratchTarget(c string) (trino.ScratchConfig, bool) {
	sc, ok := f.scratch[c]
	return sc, ok
}

func (f *fakeExec) AcceptsWrites(string) bool { return !f.readOnly }

var (
	ctx = context.Background()
	src = whsource.Source{Name: "crm-contacts"}
	tg  = Target{Connection: "scratch", Catalog: "scratch_resources", Schema: "uploads"}
)

func TestTargetFor(t *testing.T) {
	f := &fakeExec{scratch: map[string]trino.ScratchConfig{
		"scratch": {Catalog: "scratch_resources", Schema: "uploads"},
		"half":    {Catalog: "c"},
	}}
	tables := New(f, "managed-resources")
	got, err := tables.TargetFor("scratch")
	require.NoError(t, err)
	assert.Equal(t, tg, got)

	_, err = tables.TargetFor("none")
	assert.ErrorIs(t, err, ErrNoScratchTarget)
	_, err = tables.TargetFor("half")
	assert.ErrorIs(t, err, ErrNoScratchTarget)
	f.readOnly = true
	_, err = tables.TargetFor("scratch")
	assert.ErrorIs(t, err, ErrReadOnly)
}

func TestCreate(t *testing.T) {
	f := &fakeExec{}
	require.NoError(t, New(f, "managed-resources").Create(ctx, tg, src))
	require.Len(t, f.stmts, 4)
	assert.Equal(t, `CREATE SCHEMA IF NOT EXISTS "scratch_resources"."uploads"`, f.stmts[0])
	assert.Contains(t, f.stmts[1], `CREATE TABLE IF NOT EXISTS "scratch_resources"."uploads"."webhook_crm_contacts_raw"`)
	assert.Contains(t, f.stmts[1], `"received_at" timestamp(6), "landed_at" timestamp(6), "event_id" varchar`)
	assert.Contains(t, f.stmts[1], `"payload" varchar, "dt" varchar, "hour" varchar, "minute" varchar`)
	assert.Contains(t, f.stmts[1], `external_location = 's3://managed-resources/webhooks/crm-contacts/raw/', format = 'JSON', partitioned_by = ARRAY['dt', 'hour', 'minute']`)
	assert.Contains(t, f.stmts[2], `"webhook_crm_contacts_compacted"`)
	assert.Contains(t, f.stmts[2], `format = 'PARQUET'`)
	assert.Contains(t, f.stmts[3], `CREATE OR REPLACE VIEW "scratch_resources"."uploads"."webhook_crm_contacts" SECURITY INVOKER AS`)
	assert.Equal(t, ViewStatement(tg, src, Cutover{}), f.stmts[3], "a new source reads every window raw")
	assert.NotContains(t, f.stmts[3], "$partitions", "the view never reads the catalog's partition list (#3241)")
	assert.Contains(t, f.stmts[3], `row_number() OVER (PARTITION BY "dt", "hour", "minute", "event_id" ORDER BY "received_at", "landed_at") AS "first" FROM "scratch_resources"."uploads"."webhook_crm_contacts_raw" WHERE NOT ("dt" < '0001-01-01'`)
	assert.True(t, strings.HasSuffix(f.stmts[3], `) WHERE "first" = 1`), f.stmts[3])

	f = &fakeExec{failOn: "VIEW", failWith: errors.New("no")}
	assert.Error(t, New(f, "b").Create(ctx, tg, src))
}

// TestReplaceView rewrites the view alone, the statement Create ends with, so
// a source created by an earlier release reads its raw side deduplicated
// (#2140).
func TestReplaceView(t *testing.T) {
	f := &fakeExec{}
	cut := Cutover{Before: time.Date(2026, 9, 24, 10, 5, 0, 0, time.UTC)}
	require.NoError(t, New(f, "managed-resources").ReplaceView(ctx, tg, src, cut))
	require.Len(t, f.stmts, 1)
	assert.Equal(t, ViewStatement(tg, src, cut), f.stmts[0])

	f = &fakeExec{failOn: "VIEW", failWith: errors.New("no")}
	err := New(f, "b").ReplaceView(ctx, tg, src, cut)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "replacing the view of webhook source crm-contacts")
}

// TestViewStatementCutover: each side reads the windows the cutover gives it
// and no other, filtered on the partition columns alone so the engine prunes
// them, and a window the cutover names is read raw though it starts before
// it (#3241).
func TestViewStatementCutover(t *testing.T) {
	before := time.Date(2026, 9, 24, 10, 5, 0, 0, time.UTC)
	stmt := ViewStatement(tg, src, Cutover{Before: before})
	beforeIt := `("dt" < '2026-09-24' OR ("dt" = '2026-09-24' AND ("hour" < '10' OR ("hour" = '10' AND "minute" < '05'))))`
	assert.Contains(t, stmt, `FROM "scratch_resources"."uploads"."webhook_crm_contacts_compacted" WHERE `+beforeIt+` UNION ALL`)
	assert.Contains(t, stmt, `FROM "scratch_resources"."uploads"."webhook_crm_contacts_raw" WHERE NOT `+beforeIt+`)`)
	assert.NotContains(t, stmt, "$partitions")

	late := time.Date(2026, 9, 24, 9, 0, 0, 0, time.UTC)
	other := time.Date(2026, 9, 23, 23, 55, 0, 0, time.UTC)
	stmt = ViewStatement(tg, src, Cutover{Before: before, Raw: []time.Time{late, other}})
	named := `(("dt" = '2026-09-24' AND "hour" = '09' AND "minute" = '00') OR ("dt" = '2026-09-23' AND "hour" = '23' AND "minute" = '55'))`
	assert.Contains(t, stmt, `_compacted" WHERE `+beforeIt+` AND NOT `+named+` UNION ALL`)
	assert.Contains(t, stmt, `_raw" WHERE (NOT `+beforeIt+` OR `+named+`))`)
	assert.True(t, strings.HasSuffix(stmt, `) WHERE "first" = 1`), stmt)

	zero := ViewStatement(tg, src, Cutover{})
	assert.Contains(t, zero, `_compacted" WHERE ("dt" < '0001-01-01'`, "the zero cutover reads nothing compacted")
	assert.Contains(t, zero, `_raw" WHERE NOT ("dt" < '0001-01-01'`, "and every window raw")
}

func TestDrop(t *testing.T) {
	f := &fakeExec{failOn: "DROP VIEW", failWith: errors.New("no")}
	err := New(f, "b").Drop(ctx, tg, src)
	require.Error(t, err)
	assert.Len(t, f.stmts, 3, "a failed drop does not stop the others")
	f = &fakeExec{}
	require.NoError(t, New(f, "b").Drop(ctx, tg, src))
}

func TestPartitions(t *testing.T) {
	start := time.Date(2026, 9, 24, 7, 15, 0, 0, time.UTC)
	f := &fakeExec{}
	tables := New(f, "managed-resources")
	require.NoError(t, tables.RegisterWindow(ctx, tg, src, start, "s3://managed-resources/resources/global/global/r1/"))
	require.Len(t, f.stmts, 2, "registering replaces what the window pointed at")
	assert.Equal(t, `CALL "scratch_resources".system.unregister_partition('uploads', 'webhook_crm_contacts_compacted', ARRAY['dt', 'hour', 'minute'], ARRAY['2026-09-24', '07', '15'])`, f.stmts[0])
	assert.Equal(t, `CALL "scratch_resources".system.register_partition('uploads', 'webhook_crm_contacts_compacted', ARRAY['dt', 'hour', 'minute'], ARRAY['2026-09-24', '07', '15'], 's3://managed-resources/resources/global/global/r1/')`, f.stmts[1])

	require.NoError(t, tables.SyncRaw(ctx, tg, src))
	assert.Equal(t, `CALL "scratch_resources".system.sync_partition_metadata('uploads', 'webhook_crm_contacts_raw', 'FULL')`, f.stmts[2])

	missing := &fakeExec{failOn: "unregister_partition", failWith: errors.New(`query failed: USER_ERROR: Partition 'dt=2026-09-24/hour=07/minute=15' does not exist`)}
	assert.NoError(t, New(missing, "b").UnregisterWindow(ctx, tg, src, start), "a window with no partition is already unregistered")

	disabled := &fakeExec{failOn: ".system.register_partition(", failWith: errors.New("register_partition procedure is disabled")}
	err := New(disabled, "b").RegisterWindow(ctx, tg, src, start, "s3://x/")
	assert.ErrorIs(t, err, ErrRegisterDisabled)

	other := &fakeExec{failOn: "unregister_partition", failWith: errors.New("boom")}
	assert.Error(t, New(other, "b").RegisterWindow(ctx, tg, src, start, "s3://x/"))
	sync := &fakeExec{failOn: "sync_partition_metadata", failWith: errors.New("boom")}
	assert.Error(t, New(sync, "b").SyncRaw(ctx, tg, src))
}

func TestRegisterRawWindow(t *testing.T) {
	start := time.Date(2026, 9, 24, 7, 15, 0, 0, time.UTC)
	f := &fakeExec{}
	require.NoError(t, New(f, "managed-resources").RegisterRawWindow(ctx, tg, src, start))
	assert.Equal(t, `CALL "scratch_resources".system.register_partition('uploads', 'webhook_crm_contacts_raw', ARRAY['dt', 'hour', 'minute'], ARRAY['2026-09-24', '07', '15'], 's3://managed-resources/webhooks/crm-contacts/raw/dt=2026-09-24/hour=07/minute=15/')`, f.stmts[0])

	exists := &fakeExec{failOn: "register_partition", failWith: errors.New("query failed: Partition [dt=2026-09-24/hour=07/minute=15] is already registered with location s3://managed-resources/webhooks/crm-contacts/raw/dt=2026-09-24/hour=07/minute=15/")}
	assert.NoError(t, New(exists, "b").RegisterRawWindow(ctx, tg, src, start))
	other := &fakeExec{failOn: "register_partition", failWith: errors.New("boom")}
	assert.Error(t, New(other, "b").RegisterRawWindow(ctx, tg, src, start))
}

func TestProbe(t *testing.T) {
	f := &fakeExec{}
	require.NoError(t, New(f, "managed-resources").Probe(ctx, tg, src))
	require.Len(t, f.stmts, 4)
	assert.Equal(t, `SELECT count(*) FROM "scratch_resources"."uploads"."webhook_crm_contacts"`, f.stmts[0])
	assert.Contains(t, f.stmts[2], `ARRAY['1970-01-01', '00', '00'], 's3://managed-resources/webhooks/crm-contacts/compacted/probe/'`)
	assert.Contains(t, f.stmts[3], "unregister_partition")

	unreadable := &fakeExec{failOn: "SELECT count", failWith: errors.New("bucket does not exist")}
	err := New(unreadable, "managed-resources").Probe(ctx, tg, src)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "could not read the managed-resources bucket managed-resources")

	disabled := &fakeExec{failOn: ".system.register_partition(", failWith: errors.New("register_partition procedure is disabled")}
	assert.ErrorIs(t, New(disabled, "b").Probe(ctx, tg, src), ErrRegisterDisabled)

	// The refusal the reference install met (#1888): the scratch user held
	// "all" on the catalog and no procedures rule. The pre-check names the
	// rule to add, not only the engine's words.
	denied := &fakeExec{failOn: "unregister_partition", failWith: errors.New(
		"trino: query failed (200 OK): \"USER_ERROR: Access Denied: Cannot execute procedure scratch_resources.system.unregister_partition\"")}
	err = New(denied, "b").Probe(ctx, tg, src)
	require.ErrorIs(t, err, ErrProcedureDenied)
	assert.Contains(t, err.Error(), "the Trino user of connection "+tg.Connection+" may not EXECUTE scratch_resources.system.unregister_partition")
	assert.Contains(t, err.Error(), "add a procedures rule")
	assert.Contains(t, err.Error(), "docs/server/scratch-catalog.md#access-control")
	assert.Contains(t, err.Error(), "Access Denied", "the engine's own words stay in the message")

	syncDenied := &fakeExec{failOn: "sync_partition_metadata", failWith: errors.New(
		"Access Denied: Cannot execute procedure scratch_resources.system.sync_partition_metadata")}
	assert.ErrorIs(t, New(syncDenied, "b").SyncRaw(ctx, tg, src), ErrProcedureDenied)
}

func TestQuoting(t *testing.T) {
	assert.Equal(t, `"a""b"`, quoteIdent(`a"b`))
	assert.Equal(t, `'it''s'`, quoteLiteral("it's"))
	assert.Equal(t, "s3://b/x/", New(nil, "b").S3Location("/x/"))
}

// TestUnregisterRawWindow covers #2133: retention removes a released window's
// raw partition by name, a partition already gone is not an error, and any
// other refusal is.
func TestUnregisterRawWindow(t *testing.T) {
	start := time.Date(2026, 9, 24, 7, 15, 0, 0, time.UTC)
	f := &fakeExec{}
	require.NoError(t, New(f, "managed-resources").UnregisterRawWindow(ctx, tg, src, start))
	assert.Equal(t, `CALL "scratch_resources".system.unregister_partition('uploads', 'webhook_crm_contacts_raw', ARRAY['dt', 'hour', 'minute'], ARRAY['2026-09-24', '07', '15'])`, f.stmts[0])

	gone := &fakeExec{failOn: "unregister_partition", failWith: errors.New("Partition 'dt=2026-09-24/hour=07/minute=15' does not exist")}
	assert.NoError(t, New(gone, "b").UnregisterRawWindow(ctx, tg, src, start))
	other := &fakeExec{failOn: "unregister_partition", failWith: errors.New("boom")}
	err := New(other, "b").UnregisterRawWindow(ctx, tg, src, start)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unregistering raw window 2026-09-24 07:15")
}

// TestPartitionReadTime covers #2134: the read is of the raw table's
// partitions, and a failure names the table.
func TestPartitionReadTime(t *testing.T) {
	f := &fakeExec{}
	took, err := New(f, "b").PartitionReadTime(ctx, tg, src)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, took, time.Duration(0))
	assert.Equal(t, `SELECT count(*) FROM "scratch_resources"."uploads"."webhook_crm_contacts_raw$partitions"`, f.stmts[0])

	failing := &fakeExec{failOn: "$partitions", failWith: errors.New("timed out")}
	_, err = New(failing, "b").PartitionReadTime(ctx, tg, src)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "reading the partitions of webhook_crm_contacts_raw")
}
