package change

import (
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/libscope"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worksql"
)

const (
	// CommentKey starts the key of a comment, before its id.
	CommentKey = "pc"
	// visibilityShared is a discussion people outside the organization read
	// (threads.VisibilityShared).
	visibilityShared = "shared"
	// MaxVersions is the most versions one line lists, the newest of them.
	MaxVersions = 200
	// WithFirst marks a line of versions that has a thing's first one.
	WithFirst = "first"
	// Unnamed is the reference of an automation nothing names any more: what the
	// address of an automation starts with (script.PrincipalPrefix).
	Unnamed = "script:"
)

// Reader is what the one who reads may see, by which each statement filters.
type Reader struct {
	// Projects are the ids of the covered projects, and Managed those the reader
	// manages.
	Projects, Managed []string
	// Opens is every item and project the reader opens, as "<kind>/<id>".
	Opens func() []string
	// Discusses is a reader of discussions, and SharedOnly one who reads those
	// that are shared with people outside the organization and no others.
	Discusses, SharedOnly bool
}

// Args collects a statement's arguments, each passed once.
type Args struct {
	Reader
	// Values are the arguments, in the order of their numbers.
	Values []any
	named  map[string]string
}

// Add gives the argument name stands for its value, once, and answers how the
// statement refers to it.
func (a *Args) Add(name string, value any) string {
	if p, ok := a.named[name]; ok {
		return p
	}
	if a.named == nil {
		a.named = map[string]string{}
	}
	a.Values = append(a.Values, value)
	a.named[name] = "$" + strconv.Itoa(len(a.Values))
	return a.named[name]
}

func (a *Args) projects() string { return a.Add("projects", pq.Array(a.Projects)) + "::text[]" }
func (a *Args) managed() string  { return a.Add("managed", pq.Array(a.Managed)) + "::text[]" }
func (a *Args) opens() string    { return a.Add("opens", pq.Array(a.Opens())) + "::text[]" }

// Among tests a column against a list argument.
func Among(list string) string { return fmt.Sprintf("= ANY(%s)", list) }

// Columns is what every source answers, in this order.
const Columns = `key, at, kind, action, actor, agent, project, item, subject, n, m, from_value, to_value, note, ref, outcome`

// Source is one history read in place. Its statement answers Columns, reads
// only the items in i (or the covered projects) and filters as that kind's own
// history page does for the reader.
type Source struct {
	Kind    string
	Actions []string
	// SQL is the statement, "" for a history the reader may not read at all.
	SQL func(a *Args) string
	// Versions is a history of versions, which may make one line (Lines).
	Versions bool
}

// Sources is every history but the runs, which are days and not changes.
func Sources() []Source {
	return []Source{
		{Kind: KindProject, Actions: Actions[:slices.Index(Actions, Published)], SQL: projectSQL},
		{Kind: KindProject, Actions: []string{Commented}, SQL: workCommentSQL},
		{Kind: project.KindSite, Actions: []string{Published, Promoted, RolledBack, Released, Environment}, SQL: fixed(siteSQL)},
		{Kind: project.KindApplication, Actions: []string{Released, RolledBack, Imported}, SQL: fixed(releaseSQL)},
		{Kind: project.KindApplication, Actions: []string{Promoted, RolledBack}, SQL: fixed(moveSQL)},
		{Kind: project.KindAutomation, Actions: []string{Saved}, SQL: fixed(automationSQL), Versions: true},
		{Kind: project.KindAsset, Actions: []string{Saved}, SQL: fixed(assetSQL), Versions: true},
		{Kind: project.KindAsset, Actions: []string{Marked, Verified, Published, Unpublished}, SQL: fixed(markSQL)},
		{Kind: project.KindKnowledgePage, Actions: []string{Saved}, SQL: pageSQL, Versions: true},
		{Kind: project.KindKnowledgePage, Actions: []string{Commented}, SQL: pageCommentSQL},
		{Kind: project.KindResource, Actions: []string{Saved, Restored}, SQL: resourceSQL, Versions: true},
		{Kind: project.KindPrompt, Actions: []string{Saved}, SQL: fixed(promptSQL), Versions: true},
		{Kind: project.KindPrompt, Actions: []string{Approved}, SQL: fixed(approvalSQL)},
	}
}

// fixed is a source whose statement takes no argument of its own, written from
// its first column on.
func fixed(q string) func(*Args) string { return func(*Args) string { return "\n\tSELECT " + q } }

// projectSQL is the projects' own changes. A change to a managers-only
// attribute, by what it was when changed or is now, is read by a project's
// managers alone, and so is one to an attribute that is gone or to a group that
// holds nothing readers see. A link names an
// item the reader opens or is not there; a secret's link is there for all and
// named by the view; a relation is there for whoever opens the other project.
func projectSQL(a *Args) string {
	managed, opens := "e.project_id "+Among(a.managed()), a.opens()
	return `
	SELECT 'p' || e.id, e.created_at, 'project', e.action, e.actor, e.by_agent, e.project_id, e.subject_id, e.subject_kind, CASE WHEN ` + ofItem + ` THEN 1 ELSE 0 END, 0,
	       CASE WHEN ` + ofItem + ` THEN COALESCE(wp.title, '') ELSE ` + epicTitle("e.from_value") + ` END, ` + epicTitle("e.to_value") + `, COALESCE(at.label, g.label, wp.title, pd.name, ''),
	       CASE WHEN pw.page_id IS NULL THEN '' ELSE pj.work_key || '-' || pw.number END, CASE WHEN e.action = 'work_state' AND NOT EXISTS (
	         SELECT 1 FROM project_events n WHERE n.subject_kind = e.subject_kind AND n.subject_id = e.subject_id AND n.action = e.action AND n.id > e.id) THEN COALESCE(oc.text_value, '') ELSE '' END
	  FROM project_events e
	  LEFT JOIN attributes at ON e.subject_kind = 'attribute' AND at.id = e.subject_id
	  LEFT JOIN attribute_groups g ON e.subject_kind IN ('attribute_group', 'log_entry') AND g.id = CASE e.subject_kind WHEN 'log_entry' THEN e.to_value ELSE e.subject_id END
	  LEFT JOIN portal_knowledge_pages wp ON e.subject_kind IN ('work_item', 'epic', 'project_page', 'attribute', 'log_entry')
	       AND wp.id = CASE WHEN e.subject_kind IN ('attribute', 'log_entry') THEN e.from_value ELSE e.subject_id END AND wp.project_id = e.project_id
	       AND (wp.deleted_at IS NULL OR e.subject_kind = 'project_page')
	  LEFT JOIN project_work pw ON pw.page_id = wp.id
	  LEFT JOIN project_dates pd ON e.subject_kind = 'date' AND pd.id = e.subject_id AND pd.project_id = e.project_id
	  JOIN projects pj ON pj.id = e.project_id` + worksql.ValueOf("oc", movedItem, stateSays) + `
	 WHERE e.project_id = ANY(` + a.projects() + `)
	   AND (NOT e.managers_only OR ` + managed + `)
	   AND (e.subject_kind <> 'attribute' OR at.visibility = 'readers' OR ` + managed + `)
	   AND (e.subject_kind <> 'attribute_group' OR ` + managed + `
	        OR EXISTS (SELECT 1 FROM attributes ga WHERE ga.group_id = g.id AND ga.visibility = 'readers' AND NOT ga.retired))
	   AND (e.action <> 'linked' OR e.subject_kind = 'secret' OR e.subject_kind || '/' || e.subject_id = ANY(` + opens + `))
	   AND (e.action NOT IN ('related', 'unrelated') OR 'project/' || e.subject_id = ANY(` + opens + `))`
}

// OfProjects is the changes of projects with these ids, each as the reader's own
// timeline has it: one the reader may not read is not among them (#3740).
func OfProjects(a *Args, ids []int64) string {
	return projectSQL(a) + " AND e.id " + Among(a.Add("ids", pq.Array(ids))+"::bigint[]")
}

// Comments is the comments with these ids, by the rule the timeline shows them
// by, "" for a reader of none.
func Comments(a *Args, ids []string) string {
	work, page := workCommentSQL(a), pageCommentSQL(a)
	if work == "" {
		return ""
	}
	these := " AND c.id " + Among(a.Add("comments", pq.Array(ids))+"::text[]")
	return work + these + "\n\tUNION ALL" + page + these
}

// ofItem is a change to an attribute of an epic or a work item, or to what is
// recorded on one, whose page the entry holds where another has the value before
// (#3711, #3712).
const ofItem = `(e.subject_kind IN ('attribute', 'log_entry') AND e.from_value <> '')`

// movedItem is the item of which one value is read, stateSays: only a change of
// its state says how it ended or what it waits on, and nothing is looked up for
// any other.
const (
	movedItem = `CASE WHEN e.action = 'work_state' THEN wp.id END`
	stateSays = `CASE e.to_value WHEN 'blocked' THEN '` + worksql.BlockedReason + `' ELSE '` + worksql.Outcome + `' END`
)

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

var assetSQL = `
	'av' || v.id, v.created_at, 'asset', 'saved', CASE WHEN b.id = '' THEN v.created_by ELSE '' END, v.by_agent AND b.id = '', i.project, i.item, '', v.version, 0, '', '',
	       ` + savedNote + `, b.id, ''
	  FROM i JOIN portal_asset_versions v ON v.asset_id = i.key` + savedBy(producedby.TargetAsset, "v.asset_id", "v.created_by") + `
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
func pageSQL(a *Args) string {
	own := "p.project_id " + Among(a.projects())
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
// team opens, but for the upload of one that came with a comment.
func resourceSQL(a *Args) string {
	return "\n\tSELECT " + fileSQL + `
	UNION ALL
	SELECT ` + fileVersion + ` f.scope_id, f.id, 'own', v.version, COALESCE(v.restored_from, 0),
	       COALESCE(NULLIF(f.display_name, ''), f.filename), '', ` + savedNote + `, b.id, ''
	  FROM resources f JOIN resource_versions v ON v.resource_id = f.id` + fileSavedBy + `
	 WHERE f.scope = 'project' AND f.scope_id ` + Among(a.projects()) + ` AND f.deleted_at IS NULL AND ` + notOfAComment + `
	   AND NOT EXISTS (SELECT 1 FROM i WHERE i.kind = 'resource' AND i.key = f.id)`
}

// fileVersion is the first columns of a version of a file, and fileSavedBy the
// automation that saved it.
const fileVersion = `
	'rv' || v.resource_id || '/' || v.version, v.created_at, 'resource', CASE WHEN v.restored_from IS NULL THEN 'saved' ELSE 'restored' END,
	       CASE WHEN b.id = '' THEN COALESCE(NULLIF(v.uploader_email, ''), v.uploader_sub) ELSE '' END, v.by_agent AND b.id = '',`

var fileSavedBy = savedBy(producedby.TargetResource, "v.resource_id", "v.uploader_sub")

var fileSQL = fileVersion + ` i.project, i.item, '', v.version, COALESCE(v.restored_from, 0), '', '', ` + savedNote + `, b.id, ''
	  FROM i JOIN resource_versions v ON v.resource_id = i.key JOIN resources f ON f.id = v.resource_id` + fileSavedBy + `
	 WHERE i.kind = 'resource' AND ` + notOfAComment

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

// workCommentSQL is the comments on the projects' epics and work items, and
// pageCommentSQL those on their pages.
func workCommentSQL(a *Args) string {
	return commentSQL(a, "'project'", "w.kind", "pj.work_key || '-' || w.number", `
	  JOIN project_work w ON w.page_id = p.id JOIN projects pj ON pj.id = p.project_id`)
}

func pageCommentSQL(a *Args) string {
	return commentSQL(a, "'knowledge_page'", "'"+SubjectOwn+"'", "''", "")
}

// commentSQL is the comments of discussions, "" for a reader of none. What a
// status change or a sign-off left there is no comment, and neither is one that
// was deleted.
func commentSQL(a *Args, kind, subject, ref, join string) string {
	if !a.Discusses {
		return ""
	}
	cond := "p.project_id " + Among(a.projects()) + " AND p.deleted_at IS NULL"
	if join == "" {
		cond += " AND p.work_kind IS NULL"
	}
	if a.SharedOnly {
		cond += " AND t.visibility = '" + visibilityShared + "'"
	}
	return `
	SELECT '` + CommentKey + `' || c.id, c.created_at, ` + kind + `, '` + Commented + `', c.author_email, FALSE, p.project_id, p.id, ` + subject + `,
	       CASE WHEN EXISTS (SELECT 1 FROM portal_thread_events f WHERE f.thread_id = c.thread_id AND f.event_type = 'comment' AND (f.created_at, f.id) < (c.created_at, c.id)) THEN 1 ELSE 0 END,
	       0, p.title, t.id, '', ` + ref + `, ''
	  FROM portal_knowledge_pages p` + join + `
	  JOIN portal_threads t ON t.knowledge_page_id = p.id AND t.deleted_at IS NULL
	  JOIN portal_thread_events c ON c.thread_id = t.id AND c.event_type = 'comment' AND c.deleted_at IS NULL
	 WHERE ` + cond
}

// notOfAComment leaves out the upload of a file f that a comment came with, or
// a message is being written with: the line of the comment has it. A file of a
// topic (#3597), which has no line, keeps its own.
const notOfAComment = `NOT (v.version = 1 AND f.scope = '` + libscope.Project + `' AND (f.path = '` + libscope.Discussions + `' OR f.path LIKE '` + libscope.Discussions + `/%')
	        AND (EXISTS (SELECT 1 FROM portal_thread_files tf WHERE tf.resource_id = f.id AND tf.page_id IS NOT NULL) OR EXISTS (SELECT 1 FROM portal_thread_uploads tu WHERE tu.resource_id = f.id)))`

// savedBy joins b to a file's version v: the id of the automation that saved it,
// "" where a person or their assistant did. The run that wrote the version names
// its automation. When the run is no longer kept, the record of what has written
// the file does, if only one automation can be meant. principal is the column a
// run is named in.
func savedBy(target, file, principal string) string {
	name := "substr(" + principal + ", " + strconv.Itoa(len(Unnamed)+1) + ")"
	isScript := principal + " LIKE '" + Unnamed + "%'"
	return `
	 CROSS JOIN LATERAL (SELECT CASE WHEN v.written_by_run = '' AND NOT ` + isScript + ` THEN '' ELSE COALESCE(
	       (SELECT r.script_id::text FROM script_runs r WHERE r.id = v.written_by_run),
	       (SELECT min(w.producer_id) FROM content_producers w WHERE w.target_kind = '` + target + `' AND w.target_id = ` + file + ` AND w.producer_kind = 'script'
	           AND (w.producer_label = ` + name + ` OR NOT ` + isScript + `) HAVING count(*) = 1),
	       CASE WHEN ` + isScript + ` THEN ` + principal + ` ELSE '` + Unnamed + `' END) END AS id) b`
}

// savedNote is what was written with a version, without the line a run writes
// about itself: its automation is named, and the id of a run is for nobody.
const savedNote = `CASE WHEN b.id <> '' AND v.change_summary ~ '` + producedby.RunNotePattern + `' THEN '' ELSE v.change_summary END`

// Lines is the versions kept reads, those that make one line as the newest
// of them: m is how many they are, to_value whether the first of the thing is
// one, and versions what the line opens to.
func Lines(a *Args, zone *time.Location, kept string) string {
	newest := ` ORDER BY at DESC, key COLLATE "C" DESC`
	return `SELECT * FROM (SELECT (array_agg(key` + newest + `))[1], max(at), kind, action, min(actor), agent, project, item, subject, max(n),
	       CASE WHEN count(*) > 1 THEN count(*)::int ELSE max(m) END, max(from_value), CASE WHEN count(*) > 1 AND min(n) = 1 THEN '` + WithFirst + `' ELSE max(to_value) END,
	       string_agg(note, ' '), ref, max(outcome),
	       CASE WHEN count(*) > 1 THEN to_jsonb((array_agg(jsonb_build_object('n', n, 'at', at)` + newest + `))[1:` + strconv.Itoa(MaxVersions) + `]) END
	  ` + kept + `
	 GROUP BY kind, action, project, item, subject, ref, agent, lower(actor),
	       CASE WHEN action = '` + Saved + `' AND (agent OR ref <> '') THEN to_char(at AT TIME ZONE ` + a.Add("zone", zone.String()) + `::text, 'YYYY-MM-DD') ELSE key END) g(` + Columns + `, versions)`
}

// AlsoSQL is the other thing a line of versions is, beside a new version: a
// filter for what was created finds it, when the first of them is in it.
const AlsoSQL = `CASE WHEN c.action = 'saved' AND c.m > 1 AND c.to_value = '` + WithFirst + `' THEN CASE c.kind WHEN 'resource' THEN 'up' ELSE 'made' END
	WHEN c.action IN ('work_dates', 'epic_dates') THEN 'start' ELSE '' END`
