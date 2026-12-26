// Package tablereconcile compares a connection's scratch schema with the
// table registrations on it and repairs what the platform can prove is its
// own (#2136).
//
// A table can exist with no registration (a registration that failed after
// the coordinator made its table, a restore, a statement run by hand), a
// registration can name a table that is gone, and a table can read somewhere
// its registration does not say. Nothing else lists those three, and the
// first could not be removed through the platform at all: unregistering takes
// a registration id, and an orphan has none.
//
// What is repaired is only what the platform can prove is its own: an orphan
// whose location is the directory of a file the platform stores, and a
// registration whose table is gone. Everything else is reported and left. A
// managed table (one with no external location, such as a managed script's
// working table) is never a registration's and is neither reported nor
// repaired (#2141).
package tablereconcile

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/tablelist"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/regrecord"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/srcdir"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/trino"
)

// Engine is what a reconcile asks the query engine. The Trino toolkit
// satisfies it.
type Engine interface {
	ScratchTarget(connection string) (trino.ScratchConfig, bool)
	ListTables(ctx context.Context, connection, catalog, schema string) ([]trino.SchemaTable, bool, error)
	TableLocation(ctx context.Context, connection, catalog, schema, table string) (location string, found bool, err error)
	TableExists(ctx context.Context, connection, catalog, schema, table string) (bool, error)
	Exec(ctx context.Context, connection, sql string) error
}

// Store is the half of the registration store a reconcile reads and writes.
// tableregister.Store satisfies it.
type Store interface {
	List(ctx context.Context, f tableregister.Filter) ([]tableregister.Registration, int, error)
	ByName(ctx context.Context, connection, catalog, schema, table string) (*tableregister.Registration, error)
	Get(ctx context.Context, id string) (*tableregister.Registration, error)
	DeleteAt(ctx context.Context, id string, revision int) error
}

// Auditor records a repair. tableregister.Registrar satisfies it.
type Auditor interface {
	AuditStatement(ctx context.Context, s tableregister.Statement)
}

// Names reads tables and the names of files. tablelist.Store satisfies it.
type Names interface {
	Rows(ctx context.Context, ids []string) (map[string]*tablelist.Row, error)
	FileNames(ctx context.Context, files []tablelist.Source) (map[tablelist.Source]string, error)
}

// Deps is what a Reconciler acts through.
type Deps struct {
	Engine Engine
	Store  Store
	Audit  Auditor
	// Names reads what people know tables and files by. Nil leaves the ids.
	Names Names
	// Locate reads a stored file by kind and id. Nil leaves only the
	// managed-resources layout to prove an orphan by.
	Locate tableregister.Locator
	// ResourceBucket is the managed-resources bucket: a location under its
	// resources/ prefix is a managed resource's directory whether or not the
	// resource still exists.
	ResourceBucket string
}

// Reconciler compares a connection's scratch schema with the registrations on
// it and repairs what can be proved.
type Reconciler struct {
	deps Deps
}

// New builds a Reconciler, or nil when the engine or the store is missing.
func New(deps Deps) *Reconciler {
	if deps.Engine == nil || deps.Store == nil || deps.Audit == nil {
		return nil
	}
	return &Reconciler{deps: deps}
}

// readLimit bounds the definitions read at once.
const readLimit = 8

// auditSource is the source a repair's audit event records.
const auditSource = "admin"

// Reconcile compares the scratch schema of a connection with the
// registrations on it.
func (c *Reconciler) Reconcile(ctx context.Context, connection string) (*Reconciliation, error) {
	target, ok := c.deps.Engine.ScratchTarget(connection)
	if !ok || !target.Configured() {
		return nil, tableregister.ErrNoScratchTarget
	}
	tables, truncated, err := c.deps.Engine.ListTables(ctx, connection, target.Catalog, target.Schema)
	if err != nil {
		return nil, fmt.Errorf("listing the scratch schema: %w", err)
	}
	regs, err := c.registrations(ctx, connection, target)
	if err != nil {
		return nil, err
	}
	out := &Reconciliation{
		Connection: connection, Catalog: target.Catalog, Schema: target.Schema, Truncated: truncated,
		Orphans: []Orphan{}, Missing: []Missing{}, Drifted: []Drifted{},
	}
	if !truncated {
		out.Missing = append(out.Missing, missing(tables, regs)...)
	}
	locations, err := c.locations(ctx, connection, target, tables, regs)
	if err != nil {
		return nil, err
	}
	c.classify(ctx, out, tables, regs, locations)
	if err := c.describe(ctx, out); err != nil {
		return nil, err
	}
	return out, nil
}

// missing are the registrations whose table is not in the schema.
func missing(tables []trino.SchemaTable, regs map[string]tableregister.Registration) []Missing {
	present := make(map[string]bool, len(tables))
	for _, t := range tables {
		present[t.Name] = true
	}
	var out []Missing
	for _, r := range regs {
		// A registration waiting on its first conversion has no table yet.
		if !present[r.Table] && r.Created() {
			out = append(out, Missing{Registration: r, Provable: r.SourceKind != tableregister.KindWebhook})
		}
	}
	return out
}

// describe adds what a person knows the found tables by: the names of their
// files, who made them and the version they were made for (#3431).
func (c *Reconciler) describe(ctx context.Context, out *Reconciliation) error {
	if c.deps.Names == nil {
		return nil
	}
	if err := c.describeTables(ctx, out); err != nil {
		return err
	}
	return c.nameSources(ctx, out.Orphans)
}

func (c *Reconciler) describeTables(ctx context.Context, out *Reconciliation) error {
	entries := make([]string, 0, len(out.Missing))
	for _, m := range out.Missing {
		entries = append(entries, m.Registration.ID)
	}
	for _, d := range out.Drifted {
		entries = append(entries, d.Registration.ID)
	}
	rows, err := c.deps.Names.Rows(ctx, entries)
	if err != nil {
		return fmt.Errorf("naming the files of the tables: %w", err)
	}
	for i := range out.Missing {
		out.Missing[i].Table = rows[out.Missing[i].Registration.ID]
	}
	for i := range out.Drifted {
		out.Drifted[i].Table = rows[out.Drifted[i].Registration.ID]
	}
	return nil
}

// nameSources names the files that tables without a registration were made
// from.
func (c *Reconciler) nameSources(ctx context.Context, orphans []Orphan) error {
	var files []*SourceRef
	var keys []tablelist.Source
	for _, o := range orphans {
		if o.Source != nil {
			files = append(files, o.Source)
			keys = append(keys, tablelist.Source{Kind: o.Source.Kind, ID: o.Source.ID})
		}
	}
	names, err := c.deps.Names.FileNames(ctx, keys)
	if err != nil {
		return fmt.Errorf("naming the files of the tables: %w", err)
	}
	for i, f := range files {
		f.Name = names[keys[i]]
	}
	return nil
}

// registrations reads every registration on the connection's scratch schema,
// keyed by table name.
func (c *Reconciler) registrations(
	ctx context.Context, connection string, target trino.ScratchConfig,
) (map[string]tableregister.Registration, error) {
	out := map[string]tableregister.Registration{}
	for offset := 0; ; offset += tableregister.MaxListLimit {
		page, total, err := c.deps.Store.List(ctx, tableregister.Filter{
			Connections: []string{connection}, Limit: tableregister.MaxListLimit, Offset: offset,
		})
		if err != nil {
			return nil, fmt.Errorf("listing the registrations: %w", err)
		}
		for _, r := range page {
			if r.Catalog == target.Catalog && r.Schema == target.Schema {
				out[r.Table] = r
			}
		}
		if offset+len(page) >= total || len(page) == 0 {
			return out, nil
		}
	}
}

// locations reads the location of every table that is not a view and is
// either unregistered or registered over a file, a few at a time.
func (c *Reconciler) locations(
	ctx context.Context, connection string, target trino.ScratchConfig,
	tables []trino.SchemaTable, regs map[string]tableregister.Registration,
) (map[string]string, error) {
	var names []string
	for _, t := range tables {
		if r, ok := regs[t.Name]; t.View || (ok && r.SourceKind == tableregister.KindWebhook) {
			continue
		}
		names = append(names, t.Name)
	}
	found := make([]string, len(names))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(readLimit)
	for i, name := range names {
		g.Go(func() error {
			loc, _, err := c.deps.Engine.TableLocation(gctx, connection, target.Catalog, target.Schema, name)
			if err != nil {
				return fmt.Errorf("reading the location of %s: %w", name, err)
			}
			found[i] = loc
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading the scratch tables: %w", err)
	}
	out := make(map[string]string, len(names))
	for i, name := range names {
		out[name] = found[i]
	}
	return out, nil
}

// classify sorts the tables whose locations were read into orphans and
// drifted registrations. A table under a webhook source's directory is that
// source's raw or compacted table and is neither.
func (c *Reconciler) classify(
	ctx context.Context, out *Reconciliation, tables []trino.SchemaTable,
	regs map[string]tableregister.Registration, locations map[string]string,
) {
	var webhookDirs []string
	for _, r := range regs {
		if r.SourceKind == tableregister.KindWebhook && r.Location != "" {
			webhookDirs = append(webhookDirs, r.Location)
		}
	}
	for _, t := range tables {
		loc, read := locations[t.Name]
		if !read {
			continue
		}
		if r, ok := regs[t.Name]; ok {
			if !srcdir.Same(r.Location, loc) {
				out.Drifted = append(out.Drifted, Drifted{Registration: r, Location: loc})
			}
			continue
		}
		// A managed table (no external location) is never a registration's,
		// which is an external table over a stored file: a managed script's
		// working tables are the case, and they are not orphans (#2141).
		if loc == "" || srcdir.Under(loc, webhookDirs) {
			continue
		}
		src := c.sourceAt(ctx, loc)
		out.Orphans = append(out.Orphans, Orphan{Table: t.Name, Location: loc, Source: src, Provable: src != nil})
	}
}

// sourceAt names the stored file a location is the directory of: a managed
// resource or a portal asset the platform holds whose own directory the
// location lies in, or, under the managed-resources bucket's resources/
// prefix, the resource its layout names whether or not it still exists. Nil
// for a location that is neither.
func (c *Reconciler) sourceAt(ctx context.Context, location string) *SourceRef {
	bucket, key, ok := srcdir.Split(location)
	if !ok {
		return nil
	}
	if ref := c.heldSourceAt(ctx, key, location); ref != nil {
		return ref
	}
	if c.deps.ResourceBucket != "" && bucket == c.deps.ResourceBucket {
		return resourceByLayout(key)
	}
	return nil
}

// heldSourceAt finds the stored file whose own directory the location lies
// in, trying each path segment of the key as its id.
func (c *Reconciler) heldSourceAt(ctx context.Context, key, location string) *SourceRef {
	if c.deps.Locate == nil {
		return nil
	}
	for _, kind := range []string{tableregister.KindResource, tableregister.KindAsset} {
		for _, id := range srcdir.CandidateIDs(key) {
			src, found := c.deps.Locate(ctx, kind, id)
			if found && srcdir.Owns(src.Bucket, src.ID, src.HeadKey, location) {
				return &SourceRef{Kind: kind, ID: id, Exists: true}
			}
		}
	}
	return nil
}

// The managed-resource key layout: resources/{scope}/{scope id}/{resource id}/...
const (
	resourceKeyRoot    = "resources"
	resourceIDSegment  = 3
	resourceKeyMinimum = resourceIDSegment + 2
)

// resourceByLayout reads the resource a managed-resources key names.
func resourceByLayout(key string) *SourceRef {
	parts := strings.Split(key, srcdir.Sep)
	if len(parts) < resourceKeyMinimum || parts[0] != resourceKeyRoot || parts[resourceIDSegment] == "" {
		return nil
	}
	return &SourceRef{Kind: tableregister.KindResource, ID: parts[resourceIDSegment]}
}

// Repair carries out the repairs asked for on a connection, each proved again
// at the moment it is made, and reports what each did. A repair that cannot
// be proved is reported, never made.
func (c *Reconciler) Repair(
	ctx context.Context, caller tableregister.Caller, connection string, items []RepairItem,
) ([]RepairOutcome, error) {
	target, ok := c.deps.Engine.ScratchTarget(connection)
	if !ok || !target.Configured() {
		return nil, tableregister.ErrNoScratchTarget
	}
	out := make([]RepairOutcome, 0, len(items))
	for _, it := range items {
		var reason string
		switch it.Action {
		case ActionDrop:
			reason = c.dropOrphan(ctx, caller, connection, target, it.Table)
		case ActionForget:
			reason = c.forgetMissing(ctx, caller, connection, it.RegistrationID)
		default:
			reason = "unknown action " + it.Action + "; drop or forget"
		}
		out = append(out, RepairOutcome{RepairItem: it, Done: reason == "", Reason: reason})
	}
	return out, nil
}

// unanswered is what a person reads when the connection or the database
// failed. What it said goes to the log.
func unanswered(ctx context.Context, doing string, err error) string {
	slog.WarnContext(ctx, "scratch tables: "+doing+" failed", "error", logsan.SanitizeForLog(err.Error()))
	return "The connection did not respond. Try again."
}

// dropOrphan drops a table with no registration whose location is a stored
// file's directory, and returns why it did not when it did not.
func (c *Reconciler) dropOrphan(
	ctx context.Context, caller tableregister.Caller, connection string, target trino.ScratchConfig, table string,
) string {
	reg, err := c.deps.Store.ByName(ctx, connection, target.Catalog, target.Schema, table)
	if err != nil {
		return unanswered(ctx, "reading the registrations", err)
	}
	if reg != nil {
		return "The table is already in the list. It was created from its file in the meantime."
	}
	location, found, err := c.deps.Engine.TableLocation(ctx, connection, target.Catalog, target.Schema, table)
	switch {
	case err != nil:
		return unanswered(ctx, "reading a leftover table", err)
	case !found:
		return "The table was already removed."
	case location == "":
		return "This is a managed table that was not created from a file. It was not changed."
	case c.sourceAt(ctx, location) == nil:
		return "The table was created outside the portal. It was not changed."
	}
	r := tableregister.Registration{
		Connection: connection, Catalog: target.Catalog, Schema: target.Schema, Table: table, Location: location,
	}
	stmt := regrecord.DropDDL(r)
	err = c.deps.Engine.Exec(ctx, connection, stmt)
	c.deps.Audit.AuditStatement(ctx, tableregister.Statement{
		Caller: caller, Registration: r, DDL: []string{stmt}, Source: auditSource, Err: err,
	})
	if err != nil {
		return unanswered(ctx, "removing a leftover table", err)
	}
	return ""
}

// forgetMissing deletes a registration whose table is gone, and returns why
// it did not when it did not.
func (c *Reconciler) forgetMissing(ctx context.Context, caller tableregister.Caller, connection, id string) string {
	reg, err := c.deps.Store.Get(ctx, id)
	if err != nil || reg == nil || reg.Connection != connection {
		return "The table is no longer in the list."
	}
	if reg.SourceKind == tableregister.KindWebhook {
		return "This table is managed by a webhook and is removed with it."
	}
	exists, err := c.deps.Engine.TableExists(ctx, connection, reg.Catalog, reg.Schema, reg.Table)
	switch {
	case err != nil:
		return unanswered(ctx, "looking up the table of an entry", err)
	case exists:
		return "The table exists again."
	}
	err = c.deps.Store.DeleteAt(ctx, reg.ID, reg.Revision)
	c.deps.Audit.AuditStatement(ctx, tableregister.Statement{
		Caller: caller, Registration: *reg, Source: auditSource, Err: errors.Join(errTableGone, err),
	})
	if regrecord.Changed(err) {
		return "The table was changed in the meantime. It was not changed again."
	}
	if err != nil {
		return unanswered(ctx, "removing an entry without a table", err)
	}
	return ""
}

// errTableGone is the cause a forgotten registration's audit event records.
var errTableGone = errors.New("the registration was removed because its table no longer exists")
