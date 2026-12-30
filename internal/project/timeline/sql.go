package timeline

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/project/worksql"
)

// Actions is every action an entry has, a project's own first.
var Actions = []string{
	projectevent.Created, projectevent.Renamed, projectevent.Described, projectevent.Archived, projectevent.Reopened, projectevent.Moved,
	projectevent.Related, projectevent.Unrelated, projectevent.MemberAdded, projectevent.RoleChanged, projectevent.MemberGone,
	projectevent.Linked, projectevent.Unlinked, projectevent.GroupAdded, projectevent.GroupRemoved, projectevent.AttributeSet,
	projectevent.KeyChanged, projectevent.EpicCreated, projectevent.EpicStatus, projectevent.EpicOwner, projectevent.EpicDue,
	projectevent.WorkCreated, projectevent.WorkState, projectevent.WorkAssigned, projectevent.WorkDue, projectevent.WorkMoved,
	projectevent.WorkArchived, projectevent.WorkRestored, projectevent.WorkRenamed, projectevent.WorkDescribed,
	projectevent.EpicRenamed, projectevent.EpicDescribed, projectevent.PageMoved, projectevent.PageDeleted, projectevent.PageRestored,
	projectevent.LogEntryAdded, projectevent.LogEntryChanged, projectevent.LogEntryRemoved, projectevent.LogOn, projectevent.LogOff,
	ActionPublished, ActionUnpublished, ActionPromoted, ActionRolledBack, ActionReleased, ActionImported, ActionEnvironment,
	ActionSaved, ActionRestored, ActionApproved, ActionMarked, ActionVerified, ActionRan,
}

// row is one entry as the store reads it: references and numbers, named by the
// view.
type row struct {
	key, kind, action, actor string
	at                       time.Time
	agent                    bool
	project, item, subject   string
	// n and m are a release, a version or a count and the one it came from; from
	// and to are the words beside them.
	n, m           int
	from, to, note string
	// ref is a work item's key and number, and outcome how its last closing
	// ended.
	ref, outcome string
}

// whatSQL is what a change c is, in the few words the page's filter offers: a
// project has forty actions, and a reader looks for "closed" or "released".
const whatSQL = `CASE
	WHEN c.action = 'work_state' AND c.to_value = 'closed' THEN 'close'
	WHEN c.action IN ('created', 'work_created', 'epic_created', 'imported') THEN 'made'
	WHEN c.action = 'saved' AND c.n = 1 THEN CASE c.kind WHEN 'resource' THEN 'up' ELSE 'made' END
	WHEN c.action = 'saved' AND c.kind = 'knowledge_page' THEN 'edit'
	WHEN c.action IN ('described', 'work_described', 'epic_described') THEN 'desc'
	WHEN c.action IN ('attribute_changed', 'attribute_group_added', 'attribute_group_removed') THEN 'attr'
	WHEN c.action = 'member_added' THEN 'in'
	WHEN c.action = 'member_removed' THEN 'out'
	WHEN c.action = 'role_changed' THEN 'role'
	WHEN c.action = 'linked' THEN 'link'
	WHEN c.action = 'unlinked' THEN 'unlink'
	WHEN c.action IN ('work_state', 'work_assigned', 'work_archived', 'work_restored', 'page_moved') THEN 'state'
	WHEN c.action IN ('page_deleted', 'page_restored') THEN 'gone'
	WHEN c.action IN ('work_due', 'epic_due') THEN 'due'
	WHEN c.action IN ('work_moved', 'released', 'promoted', 'published') OR (c.action = 'approved' AND c.kind = 'prompt') THEN 'rel'
	WHEN c.action = 'log_entry_added' THEN 'log_add'
	WHEN c.action = 'log_entry_changed' THEN 'log_change'
	WHEN c.action = 'log_entry_removed' THEN 'log_remove'
	WHEN c.action IN ('log_on', 'log_off') THEN 'log'
	WHEN c.action = 'rolled_back' THEN 'back'
	WHEN c.action = 'environment_changed' THEN 'env'
	WHEN c.action IN ('saved', 'approved', 'verified') THEN 'ver'
	ELSE 'edit' END`

// whatWords is the name of each what, in the order the filter lists them.
var whatWords = [][2]string{
	{"made", "created"},
	{"desc", "description changed"},
	{"attr", "attribute changed"},
	{"in", "added to the team"},
	{"out", "removed from the team"},
	{"role", "role changed"},
	{"link", "linked"},
	{"unlink", "unlinked"},
	{"log_add", "entry recorded"},
	{"log_change", "entry changed"},
	{"log_remove", "entry deleted"},
	{"log", "log turned on or off"},
	{"state", "status changed"},
	{"close", "closed"},
	{"due", "due date changed"},
	{"rel", "released"},
	{"back", "rolled back"},
	{"env", "environment changed"},
	{"gone", "deleted or restored"},
	{whatRan, "runs"},
	{"ver", "new version"},
	{"edit", "changed"},
	{"up", "uploaded"},
}

// whatOfKind is the names that differ for one kind.
var whatOfKind = map[string]string{
	KindWork + ":rel": "linked to another item", KindWork + ":edit": "epic changed", KindProject + ":edit": "name, location or status changed",
	project.KindPrompt + ":rel": "current version changed", project.KindAsset + ":rel": "version published",
}

// rowColumns is what every source answers, in this order.
const rowColumns = `key, at, kind, action, actor, agent, project, item, subject, n, m, from_value, to_value, note, ref, outcome`

// source is one history read in place. Its statement answers rowColumns, reads
// only the items in i (or the covered projects) and filters as that kind's own
// history page does for the reader.
type source struct {
	kind    string
	actions []string
	sql     func(a *args) string
}

// sources is every history but the runs, which are days and not changes.
func sources() []source {
	return []source{
		{KindProject, Actions[:slices.Index(Actions, ActionPublished)], projectSQL},
		{project.KindSite, []string{ActionPublished, ActionPromoted, ActionRolledBack, ActionReleased, ActionEnvironment}, fixed(siteSQL)},
		{project.KindApplication, []string{ActionReleased, ActionRolledBack, ActionImported}, fixed(releaseSQL)},
		{project.KindApplication, []string{ActionPromoted, ActionRolledBack}, fixed(moveSQL)},
		{project.KindAutomation, []string{ActionSaved}, fixed(automationSQL)},
		{project.KindAsset, []string{ActionSaved}, fixed(assetSQL)},
		{project.KindAsset, []string{ActionMarked, ActionVerified, ActionPublished, ActionUnpublished}, fixed(markSQL)},
		{project.KindKnowledgePage, []string{ActionSaved}, pageSQL},
		{project.KindResource, []string{ActionSaved, ActionRestored}, resourceSQL},
		{project.KindPrompt, []string{ActionSaved}, fixed(promptSQL)},
		{project.KindPrompt, []string{ActionApproved}, fixed(approvalSQL)},
	}
}

// fixed is a source whose statement takes no argument of its own, written from
// its first column on.
func fixed(q string) func(*args) string { return func(*args) string { return "\n\tSELECT " + q } }

// projectSQL is the projects' own changes. A change to a managers-only
// attribute, by what it was when changed or is now, is read by a project's
// managers alone, and so is one to an attribute that is gone or to a group that
// holds nothing readers see. A link names an
// item the reader opens or is not there; a secret's link is there for all and
// named by the view; a relation is there for whoever opens the other project.
func projectSQL(a *args) string {
	managed, opens := "e.project_id "+among(a.managed()), a.opens()
	return `
	SELECT 'p' || e.id, e.created_at, 'project', e.action, e.actor, e.by_agent, e.project_id, e.subject_id, e.subject_kind, CASE WHEN ` + ofItem + ` THEN 1 ELSE 0 END, 0,
	       CASE WHEN ` + ofItem + ` THEN COALESCE(wp.title, '') ELSE ` + epicTitle("e.from_value") + ` END, ` + epicTitle("e.to_value") + `, COALESCE(at.label, g.label, wp.title, ''),
	       CASE WHEN pw.page_id IS NULL THEN '' ELSE pj.work_key || '-' || pw.number END, CASE WHEN e.action = 'work_state' AND row_number() OVER (PARTITION BY e.action, e.subject_id ORDER BY e.id DESC) = 1 THEN COALESCE(oc.text_value, '') ELSE '' END
	  FROM project_events e
	  LEFT JOIN attributes at ON e.subject_kind = 'attribute' AND at.id = e.subject_id
	  LEFT JOIN attribute_groups g ON e.subject_kind IN ('attribute_group', 'log_entry') AND g.id = CASE e.subject_kind WHEN 'log_entry' THEN e.to_value ELSE e.subject_id END
	  LEFT JOIN portal_knowledge_pages wp ON e.subject_kind IN ('work_item', 'epic', 'project_page', 'attribute', 'log_entry')
	       AND wp.id = CASE WHEN e.subject_kind IN ('attribute', 'log_entry') THEN e.from_value ELSE e.subject_id END AND wp.project_id = e.project_id
	       AND (wp.deleted_at IS NULL OR e.subject_kind = 'project_page')
	  LEFT JOIN project_work pw ON pw.page_id = wp.id
	  JOIN projects pj ON pj.id = e.project_id` + worksql.Value("oc", "wp.id", worksql.Outcome) + `
	 WHERE e.project_id = ANY(` + a.projects() + `)
	   AND (NOT e.managers_only OR ` + managed + `)
	   AND (e.subject_kind <> 'attribute' OR at.visibility = 'readers' OR ` + managed + `)
	   AND (e.subject_kind <> 'attribute_group' OR ` + managed + `
	        OR EXISTS (SELECT 1 FROM attributes ga WHERE ga.group_id = g.id AND ga.visibility = 'readers' AND NOT ga.retired))
	   AND (e.action <> 'linked' OR e.subject_kind = 'secret' OR e.subject_kind || '/' || e.subject_id = ANY(` + opens + `))
	   AND (e.action NOT IN ('related', 'unrelated') OR 'project/' || e.subject_id = ANY(` + opens + `))`
}

// ofItem is a change to an attribute of an epic or a work item, or to what is
// recorded on one, whose page the entry holds where another has the value before
// (#3711, #3712).
const ofItem = `(e.subject_kind IN ('attribute', 'log_entry') AND e.from_value <> '')`

// epicTitle is a value of a change, with the epic's title for its id where a
// work item went from one epic to another. Epics are pages of the same project.
func epicTitle(value string) string {
	return `CASE WHEN e.action <> 'work_moved' THEN ` + value + ` ELSE COALESCE((SELECT ep.title FROM portal_knowledge_pages ep
	         WHERE ep.id = ` + value + ` AND ep.project_id = e.project_id AND ep.deleted_at IS NULL), '') END`
}

// A site's history is its deployments: all of them for whoever manages it, and
// for anyone else those of the environments they open. The note is the
// release's.
const siteSQL = `
	'sd' || d.id, d.created_at, 'site',
	       CASE d.action WHEN 'publish' THEN 'published' WHEN 'branch' THEN 'published' WHEN 'promote' THEN 'promoted' WHEN 'rollback' THEN 'rolled_back'
	                     WHEN 'application' THEN 'released' ELSE 'environment_changed' END,
	       d.actor, d.by_agent OR d.decided_by <> '', i.project, i.item, d.action, d.to_release, d.from_release,
	       CASE WHEN d.action IN ('rename', 'redirect') THEN d.detail ELSE '' END, d.environment,
	       CASE WHEN d.action = 'publish' THEN COALESCE(r.note, '') ELSE '' END, '', ''
	  FROM i JOIN sites s ON s.name = i.key JOIN site_deployments d ON d.site_id = s.id
	  LEFT JOIN site_releases r ON r.site_id = s.id AND r.number = d.to_release
	 WHERE i.kind = 'site' AND (i.whole OR (d.removed_at IS NULL AND d.environment = ANY(i.envs)))`

const releaseSQL = `
	'ar' || r.application_id || '/' || r.number, r.created_at, 'application',
	       CASE r.action WHEN 'rollback' THEN 'rolled_back' WHEN 'import' THEN 'imported' ELSE 'released' END,
	       r.created_by, r.by_agent OR COALESCE(r.changes ->> 'decided_by', '') <> '', i.project, i.item, '', r.number, r.restored, '', '', r.note, '', ''
	  FROM i JOIN applications a ON a.name = i.key JOIN application_releases r ON r.application_id = a.id
	 WHERE i.kind = 'application'`

const moveSQL = `
	'am' || m.id, m.created_at, 'application', CASE m.action WHEN 'rollback' THEN 'rolled_back' ELSE 'promoted' END,
	       m.actor, m.by_agent, i.project, i.item, '', m.to_release, m.from_release, '', m.environment, '', '', ''
	  FROM i JOIN applications a ON a.name = i.key JOIN application_moves m ON m.application_id = a.id
	 WHERE i.kind = 'application'`

const automationSQL = `
	'sv' || v.id, v.created_at, 'automation', 'saved', v.author, v.by_agent, i.project, i.item, '', v.version, 0, '', '', v.change_summary, '', ''
	  FROM i JOIN script_versions v ON v.script_id = i.uid
	 WHERE i.kind = 'automation'`

const assetSQL = `
	'av' || v.id, v.created_at, 'asset', 'saved', v.created_by, v.by_agent, i.project, i.item, '', v.version, 0, '', '', v.change_summary, '', ''
	  FROM i JOIN portal_asset_versions v ON v.asset_id = i.key
	 WHERE i.kind = 'asset' AND i.versions AND (i.newest = 0 OR v.version <= i.newest)`

// Whoever opens an asset reads its marks and what version it publishes.
const markSQL = `
	'ae' || m.id, m.at, 'asset',
	       CASE m.kind WHEN 'status' THEN 'marked' WHEN 'verification' THEN 'verified'
	                   ELSE CASE WHEN m.to_value = '' THEN 'unpublished' ELSE 'published' END END,
	       m.actor, m.by_agent, i.project, i.item, m.kind, 0, 0, m.from_value, m.to_value, m.note, '', ''
	  FROM i JOIN portal_asset_mark_events m ON m.asset_id = i.key
	 WHERE i.kind = 'asset'`

// pageSQL is the linked pages and the pages the projects own, which everyone on
// the team reads. The first version of the first page is the project's creation, which
// has an entry.
func pageSQL(a *args) string {
	own := "p.project_id " + among(a.projects())
	return `
	SELECT 'kv' || v.id, v.created_at, 'knowledge_page', 'saved', v.created_by, v.by_agent, i.project, i.item, '', v.version, 0, '', '', v.change_summary, '', ''
	  FROM i JOIN portal_knowledge_pages p ON p.id = i.key JOIN portal_knowledge_page_versions v ON v.page_id = p.id
	 WHERE i.kind = 'knowledge_page' AND (` + own + `) IS NOT TRUE
	UNION ALL
	SELECT 'kv' || v.id, v.created_at, 'knowledge_page', 'saved', v.created_by, v.by_agent, p.project_id, p.id, 'own', v.version, 0, p.title, '', v.change_summary, '', ''
	  FROM portal_knowledge_pages p JOIN portal_knowledge_page_versions v ON v.page_id = p.id
	 WHERE ` + own + ` AND p.deleted_at IS NULL AND p.work_kind IS NULL
	   AND NOT (v.version = 1 AND EXISTS (SELECT 1 FROM projects b WHERE b.id = p.project_id AND b.brief_page_id = p.id))`
}

// resourceSQL is the linked files and the projects' own, which everyone on the
// team opens.
func resourceSQL(a *args) string {
	return "\n\tSELECT " + fileSQL + `
	UNION ALL
	SELECT 'rv' || v.resource_id || '/' || v.version, v.created_at, 'resource', CASE WHEN v.restored_from IS NULL THEN 'saved' ELSE 'restored' END,
	       COALESCE(NULLIF(v.uploader_email, ''), v.uploader_sub), v.by_agent, f.scope_id, f.id, 'own', v.version, COALESCE(v.restored_from, 0),
	       COALESCE(NULLIF(f.display_name, ''), f.filename), '', v.change_summary, '', ''
	  FROM resources f JOIN resource_versions v ON v.resource_id = f.id
	 WHERE f.scope = 'project' AND f.scope_id ` + among(a.projects()) + ` AND f.deleted_at IS NULL
	   AND NOT EXISTS (SELECT 1 FROM i WHERE i.kind = 'resource' AND i.key = f.id)`
}

const fileSQL = `
	'rv' || v.resource_id || '/' || v.version, v.created_at, 'resource', CASE WHEN v.restored_from IS NULL THEN 'saved' ELSE 'restored' END,
	       COALESCE(NULLIF(v.uploader_email, ''), v.uploader_sub), v.by_agent, i.project, i.item, '', v.version, COALESCE(v.restored_from, 0), '', '',
	       v.change_summary, '', ''
	  FROM i JOIN resource_versions v ON v.resource_id = i.key
	 WHERE i.kind = 'resource'`

// Someone who does not own a prompt sees the versions in use, not a draft or
// one that was turned down.
const promptSQL = `
	'pv' || v.id, v.created_at, 'prompt', 'saved', v.author, v.by_agent, i.project, i.item, '', v.version, 0, '', '', '', '', ''
	  FROM i JOIN prompt_versions v ON v.prompt_id = i.uid
	 WHERE i.kind = 'prompt' AND (i.whole OR v.status = 'applied')`

// A version approved as it was saved is one change, and its save says it.
const approvalSQL = `
	'pa' || v.id, v.approved_at, 'prompt', 'approved', v.approved_by, FALSE, i.project, i.item, '', v.version, 0, '', '', '', '', ''
	  FROM i JOIN prompt_versions v ON v.prompt_id = i.uid
	 WHERE i.kind = 'prompt' AND v.status = 'applied' AND v.approved_by <> '' AND v.approved_at > v.created_at + INTERVAL '1 second'`

// args collects a statement's arguments, each passed once.
type args struct {
	v      *view
	values []any
	named  map[string]string
}

func (a *args) add(name string, value any) string {
	if p, ok := a.named[name]; ok {
		return p
	}
	a.values = append(a.values, value)
	a.named[name] = "$" + strconv.Itoa(len(a.values))
	return a.named[name]
}

func (a *args) limit(q *Query) string { return a.add("limit", q.Limit) + "::int" }
func (a *args) projects() string      { return a.add("projects", pq.Array(a.v.ids())) + "::text[]" }
func (a *args) managed() string       { return a.add("managed", pq.Array(a.v.managed())) + "::text[]" }

// among tests a column against a list argument.
func among(list string) string { return fmt.Sprintf("= ANY(%s)", list) }

// opens is every item and project the reader opens, as "<kind>/<id>".
func (a *args) opens() string {
	refs := slices.AppendSeq([]string{}, maps.Keys(a.v.names))
	for id := range a.v.Opens {
		refs = append(refs, ref(KindProject, id))
	}
	slices.Sort(refs)
	return a.add("opens", pq.Array(refs)) + "::text[]"
}

// statement starts a statement over v's items, i.
func statement(v *view) (a *args, with string) {
	raw, _ := json.Marshal(v.items) // plain fields always encode
	a = &args{v: v, named: map[string]string{}}
	return a, `WITH RECURSIVE i AS (SELECT * FROM jsonb_to_recordset(` + a.add("items", string(raw)) + `::jsonb)
		AS x(kind text, item text, project text, key text, whole bool, envs text[], versions bool, newest int, uid uuid))`
}

// always is the condition every row meets.
const always = "TRUE"

// changes is the sources q asks for, merged, "" for none.
func (q *Query) changes(a *args) string {
	arms := []string{}
	for _, s := range sources() {
		if q.wants(s.kind, s.actions...) {
			arms = append(arms, s.sql(a))
		}
	}
	if len(arms) == 0 {
		return ""
	}
	cond := []string{always}
	if !q.From.IsZero() {
		cond = append(cond, "at >= "+a.add("from", q.From)+"::timestamptz")
	}
	if !q.To.IsZero() {
		cond = append(cond, "at < "+a.add("to", q.To)+"::timestamptz")
	}
	if len(q.Actions) > 0 {
		cond = append(cond, "action = ANY("+a.add("actions", pq.Array(q.Actions))+"::text[])")
	}
	if q.Actor != "" {
		cond = append(cond, "lower(actor) = "+a.add("actor", q.Actor))
	}
	return `SELECT * FROM (` + strings.Join(arms, "\n\tUNION ALL") + `) c(` + rowColumns + `) WHERE ` + strings.Join(cond, " AND ")
}

// wantsRuns reports whether q's entries include runs, which name nobody.
func (q *Query) wantsRuns() bool { return q.Actor == "" && q.wants(project.KindAutomation, ActionRan) }

// A run that never started, because the one before it was running or too many
// waited, is not a run.
const ranSQL = `r.status NOT IN ('skipped_overlap', 'skipped_backlog')`

// runDays is one row for each automation and day with runs, newest first and at
// most limit+1 an automation. It steps back a day at a time, so a page reads the
// runs of its own days and not a year of them. A day's row is placed at the
// day's end, where a run added to it later does not move it.
func (q *Query) runDays(a *args, after place) (with, rows string) {
	zone := a.add("zone", q.Zone.String()) + "::text"
	local := "date_trunc('day', d.t AT TIME ZONE " + zone + ")"
	start, end := fmt.Sprintf("(%s AT TIME ZONE %s)", local, zone), fmt.Sprintf("((%s + INTERVAL '1 day') AT TIME ZONE %s)", local, zone)
	bound := " AND " + ranSQL
	if !q.From.IsZero() {
		bound += " AND r.created_at >= " + a.add("from", q.From) + "::timestamptz"
	}
	if !q.To.IsZero() {
		bound += " AND r.created_at < " + a.add("to", q.To) + "::timestamptz"
	}
	first := bound
	if after.Key != "" {
		first += " AND r.created_at <= " + a.add("after_at", after.time()) + "::timestamptz"
	}
	with = `, days AS (
		SELECT i.uid, i.project, i.item, 1 AS step, (SELECT max(r.created_at) FROM script_runs r WHERE r.script_id = i.uid` + first + `) AS t
		  FROM i WHERE i.kind = 'automation'
		UNION ALL
		SELECT d.uid, d.project, d.item, d.step + 1,
		       (SELECT max(r.created_at) FROM script_runs r WHERE r.script_id = d.uid AND r.created_at < ` + start + bound + `)
		  FROM days d WHERE d.t IS NOT NULL AND d.step <= ` + a.limit(q) + ` + 1)`
	return with, `
		SELECT 'rd' || d.uid || '/' || to_char(d.t AT TIME ZONE ` + zone + `, 'YYYY-MM-DD'), ` + end + ` - INTERVAL '1 microsecond', 'automation', 'ran', '',
		       FALSE, d.project, d.item, c.triggers, c.runs, c.failed, to_char(d.t AT TIME ZONE ` + zone + `, 'YYYY-MM-DD'), c.succeeded::text, '', '', ''
		  FROM days d CROSS JOIN LATERAL (
			SELECT count(*)::int AS runs, (count(*) FILTER (WHERE r.status = 'failed'))::int AS failed,
			       (count(*) FILTER (WHERE r.status = 'succeeded'))::int AS succeeded, string_agg(DISTINCT r.trigger_kind, ',') AS triggers
			  FROM script_runs r
			 WHERE r.script_id = d.uid AND r.created_at >= ` + start + ` AND r.created_at < ` + end + bound + `) c
		 WHERE d.t IS NOT NULL`
}

// entriesSQL is the statement reading a page's rows and one more, which says
// whether there is a next; "" for a query nothing answers.
func (q *Query) entriesSQL(v *view, after place) (stmt string, values []any) {
	a, with := statement(v)
	arms := []string{}
	if c := q.changes(a); c != "" {
		arms = append(arms, c)
	}
	if q.wantsRuns() {
		days, rows := q.runDays(a, after)
		with += days
		arms = append(arms, rows)
	}
	if len(arms) == 0 {
		return "", nil
	}
	cond := ""
	if after.Key != "" {
		cond = ` WHERE (at, key COLLATE "C") < (` + a.add("after_at", after.time()) + `::timestamptz, ` + a.add("after_key", after.Key) + `::text COLLATE "C")`
	}
	// The statement is this file's text; everything a caller sent is an argument.
	stmt = with + `, e(` + rowColumns + `) AS (` + strings.Join(arms, " UNION ALL ") + `)
		SELECT ` + rowColumns + ` FROM e` + cond + ` ORDER BY at DESC, key COLLATE "C" DESC LIMIT ` + a.limit(q) + ` + 1`
	return stmt, a.values
}

// entries is a page's rows and, where there is a next page, one more.
func (s *Service) entries(ctx context.Context, v *view, q *Query, after place) ([]row, error) {
	stmt, values := q.entriesSQL(v, after)
	if stmt == "" {
		return []row{}, nil
	}
	return s.rows(ctx, stmt, values)
}

// columns is where a row's columns are read to, in the order of rowColumns.
func (r *row) columns() []any {
	return []any{&r.key, &r.at, &r.kind, &r.action, &r.actor, &r.agent, &r.project, &r.item, &r.subject, &r.n, &r.m, &r.from, &r.to, &r.note, &r.ref, &r.outcome}
}

func (s *Service) rows(ctx context.Context, stmt string, values []any) ([]row, error) {
	out := []row{}
	err := s.each(ctx, "timeline", stmt, values, func(scan scanner) error {
		var r row
		if err := scan(r.columns()...); err != nil {
			return err
		}
		r.at = r.at.UTC()
		out = append(out, r)
		return nil
	})
	return out, err
}

// scanner reads one row's columns.
type scanner = func(dest ...any) error

// each runs one on every row stmt answers; what names them in an error.
func (s *Service) each(ctx context.Context, what, stmt string, values []any, one func(scan scanner) error) error {
	rows, err := s.DB.QueryContext(ctx, stmt, values...)
	if err != nil {
		return fmt.Errorf("read %s: %w", what, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := one(rows.Scan); err != nil {
			return fmt.Errorf("read %s row: %w", what, err)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read %s rows: %w", what, err)
	}
	return nil
}
