package projectwire

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appstore"
	"github.com/txn2/mcp-data-platform/internal/platform/connreach"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptflow/graphcache"
	"github.com/txn2/mcp-data-platform/internal/platform/scripthandler"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/platform/scripttx"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/script"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

// uses works out what a project's linked work uses from what the platform
// records (#2996): an automation's handlers (the webhook source each
// webhook handler names, the connection each call handler watches), the
// connections its source names, and the tables its runs read; an
// application's webhook source parts and database connection, and what its
// scripts use. A site declares nothing it uses.
type uses struct {
	handlers interface {
		List(ctx context.Context, f scripthandler.Filter) ([]scripthandler.Handler, int, error)
	}
	scripts interface {
		GetByID(ctx context.Context, id string) (*script.Script, error)
	}
	apps interface {
		GetByName(ctx context.Context, name string) (*application.Application, error)
	}
	lineage interface {
		TablesRead(ctx context.Context, scriptIDs []string) (map[string][]string, error)
	}
	// conns is the deployment's connections, and toolKind the connection
	// kind a tool reaches, which together name a use's connection by kind
	// and name (#2999): a trino_query on "warehouse" is the Trino
	// warehouse, not an S3 connection of the same name. Either nil names
	// a connection by its name alone.
	conns    func(ctx context.Context) []connreach.Connection
	toolKind func(tool string) string
}

// useSet gathers uses, each with the work using it, in the order found.
type useSet struct {
	order []string
	byKey map[string]*project.Use
	// conns is the deployment's connections, read once per set.
	conns  []connreach.Connection
	listed bool
}

func (s *useSet) add(kind, id string, by project.ItemRef) {
	if id == "" {
		return
	}
	key := kind + "\x00" + id
	u, ok := s.byKey[key]
	if !ok {
		u = &project.Use{Kind: kind, ID: id}
		s.byKey[key] = u
		s.order = append(s.order, key)
	}
	if !slices.Contains(u.By, by) {
		u.By = append(u.By, by)
	}
}

func (s *useSet) list() []project.Use {
	out := make([]project.Use, 0, len(s.order))
	for _, k := range s.order {
		out = append(out, *s.byKey[k])
	}
	return out
}

// Uses is what each linked work item uses.
func (u *uses) Uses(ctx context.Context, _ project.Actor, work []project.Item) ([]project.Use, error) {
	set := &useSet{byKey: map[string]*project.Use{}}
	// scriptsBy is which work items each script's uses are attributed to:
	// an automation itself, and an application for each of its scripts.
	scriptsBy := map[string][]project.ItemRef{}
	for _, w := range work {
		ref := project.ItemRef{Kind: w.Kind, ID: w.ID}
		switch w.Kind {
		case project.KindAutomation:
			scriptsBy[w.ID] = append(scriptsBy[w.ID], ref)
		case project.KindApplication:
			for _, id := range u.application(ctx, set, w.ID, ref) {
				scriptsBy[id] = append(scriptsBy[id], ref)
			}
		}
	}
	if len(scriptsBy) == 0 {
		return set.list(), nil
	}
	ids := make([]string, 0, len(scriptsBy))
	for id := range scriptsBy {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	if err := u.handlerUses(ctx, set, ids, scriptsBy); err != nil {
		return nil, err
	}
	u.sourceUses(ctx, set, ids, scriptsBy)
	if err := u.tableUses(ctx, set, ids, scriptsBy); err != nil {
		return nil, err
	}
	return set.list(), nil
}

// application adds an application's own uses and returns its script ids.
func (u *uses) application(ctx context.Context, set *useSet, name string, ref project.ItemRef) []string {
	app, err := u.apps.GetByName(ctx, name)
	if err != nil || app == nil {
		return nil
	}
	u.addConnection(ctx, set, app.Connection, []string{postgres.Kind}, ref)
	var scripts []string
	for _, p := range app.Parts {
		switch p.Kind {
		case application.KindSource:
			set.add(project.KindWebhookSource, p.ID, ref)
		case application.KindScript:
			scripts = append(scripts, p.ID)
		}
	}
	return scripts
}

// handlerUses adds the webhook source each webhook handler names and the
// connection each call handler watches.
func (u *uses) handlerUses(ctx context.Context, set *useSet, ids []string, by map[string][]project.ItemRef) error {
	handlers, _, err := u.handlers.List(ctx, scripthandler.Filter{ScriptIDs: ids, Limit: scripthandler.MaxListLimit})
	if err != nil {
		return fmt.Errorf("reading the handlers of the project's automations: %w", err)
	}
	for _, h := range handlers {
		kind, id := handlerUse(h)
		for _, ref := range by[h.ScriptID] {
			if kind == project.KindConnection {
				// A call handler names its connection and operations, not
				// its kind: every connection of the name is listed.
				u.addConnection(ctx, set, id, nil, ref)
				continue
			}
			set.add(kind, id, ref)
		}
	}
	return nil
}

// handlerUse is what one handler uses, "" for one that uses nothing.
func handlerUse(h scripthandler.Handler) (kind, id string) {
	switch h.Kind {
	case scripthandler.KindWebhook:
		return project.KindWebhookSource, h.Target
	case scripthandler.KindPolicy, scripthandler.KindTransform, scripthandler.KindWatch:
		conn, _, _ := strings.Cut(h.Target, " ")
		return project.KindConnection, conn
	}
	return "", ""
}

// sourceUses adds the connections each script's source names literally.
func (u *uses) sourceUses(ctx context.Context, set *useSet, ids []string, by map[string][]project.ItemRef) {
	named := make([][]namedConnection, len(ids))
	var g errgroup.Group
	g.SetLimit(sourcesAtOnce)
	for i, id := range ids {
		g.Go(func() error {
			named[i] = u.named(ctx, id)
			return nil
		})
	}
	_ = g.Wait() // a script that could not be read is left out
	for i, id := range ids {
		for _, conn := range named[i] {
			kinds := u.kindsVia(conn.via)
			for _, ref := range by[id] {
				u.addConnection(ctx, set, conn.name, kinds, ref)
			}
		}
	}
}

// named is the connections one script's source names, none for a script that
// could not be read.
func (u *uses) named(ctx context.Context, id string) []namedConnection {
	s, err := u.scripts.GetByID(ctx, id)
	if err != nil || s == nil {
		return nil
	}
	return connectionsNamed(s.Source)
}

// sourcesAtOnce is how many scripts are read beside each other.
const sourcesAtOnce = 4

// namedConnection is a connection a source names, and the tools it names it to.
type namedConnection struct {
	name string
	via  []string
}

// inSources is the connections of each source that was read, by its digest:
// they depend on the source alone, so nothing kept is ever out of date.
var inSources = graphcache.New[[]namedConnection](maxSources)

// maxSources is how many sources' connections are kept, a few names each.
const maxSources = 4096

func connectionsNamed(source string) []namedConnection {
	key := graphcache.KeyOf(source, nil)
	if kept, ok := inSources.Get(key); ok {
		return kept
	}
	report := scriptrun.Validate(source)
	out := make([]namedConnection, 0, len(report.Connections))
	for _, conn := range report.Connections {
		out = append(out, namedConnection{name: conn, via: report.ConnectionVia[conn]})
	}
	inSources.Put(key, out)
	return out
}

// ReadAhead reads the sources of the automations and applications linked to a
// project, so that the first request for what a project uses does not have to
// (#3633).
func ReadAhead(ctx context.Context, p *platform.Platform) error {
	work, err := linkedWork(ctx, p)
	if err != nil {
		return err
	}
	u := &uses{scripts: scriptstore.New(p.DB()), apps: appstore.New(p.DB())}
	set := &useSet{byKey: map[string]*project.Use{}, listed: true}
	for _, w := range work {
		ids := []string{w.ID}
		if w.Kind == project.KindApplication {
			ids = u.application(ctx, set, w.ID, w)
		}
		for _, id := range ids {
			if ctx.Err() != nil {
				return fmt.Errorf("what projects use: %w", ctx.Err())
			}
			u.named(ctx, id)
		}
	}
	return nil
}

// linkedWork is each automation and application linked to a project, once.
func linkedWork(ctx context.Context, p *platform.Platform) ([]project.ItemRef, error) {
	rows, err := p.DB().QueryContext(ctx, `SELECT DISTINCT kind, item_id FROM project_links WHERE kind IN ($1, $2) ORDER BY kind, item_id`,
		project.KindApplication, project.KindAutomation)
	if err != nil {
		return nil, fmt.Errorf("reading the work linked to projects: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []project.ItemRef
	for rows.Next() {
		var ref project.ItemRef
		if err := rows.Scan(&ref.Kind, &ref.ID); err != nil {
			return nil, fmt.Errorf("reading the work linked to projects: %w", err)
		}
		out = append(out, ref)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the work linked to projects: %w", err)
	}
	return out, nil
}

// tableUses adds the tables each script's runs read.
func (u *uses) tableUses(ctx context.Context, set *useSet, ids []string, by map[string][]project.ItemRef) error {
	if u.lineage == nil {
		return nil
	}
	read, err := u.lineage.TablesRead(ctx, ids)
	if err != nil {
		return fmt.Errorf("reading the tables the project's automations read: %w", err)
	}
	for _, id := range ids {
		for _, table := range read[id] {
			for _, ref := range by[id] {
				set.add(project.KindDataset, table, ref)
			}
		}
	}
	return nil
}

// lineageReads reads the tables scripts' runs read from catalog lineage.
type lineageReads struct{ db *sql.DB }

// maxTablesPerScript bounds the tables read for one script.
const maxTablesPerScript = 50

// TablesRead is the dataset references each script's recorded runs read,
// by script id.
func (l lineageReads) TablesRead(ctx context.Context, scriptIDs []string) (map[string][]string, error) {
	refs := make([]string, 0, len(scriptIDs))
	for _, id := range scriptIDs {
		refs = append(refs, refscheme.Script+id)
	}
	rows, err := l.db.QueryContext(ctx, `
		SELECT writer_ref, source_ref FROM (
		  SELECT DISTINCT writer_ref, source_ref,
		         dense_rank() OVER (PARTITION BY writer_ref ORDER BY source_ref) AS n
		    FROM catalog_lineage
		   WHERE writer_kind = 'script' AND writer_ref = ANY($1) AND source_ref LIKE 'mcp:dataset:%'
		) t WHERE n <= $2 ORDER BY writer_ref, source_ref`, pq.StringArray(refs), maxTablesPerScript)
	if err != nil {
		return nil, fmt.Errorf("reading script lineage: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string][]string{}
	for rows.Next() {
		var writer, source string
		if err := rows.Scan(&writer, &source); err != nil {
			return nil, fmt.Errorf("reading script lineage: %w", err)
		}
		id := strings.TrimPrefix(writer, refscheme.Script)
		out[id] = append(out[id], source)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading script lineage: %w", err)
	}
	return out, nil
}

// webhookSource is a source's summary, for an administrator and for the
// team of a project an administrator linked it to; anyone else, and every
// other surface, gets nothing. Nothing the source authenticates with is read.
func (i *items) webhookSource(ctx context.Context, actor project.Actor, name string) (project.Item, bool) {
	if i.webhooks == nil || (!actor.Admin && !project.Linked(ctx)) {
		return project.Item{}, false
	}
	got, err := i.webhooks.Summaries(ctx, []string{name}, time.Now())
	if err != nil {
		return project.Item{}, false
	}
	sum, ok := got[name]
	if !ok {
		return project.Item{}, false
	}
	it := project.Item{Name: sum.Name, Facts: map[string]any{
		"input": sum.Input, "status": sum.Health(), "events_last_day": sum.EventsLastDay,
		"last_event_at": sum.LastEventAt, "automations": i.readers(ctx, name), "keeps": keeps(&sum),
	}}
	if actor.Admin {
		it.Path = "/portal/admin/webhooks/" + urlSegment(name)
	}
	if lib, ok := i.sourceLibrary(actor, sum.Persona); ok {
		it.Facts["files"] = "/resources/lib/" + urlSegment(lib) + "/webhooks/" + urlSegment(name)
		it.Facts["files_folder"] = "persona/" + lib + "/webhooks/" + name
	}
	return it, true
}

// keeps is what a source saves in its library, in words (#3326).
func keeps(sum *whsource.Summary) string {
	every := fmt.Sprintf("one file per %d minutes, ", sum.EveryMinutes)
	if sum.EveryMinutes == whsource.DefaultCompactEveryMinutes {
		every = "one file per hour, "
	}
	switch sum.Input {
	case whsource.InputIMAP:
		return every + "containing all received messages and their attachments"
	case whsource.InputForm:
		return every + "containing all form submissions"
	}
	return every + "containing all received events"
}

// sourceLibrary is the library a source's files are kept in, when the actor
// reads it: the source's persona's library for a person holding that
// persona, and the administrator library for an administrator.
func (i *items) sourceLibrary(actor project.Actor, persona string) (string, bool) {
	if persona == "" {
		return i.adminPersona, actor.Admin && i.adminPersona != ""
	}
	return persona, actor.Admin || slices.Contains(actor.Personas, persona)
}

// readers is the automations whose webhook handlers name a source, by name.
// A script's definition is readable by everyone signed in.
func (i *items) readers(ctx context.Context, source string) []string {
	out := []string{}
	if i.handlers == nil {
		return out
	}
	handlers, _, err := i.handlers.List(ctx, scripthandler.Filter{Types: []string{scripthandler.KindWebhook}, Search: source, Limit: scripthandler.MaxListLimit})
	if err != nil {
		return out
	}
	for _, h := range handlers {
		if h.Target == source && !slices.Contains(out, h.ScriptName) {
			out = append(out, h.ScriptName)
		}
	}
	return out
}

// dataset is a catalog table, for a reader whose persona reaches its
// connection.
func (i *items) dataset(ctx context.Context, actor project.Actor, ref string) (project.Item, bool) {
	r, err := catalog.ParseRef(ref)
	if err != nil || r.Kind != catalog.KindDataset || i.catalog == nil {
		return project.Item{}, false
	}
	reach := func(reference string) bool { return i.reachesTable(ctx, actor, reference) }
	if !reach(ref) {
		return project.Item{}, false
	}
	ds, _, err := i.catalog.Current(ctx, r, reach)
	if err != nil || ds == nil {
		return project.Item{}, false
	}
	owners := make([]string, 0, len(ds.Aspects.Owners))
	for _, o := range ds.Aspects.Owners {
		owners = append(owners, o.Owner)
	}
	return project.Item{Name: ds.Name, Path: "/portal/knowledge/catalog?ref=" + queryValue(ref), Facts: map[string]any{
		"connection": r.Connection, "connection_kind": r.ConnectionKind, factPath: r.PathString(),
		factDescription: ds.Aspects.Description, "owners": owners, factUpdatedAt: ds.UpdatedAt,
	}}, true
}

// reachesTable reports whether the reader's persona reaches the connection a
// catalog reference is under. An administrator reaches them all.
func (i *items) reachesTable(ctx context.Context, actor project.Actor, reference string) bool {
	r, err := catalog.ParseRef(reference)
	if err != nil {
		return false
	}
	if actor.Admin {
		return true
	}
	_, ok := i.connection(ctx, actor, r.Connection)
	return ok
}

// webhookSources is every source as a linkable item, for an administrator;
// nobody else links one.
func (i *items) webhookSources(ctx context.Context, actor project.Actor) []project.Item {
	out := []project.Item{}
	if !actor.Admin || i.webhooks == nil {
		return out
	}
	all, err := i.webhooks.AllSummaries(ctx, time.Now())
	if err != nil {
		return out
	}
	for _, s := range all {
		out = append(out, project.Item{
			Kind: project.KindWebhookSource, ID: s.Name, Name: s.Name, Path: "/portal/admin/webhooks/" + urlSegment(s.Name),
			Facts: map[string]any{"input": s.Input, "status": s.Health()},
		})
	}
	return out
}

// webhookSummaries is the source summaries a project shows.
type webhookSummaries interface {
	Summaries(ctx context.Context, names []string, now time.Time) (map[string]whsource.Summary, error)
	AllSummaries(ctx context.Context, now time.Time) ([]whsource.Summary, error)
}

// kindsVia is the connection kinds the calls reaching a connection can
// reach (#2999): platform.query and platform.execute a Trino connection or
// an application database, the transaction members an application
// database, platform.call the kind of the tool it names. nil is any kind:
// a call whose tool is computed, or a tool no toolkit holds.
func (u *uses) kindsVia(via []string) []string {
	var out []string
	for _, v := range via {
		var kinds []string
		switch v {
		case scriptrun.CapabilityQuery, scriptrun.CapabilityExecute:
			kinds = []string{u.kindOf(scriptrun.ToolQuery), postgres.Kind}
		case scripttx.CapabilityTransaction, scripttx.CapabilityBatch, scripttx.CapabilityQueryIter,
			scripttx.CapabilityCopyIn, scripttx.CapabilityCopyOut:
			kinds = []string{postgres.Kind}
		default:
			kinds = []string{u.kindOf(v)}
		}
		if slices.Contains(kinds, "") {
			return nil
		}
		for _, k := range kinds {
			if !slices.Contains(out, k) {
				out = append(out, k)
			}
		}
	}
	return out
}

// kindOf is the connection kind a tool reaches, "" when unknown.
func (u *uses) kindOf(tool string) string {
	if u.toolKind == nil || tool == "" {
		return ""
	}
	return u.toolKind(tool)
}

// addConnection adds the use of the connection named name, once for each
// of the deployment's connections of that name whose kind is in kinds (any
// kind when kinds is nil), each by its kind and name
// (project.ConnectionID). A name no such connection holds is added by the
// name alone, which nothing resolves: the reader is told it is used and
// cannot be opened.
func (u *uses) addConnection(ctx context.Context, set *useSet, name string, kinds []string, by project.ItemRef) {
	if name == "" {
		return
	}
	if !set.listed && u.conns != nil {
		set.conns, set.listed = u.conns(ctx), true
	}
	added := false
	for _, c := range set.conns {
		if c.Name == name && (kinds == nil || slices.Contains(kinds, c.Kind)) {
			set.add(project.KindConnection, project.ConnectionID(c.Kind, c.Name), by)
			added = true
		}
	}
	if !added {
		set.add(project.KindConnection, name, by)
	}
}
