// Package whtable owns what a webhook source is in the query engine (#1870):
// two tables and the view readers name.
//
// webhook_{source}_raw is a JSON table over the raw segments, partitioned by
// dt, hour and minute in the Hive layout the receiver writes: one partition
// per compaction window, minute being the minute the window starts at.
// webhook_{source}_compacted is a Parquet table whose partitions are each
// registered at the directory of the managed resource holding that window.
// webhook_{source} is the view over both. Which side serves a window is written
// into the view's text as a cutover (#3241): windows starting before it are read
// from the compacted table, windows starting at or after it from the raw
// segments, and the few windows the cutover lists by name are read raw though
// they start before it. A query reads the view's text once, so both sides of
// one query agree on every window; the cutover is moved only by rewriting the
// view, after the partitions it moves a window onto are registered. Before
// #3241 the view left out of the raw side the windows the compacted table's
// $partitions listed, a second read of the catalog that a registration could
// fall between, so a query could count a window from neither side or both.
//
// Every statement runs through the Trino connection's Exec, the platform's one
// write path into Trino. Registering a partition at an explicit location needs
// the catalog to set hive.allow-register-partition-procedure=true; see
// docs/server/scratch-catalog.md.
package whtable

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/scratchcatalog"
	"github.com/txn2/mcp-data-platform/internal/webhook/whevent"
	"github.com/txn2/mcp-data-platform/internal/webhook/whlayout"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/trino"
)

// Executor runs a statement on a Trino connection and reports its scratch
// target. The Trino toolkit satisfies it.
type Executor interface {
	Exec(ctx context.Context, connection, sql string) error
	ScratchTarget(connection string) (trino.ScratchConfig, bool)
	AcceptsWrites(connection string) bool
}

// Refusals a source's connection can meet.
var (
	ErrNoScratchTarget = errors.New("this connection has no scratch catalog and schema configured, so a webhook source's table cannot be created on it")
	ErrReadOnly        = errors.New("this connection is read-only, so a webhook source's table cannot be created on it")
	// ErrRegisterDisabled is the catalog refusing register_partition. Each
	// compacted window is registered at its own resource's directory, which is
	// what the procedure is for, so a source cannot run without it.
	ErrRegisterDisabled = scratchcatalog.ErrRegisterDisabled
	// ErrProcedureDenied is the engine's access control refusing a partition
	// procedure to the connection's Trino user: a catalog rule does not grant
	// procedures, so the source cannot run until a procedures rule does.
	ErrProcedureDenied = scratchcatalog.ErrProcedureDenied
)

// Target is where a source's tables live.
type Target struct {
	Connection string
	Catalog    string
	Schema     string
}

// Tables creates and maintains sources' tables.
type Tables struct {
	exec   Executor
	bucket string
}

// New builds the table manager. bucket is the managed-resources bucket both
// the raw segments and the compacted windows are written to.
// closeParen ends a parenthesized clause.
const closeParen = ")"

func New(exec Executor, bucket string) *Tables {
	return &Tables{exec: exec, bucket: bucket}
}

// TargetFor resolves the connection a source names to its scratch catalog and
// schema, refusing one that has none or will not run write statements.
func (t *Tables) TargetFor(connection string) (Target, error) {
	sc, ok := t.exec.ScratchTarget(connection)
	if !ok || sc.Catalog == "" || sc.Schema == "" {
		return Target{}, ErrNoScratchTarget
	}
	if !t.exec.AcceptsWrites(connection) {
		return Target{}, ErrReadOnly
	}
	return Target{Connection: connection, Catalog: sc.Catalog, Schema: sc.Schema}, nil
}

// S3Location renders a key prefix in the bucket as the URI a table or
// partition location names.
func (t *Tables) S3Location(prefix string) string {
	return "s3://" + t.bucket + "/" + strings.TrimPrefix(prefix, "/")
}

// Create makes the source's schema, both tables and the view. Every statement
// is idempotent, so creating a source whose tables survived an earlier
// attempt finishes the job.
func (t *Tables) Create(ctx context.Context, tg Target, src whsource.Source) error {
	stmts := []string{
		"CREATE SCHEMA IF NOT EXISTS " + quoteIdent(tg.Catalog) + nameSep + quoteIdent(tg.Schema),
		t.createTable(tg, src.RawTableName(), whlayout.RawPrefix(src.Name), "JSON"),
		t.createTable(tg, src.CompactedTableName(), whlayout.CompactedPrefix(src.Name), "PARQUET"),
		// A new source has no compacted window: every window is read raw.
		ViewStatement(tg, src, Cutover{}),
	}
	for _, s := range stmts {
		if err := t.exec.Exec(ctx, tg.Connection, s); err != nil {
			return fmt.Errorf("creating the table of webhook source %s: %w", src.Name, err)
		}
	}
	return nil
}

// Drop removes the view and both tables. The objects under them are the
// compactor's to delete; a dropped external table leaves its files.
func (t *Tables) Drop(ctx context.Context, tg Target, src whsource.Source) error {
	var errs []error
	for _, s := range []string{
		"DROP VIEW IF EXISTS " + qualified(tg, src.TableName()),
		"DROP TABLE IF EXISTS " + qualified(tg, src.RawTableName()),
		"DROP TABLE IF EXISTS " + qualified(tg, src.CompactedTableName()),
	} {
		if err := t.exec.Exec(ctx, tg.Connection, s); err != nil {
			errs = append(errs, err)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("dropping the tables of webhook source %s: %w", src.Name, err)
	}
	return nil
}

// PartitionColumns are the partition columns of both tables and the view, in
// order: the UTC date, hour and minute a window starts at.
var PartitionColumns = []string{"dt", "hour", "minute"}

// partitionArray is PartitionColumns as the ARRAY literal the partition
// procedures and the table properties take.
const partitionArray = "ARRAY['dt', 'hour', 'minute']"

// columnDefs are the columns both tables declare, then the partition columns.
func columnDefs() string {
	cols := make([]string, 0, len(whevent.Columns))
	for _, c := range whevent.Columns {
		typ := "varchar"
		if c == "received_at" || c == "landed_at" {
			typ = "timestamp(6)"
		}
		cols = append(cols, quoteIdent(c)+" "+typ)
	}
	for _, c := range PartitionColumns {
		cols = append(cols, quoteIdent(c)+" varchar")
	}
	return strings.Join(cols, listSep)
}

// createTable renders one partitioned external table.
func (t *Tables) createTable(tg Target, table, prefix, format string) string {
	return "CREATE TABLE IF NOT EXISTS " + qualified(tg, table) + " (" + columnDefs() +
		") WITH (external_location = " + quoteLiteral(t.S3Location(prefix)) +
		", format = '" + format + "', partitioned_by = " + partitionArray + ")"
}

// Cutover is which side of the view serves each window (#3241). Windows
// starting before Before are read from the compacted table, windows starting at
// or after it from the raw segments, and the windows Raw lists are read raw
// though they start before Before: a window owed a compaction whose raw
// segments are all still there, which is what lets a window be compacted again
// without the view reading it from a partition that is being moved. The zero
// Cutover reads every window raw.
type Cutover struct {
	Before time.Time
	Raw    []time.Time
}

// ViewStatement renders the view readers name. Each window is read from
// exactly one side, chosen by cut, which the statement holds as literals: a
// query reads it once with the view's text, so its two sides never disagree.
//
// The raw side keeps one event per event id in each window, the earliest
// received and then the earliest landed, which is the event compaction keeps
// (#2140). A window's raw files can hold an event more than once: a sender's
// retry, and an object a release before this one merged segments into. Read
// raw, the window answers what it will answer compacted.
//
// Both sides are filtered on the partition columns alone, compared column by
// column as the zero-padded strings the partitions are named with, so the
// engine prunes the partitions a side does not read instead of opening them.
func ViewStatement(tg Target, src whsource.Source, cut Cutover) string {
	cols := make([]string, 0, len(whevent.Columns))
	for _, c := range append(append([]string{}, whevent.Columns...), PartitionColumns...) {
		cols = append(cols, quoteIdent(c))
	}
	list := strings.Join(cols, listSep)
	before, named := beforeWindow(cut.Before), namedWindows(cut.Raw)
	compacted, raw := before, "NOT "+before
	if named != "" {
		compacted = before + " AND NOT " + named
		raw = "(NOT " + before + " OR " + named + ")"
	}
	first := `row_number() OVER (PARTITION BY "dt", "hour", "minute", "event_id" ORDER BY "received_at", "landed_at")`
	return "CREATE OR REPLACE VIEW " + qualified(tg, src.TableName()) + " SECURITY INVOKER AS " +
		"SELECT " + list + " FROM " + qualified(tg, src.CompactedTableName()) + " WHERE " + compacted +
		" UNION ALL SELECT " + list + " FROM (SELECT " + list + listSep + first + " AS \"first\" FROM " + qualified(tg, src.RawTableName()) +
		" WHERE " + raw + ")" +
		" WHERE \"first\" = 1"
}

// beforeWindow is the predicate of a window starting before start, over the
// partition columns: dt < D OR (dt = D AND (hour < H OR (hour = H AND minute <
// M))). The zero time names a date no window has, so it holds for none.
func beforeWindow(start time.Time) string {
	dt, hh, mm := whlayout.PartitionValues(start)
	return `("dt" < ` + quoteLiteral(dt) + ` OR ("dt" = ` + quoteLiteral(dt) + ` AND ("hour" < ` + quoteLiteral(hh) +
		` OR ("hour" = ` + quoteLiteral(hh) + ` AND "minute" < ` + quoteLiteral(mm) + `))))`
}

// namedWindows is the predicate of a row in one of the windows starting at
// starts, "" for none.
func namedWindows(starts []time.Time) string {
	if len(starts) == 0 {
		return ""
	}
	terms := make([]string, 0, len(starts))
	for _, start := range starts {
		dt, hh, mm := whlayout.PartitionValues(start)
		terms = append(terms, `("dt" = `+quoteLiteral(dt)+` AND "hour" = `+quoteLiteral(hh)+` AND "minute" = `+quoteLiteral(mm)+`)`)
	}
	return "(" + strings.Join(terms, " OR ") + closeParen
}

// ReplaceView writes the source's view with cut. The statement is idempotent,
// so a view already current is rewritten unchanged.
func (t *Tables) ReplaceView(ctx context.Context, tg Target, src whsource.Source, cut Cutover) error {
	if err := t.exec.Exec(ctx, tg.Connection, ViewStatement(tg, src, cut)); err != nil {
		return fmt.Errorf("replacing the view of webhook source %s: %w", src.Name, err)
	}
	return nil
}

// SyncRaw makes the raw table's partitions match the window directories that
// exist: a window a segment was just written into becomes readable, and a
// window whose segments retention deleted stops being listed.
//
// It lists the raw table's whole location, every segment of every window raw
// retention keeps, so it is an administrator's repair and never part of a
// retention pass (#2133): retention registers and unregisters the windows it
// changed by name.
func (t *Tables) SyncRaw(ctx context.Context, tg Target, src whsource.Source) error {
	stmt := "CALL " + quoteIdent(tg.Catalog) + ".system.sync_partition_metadata(" +
		quoteLiteral(tg.Schema) + listSep + quoteLiteral(src.RawTableName()) + ", 'FULL')"
	if err := t.exec.Exec(ctx, tg.Connection, stmt); err != nil {
		return classify(tg, fmt.Errorf("syncing the raw partitions of webhook source %s: %w", src.Name, err))
	}
	return nil
}

// RegisterWindow points a window's compacted partition at location,
// replacing where it pointed before. The view reads it once its cutover puts
// the window on the compacted side.
func (t *Tables) RegisterWindow(ctx context.Context, tg Target, src whsource.Source, start time.Time, location string) error {
	if err := t.UnregisterWindow(ctx, tg, src, start); err != nil {
		return err
	}
	stmt := partitionCall(tg, "register_partition", src.CompactedTableName(), start, location)
	if err := t.exec.Exec(ctx, tg.Connection, stmt); err != nil {
		return classify(tg, fmt.Errorf("registering window %s of webhook source %s: %w", windowName(start), src.Name, err))
	}
	return nil
}

// RegisterRawWindow makes a new window's raw segments readable at once,
// rather than at the next sync. The receiver calls it when it writes the
// first segment of a window, which is what lets an event be queried as soon
// as it is acknowledged. A window already registered is left as it is.
func (t *Tables) RegisterRawWindow(ctx context.Context, tg Target, src whsource.Source, start time.Time) error {
	stmt := partitionCall(tg, "register_partition", src.RawTableName(), start, t.S3Location(whlayout.WindowPrefix(src.Name, start)))
	err := t.exec.Exec(ctx, tg.Connection, stmt)
	if err == nil || strings.Contains(err.Error(), "] is already registered") {
		return nil
	}
	return classify(tg, fmt.Errorf("registering raw window %s of webhook source %s: %w", windowName(start), src.Name, err))
}

// UnregisterRawWindow removes a window's raw partition, before retention
// deletes its segments (#3037), so no query planned after it opens them and the
// raw table does not list a directory that holds nothing (#2133). A window with no raw partition is already unregistered.
func (t *Tables) UnregisterRawWindow(ctx context.Context, tg Target, src whsource.Source, start time.Time) error {
	stmt := partitionCall(tg, "unregister_partition", src.RawTableName(), start, "")
	err := t.exec.Exec(ctx, tg.Connection, stmt)
	if err == nil || partitionMissing(err) {
		return nil
	}
	return classify(tg, fmt.Errorf("unregistering raw window %s of webhook source %s: %w", windowName(start), src.Name, err))
}

// UnregisterWindow removes a window's compacted partition. A window with no
// partition is already unregistered.
func (t *Tables) UnregisterWindow(ctx context.Context, tg Target, src whsource.Source, start time.Time) error {
	stmt := partitionCall(tg, "unregister_partition", src.CompactedTableName(), start, "")
	err := t.exec.Exec(ctx, tg.Connection, stmt)
	if err == nil || partitionMissing(err) {
		return nil
	}
	return classify(tg, fmt.Errorf("unregistering window %s of webhook source %s: %w", windowName(start), src.Name, err))
}

// windowName is a window's partition values as an error names them.
func windowName(start time.Time) string {
	dt, hh, mm := whlayout.PartitionValues(start)
	return dt + " " + hh + ":" + mm
}

// Probe proves a connection can hold a source: the catalog reads the managed
// resources bucket, and allows register_partition. It runs against the
// source's own tables, which Create has made, by registering and removing a
// window that holds nothing.
func (t *Tables) Probe(ctx context.Context, tg Target, src whsource.Source) error {
	count := "SELECT count(*) FROM " + qualified(tg, src.TableName())
	if err := t.exec.Exec(ctx, tg.Connection, count); err != nil {
		return fmt.Errorf("the scratch catalog of connection %s could not read the managed-resources bucket %s: %w",
			tg.Connection, t.bucket, err)
	}
	probe := time.Unix(0, 0).UTC()
	if err := t.RegisterWindow(ctx, tg, src, probe, t.S3Location(whlayout.CompactedPrefix(src.Name)+"probe/")); err != nil {
		return err
	}
	return t.UnregisterWindow(ctx, tg, src, probe)
}

// PartitionReadTime reads the raw table's partitions once and reports how long
// it took (#2134). On a file metastore every partition lookup is object-store
// lists and reads unless the catalog caches them, and a slow read here is
// what the compactor's partition calls and every reader of the view pay.
func (t *Tables) PartitionReadTime(ctx context.Context, tg Target, src whsource.Source) (time.Duration, error) {
	stmt := "SELECT count(*) FROM " + qualified(tg, src.RawTableName()+"$partitions")
	began := time.Now()
	if err := t.exec.Exec(ctx, tg.Connection, stmt); err != nil {
		return 0, fmt.Errorf("reading the partitions of %s: %w", src.RawTableName(), err)
	}
	return time.Since(began), nil
}

// partitionMissing reports the catalog's answer for a partition that is not
// registered: "Partition 'dt=2026-09-24/hour=07/minute=00' does not exist".
func partitionMissing(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "Partition '") && strings.Contains(msg, "' does not exist")
}

// classify turns the catalog's refusal of the partition procedures, by its
// properties or by access control, into the sentence an operator acts on.
func classify(tg Target, err error) error {
	return scratchcatalog.Classify(tg.Connection, tg.Catalog, err)
}

// partitionCall renders a call of the catalog's register_partition or
// unregister_partition for one window of a table; location is empty for
// unregister_partition, which takes none.
func partitionCall(tg Target, procedure, table string, start time.Time, location string) string {
	dt, hh, mm := whlayout.PartitionValues(start)
	args := []string{
		quoteLiteral(tg.Schema), quoteLiteral(table), partitionArray,
		"ARRAY[" + quoteLiteral(dt) + listSep + quoteLiteral(hh) + listSep + quoteLiteral(mm) + "]",
	}
	if location != "" {
		args = append(args, quoteLiteral(location))
	}
	return "CALL " + quoteIdent(tg.Catalog) + ".system." + procedure + "(" + strings.Join(args, listSep) + ")"
}

// listSep and nameSep join a statement's argument list and a qualified name.
const (
	listSep = ", "
	nameSep = "."
)

func qualified(tg Target, table string) string {
	return strings.Join([]string{quoteIdent(tg.Catalog), quoteIdent(tg.Schema), quoteIdent(table)}, nameSep)
}

func quoteIdent(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

func quoteLiteral(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
