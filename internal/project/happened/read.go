package happened

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/project/timeline/change"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
	"github.com/txn2/mcp-data-platform/internal/project/workref"
	"github.com/txn2/mcp-data-platform/internal/project/worksql"
)

// maxComment is how much of a comment a run is told: more than a person writes.
// What is cut off is said in LeftOut.
const maxComment = 20_000

// attr is an attribute that was changed. One that holds a connection is named
// and its value is not: who reads the attribute may not see the connection.
type attr struct {
	Named
	connection bool
}

type scan = func(dest ...any) error

// each runs one on every row a statement answers; what names them in an error.
func (r *Reader) each(ctx context.Context, what, stmt string, values []any, one func(scan scan) error) error {
	rows, err := r.DB.QueryContext(ctx, stmt, values...)
	if err != nil {
		return fmt.Errorf("read %s: %w", what, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := one(rows.Scan); err != nil {
			return fmt.Errorf("read %s: %w", what, err)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read %s: %w", what, err)
	}
	return nil
}

// of is what of each row of an event names, each once.
func (t *telling) of(event string, what func(w *Row) string) []string {
	out := []string{}
	for i := range t.rows {
		w := &t.rows[i]
		if v := what(w); (event == "" || w.Event == event) && v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

func subject(w *Row) string { return w.Subject }

// readLinked opens the linked work by each kind's own rule: a link to an item
// the actor does not open is not among what they are told.
func (t *telling) readLinked(ctx context.Context) error {
	t.linked = map[string]project.Item{}
	if t.Items == nil {
		return nil
	}
	for _, kind := range t.of(projectevent.OnLinked, func(w *Row) string { return w.SubjectKind }) {
		ids := t.of(projectevent.OnLinked, func(w *Row) string {
			if w.SubjectKind != kind {
				return ""
			}
			return w.Subject
		})
		got, err := t.Items.Resolve(ctx, t.actor, kind, ids)
		if err != nil {
			return fmt.Errorf("read linked work: %w", err)
		}
		for id, it := range got {
			t.linked[kind+"/"+id] = it
		}
	}
	return nil
}

func (t *telling) openedWork() []string { return slices.Sorted(maps.Keys(t.linked)) }

// seenSQL is the ones of ids that a reader's timeline has.
func seenSQL(a *change.Args, ids []int64) string {
	return `SELECT substr(c.key, 2)::bigint, c.from_value, c.to_value FROM (` + change.OfProjects(a, ids) + `) AS c(` + change.Columns + `)`
}

// readSeen finds the changes the actor's own timeline has.
func (t *telling) readSeen(ctx context.Context) error {
	t.seen = map[int64][2]string{}
	ids := []int64{}
	for i := range t.rows {
		if t.rows[i].Change != 0 {
			ids = append(ids, t.rows[i].Change)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	a := t.args()
	return t.each(ctx, "the changes", seenSQL(a, ids), a.Values, func(scan scan) error {
		var id int64
		var from, to string
		err := scan(&id, &from, &to)
		t.seen[id] = [2]string{from, to}
		return err
	})
}

// itemsSQL is the epics and work items among $1 in the projects $2, as they are.
var itemsSQL = `
	SELECT w.page_id, w.kind, w.project_id, pg.title, pr.work_key, w.number,
	       CASE w.kind WHEN 'epic' THEN replace(COALESCE(es.text_value, ''), '` + worksql.OptionEpic + `', '') ELSE ` + worksql.StateKey + ` END,
	       COALESCE(CASE w.kind WHEN 'epic' THEN eo.text_value ELSE sa.text_value END, ''),
	       COALESCE(CASE w.kind WHEN 'epic' THEN eb.text_value ELSE sb.text_value END, ''),
	       COALESCE(CASE w.kind WHEN 'epic' THEN ed.text_value ELSE du.text_value END, ''),
	       COALESCE(ew.page_id, ''), COALESCE(ew.number, 0), COALESCE(ep.title, '')
	  FROM project_work w
	  JOIN projects pr ON pr.id = w.project_id
	  JOIN portal_knowledge_pages pg ON pg.id = w.page_id AND pg.deleted_at IS NULL
	  LEFT JOIN project_work ew ON ew.page_id = w.epic_id
	  LEFT JOIN portal_knowledge_pages ep ON ep.id = ew.page_id` + worksql.Values("w.page_id",
	worksql.Held{Alias: "st", Attr: worksql.State}, worksql.Held{Alias: "sa", Attr: worksql.Assignee}, worksql.Held{Alias: "du", Attr: worksql.Due},
	worksql.Held{Alias: "sb", Attr: worksql.Start}, worksql.Held{Alias: "eb", Attr: worksql.EpicStart},
	worksql.Held{Alias: "es", Attr: worksql.EpicStatus}, worksql.Held{Alias: "eo", Attr: worksql.EpicOwner}, worksql.Held{Alias: "ed", Attr: worksql.EpicDue}) + `
	 WHERE w.page_id = ANY($1) AND w.project_id = ANY($2)`

func (t *telling) readItems(ctx context.Context) error {
	t.items = map[string]*Item{}
	ids := t.of("", func(w *Row) string { return w.Item })
	if len(ids) == 0 {
		return nil
	}
	return t.each(ctx, "what the changes are about", itemsSQL, []any{pq.Array(ids), pq.Array(slices.Collect(maps.Keys(t.opens)))}, func(scan scan) error {
		var it Item
		var e Epic
		var in, key string
		var number, epic int
		if err := scan(&it.ID, &it.Kind, &in, &it.Title, &key, &number, &it.State, &it.Assignee, &it.Start, &it.Due, &e.ID, &epic, &e.Title); err != nil {
			return err
		}
		it.Reference = workref.New(key, number)
		it.URL = t.address("/portal/projects/" + url.PathEscape(in) + "/work/" + url.PathEscape(it.Reference))
		if e.ID != "" {
			e.Reference = workref.New(key, epic)
			it.Epic = &e
		}
		t.items[it.ID] = &it
		return nil
	})
}

// commentsSQL is the ones of ids that a reader reads, "" for a reader of none.
func commentsSQL(a *change.Args, ids []string) string {
	of := change.Comments(a, ids)
	if of == "" {
		return ""
	}
	return `SELECT c.id, c.thread_id, left(COALESCE(c.body, ''), ` + a.Add("length", maxComment+1) + `::int), m.project, m.item, m.from_value
	          FROM (` + of + `) AS m(` + change.Columns + `) JOIN portal_thread_events c ON c.id = substr(m.key, 3)`
}

// readComments reads what was written, for a reader of discussions. A page of the
// project that is no epic or work item is named as one.
func (t *telling) readComments(ctx context.Context) error {
	t.comments = map[string]*Comment{}
	ids := t.of(projectevent.OnComment, subject)
	if len(ids) == 0 {
		return nil
	}
	a := t.args()
	stmt := commentsSQL(a, ids)
	if stmt == "" {
		return nil
	}
	return t.each(ctx, "the comments", stmt, a.Values, func(scan scan) error {
		var c Comment
		var in, page, title string
		if err := scan(&c.ID, &c.Thread, &c.Text, &in, &page, &title); err != nil {
			return err
		}
		if text := []rune(c.Text); len(text) > maxComment {
			c.Text, c.cut = string(text[:maxComment]), true
		}
		t.comments[c.ID] = &c
		if t.items[page] == nil {
			t.items[page] = &Item{
				Kind: projectevent.SubjectPage, ID: page, Title: title,
				URL: t.address("/portal/projects/" + url.PathEscape(in) + "/pages/" + url.PathEscape(page)),
			}
		}
		return nil
	})
}

func (t *telling) readAttributes(ctx context.Context) error {
	t.attrs = map[string]attr{}
	ids := t.of(projectevent.OnAttribute, subject)
	if len(ids) == 0 {
		return nil
	}
	return t.each(ctx, "the attributes", `
		SELECT a.id, g.key || '.' || a.key, a.label, a.type FROM attributes a JOIN attribute_groups g ON g.id = a.group_id WHERE a.id = ANY($1)`,
		[]any{pq.Array(ids)}, func(scan scan) error {
			var id, typ string
			var a attr
			err := scan(&id, &a.Key, &a.Label, &typ)
			a.connection = typ == attribute.TypeConnection
			t.attrs[id] = a
			return err
		})
}

func (t *telling) readLogs(ctx context.Context) (err error) {
	if len(t.of(projectevent.OnEntry, subject))+len(t.of(projectevent.OnBudget, subject)) == 0 {
		return nil
	}
	if t.logs, err = t.Logs(ctx); err != nil {
		return fmt.Errorf("read the logbooks: %w", err)
	}
	return nil
}

// prioritySQL is what the attribute called Priority holds for each of $1, one
// for Leads only in the projects $2 alone. A deployment defines it, or has none.
const prioritySQL = `
	SELECT v.item_id, COALESCE(o.label, NULLIF(v.display, ''), v.text_value)
	  FROM item_attribute_values v
	  JOIN attributes a ON a.id = v.attribute_id AND lower(a.label) = 'priority' AND NOT a.retired
	  JOIN project_work w ON w.page_id = v.item_id
	  LEFT JOIN attribute_options o ON a.type = 'choice' AND o.id = v.text_value
	 WHERE v.item_kind IN ('work_item', 'epic') AND v.item_id = ANY($1) AND (a.visibility = 'readers' OR w.project_id = ANY($2))
	 ORDER BY v.item_id, a.id, v.position`

func (t *telling) readPriority(ctx context.Context) error {
	t.priority = map[string]string{}
	ids := t.of("", func(w *Row) string { return w.Item })
	if len(ids) == 0 {
		return nil
	}
	managed := slices.DeleteFunc(slices.Collect(maps.Keys(t.manages)), func(id string) bool { return !t.manages[id] })
	return t.each(ctx, "the priority of the work", prioritySQL, []any{pq.Array(ids), pq.Array(managed)}, func(scan scan) error {
		var id, label string
		err := scan(&id, &label)
		if t.priority[id] == "" {
			t.priority[id] = label
		}
		return err
	})
}

func (t *telling) readNames(ctx context.Context) (err error) {
	if t.Names == nil {
		return nil
	}
	emails := t.of("", func(w *Row) string { return strings.ToLower(w.Actor) })
	emails = append(emails, t.of(projectevent.OnAssigned, func(w *Row) string { return strings.ToLower(w.To) })...)
	for _, it := range t.items {
		emails = append(emails, strings.ToLower(it.Assignee))
	}
	slices.Sort(emails)
	if t.names, err = t.Names(ctx, slices.Compact(emails)); err != nil {
		return fmt.Errorf("read who made the changes: %w", err)
	}
	return nil
}

// held is what an entry held of what the actor reads, null for nothing, and
// whether there is more. A field that is for Leads, then or now, is for the
// project's Leads.
func (t *telling) held(l *logdef.Log, in, kept string) (value any, more bool) {
	var was worklog.Held
	if kept == "" || json.Unmarshal([]byte(kept), &was) != nil {
		return nil, false
	}
	out := Held{Values: map[string]string{}, Day: was.Day, Person: was.Person, Note: was.Note}
	for _, v := range was.Values {
		f := l.FieldByID(v.Field)
		if (v.Leads || f == nil || logdef.ForLeads(f)) && !t.manages[in] {
			more = true
			continue
		}
		key := v.Label
		if f != nil {
			key = f.Key
		}
		out.Values[key] = v.Text
	}
	return out, more
}
