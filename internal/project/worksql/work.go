package worksql

import (
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/project/workref"
)

// The statements that read epics and work items. Each is built of fixed text,
// the joins Value writes and the placeholders a Statement numbers: no part is
// ever a value. workitem's SQLSamples renders each for the gate that prepares
// the module's SQL (#1512).

// AssignedTo keeps the items of a person whose address follows it, found once
// by the index on a value's text, OwnedBy the epics they own, and WaitingFor the
// ones blocked by the item whose id follows it; EndHeld ends each.
const (
	AssignedTo = holding + Assignee + "' AND position = 0 AND text_value = "
	OwnedBy    = holding + EpicOwner + "' AND position = 0 AND text_value = "
	WaitingFor = holding + BlockedBy + "' AND position = 0 AND text_value = "
	holding    = "w.page_id = ANY(ARRAY(SELECT item_id FROM item_attribute_values WHERE item_kind = 'knowledge_page' AND attribute_id = '"
	EndHeld    = "))"
)

// itemFrom is every work item of the projects in $1 with what it holds. The
// projects are the ones the reader opens, so a row is one they may read.
var itemFrom = itemPages + `
	  LEFT JOIN project_work ew ON ew.page_id = w.epic_id
	  LEFT JOIN portal_knowledge_pages ep ON ep.id = w.epic_id` + itemValues("") + itemWhere

const (
	itemPages = `
	  FROM project_work w
	  JOIN projects pr ON pr.id = w.project_id
	  JOIN portal_knowledge_pages pg ON pg.id = w.page_id AND pg.deleted_at IS NULL`
	itemWhere = `
	 WHERE w.kind = 'work_item' AND w.project_id = ANY($1)`
)

// itemValues joins an item's values: every one, or for a count only the ones
// its conditions read.
func itemValues(cond string) string {
	var out strings.Builder
	for _, v := range [][2]string{
		{"st", State}, {"asg", Assignee}, {"beg", Start}, {"due", Due}, {"brs", BlockedReason}, {"bby", BlockedBy}, {"oc", Outcome},
	} {
		if cond == "" || strings.Contains(cond, v[0]+".") {
			_, _ = out.WriteString(Value(v[0], "w.page_id", v[1]))
		}
	}
	return out.String()
}

// CountSQL is how many work items st's conditions keep.
func CountSQL(st *Statement) string {
	return "SELECT COUNT(*)" + itemPages + itemValues(itemWhere+st.And()) + itemWhere + st.And()
}

// OpenCountSQL is how many open work items the person $2 has, how many are late
// and how many are late or due by $3.
func OpenCountSQL() string {
	const cond = " AND w.archived_at IS NULL AND COALESCE(st.text_value, '') <> 'ato_work_closed' AND " + AssignedTo + "$2" + EndHeld
	return `
		SELECT COUNT(*),
		       COUNT(*) FILTER (WHERE due.text_value <> '' AND due.text_value < $3),
		       COUNT(*) FILTER (WHERE due.text_value <> '' AND due.text_value <= $3)` +
		itemPages + itemValues("st. due.") + itemWhere + cond
}

// itemColumns is what an item row answers; %s is the body or ”.
const itemColumns = `w.page_id, w.project_id, pr.name, pr.work_key, w.number, COALESCE(w.epic_id, ''), COALESCE(ew.number, 0),
	       COALESCE(ep.title, ''), pg.title, %s, w.version, pg.created_by, pg.created_at, GREATEST(pg.updated_at, w.changed_at),
	       COALESCE(st.text_value, ''), COALESCE(st.set_at, pg.created_at), COALESCE(asg.text_value, ''), COALESCE(beg.text_value, ''), COALESCE(due.text_value, ''),
	       COALESCE(brs.text_value, ''), COALESCE(bby.text_value, ''), COALESCE(oc.text_value, ''), w.rank, w.archived_at, w.archived_by`

// StateOption is an item's state option: Backlog for one that holds none, and To
// Do for a Doing written by a replica that still has it.
const StateOption = `COALESCE(NULLIF(st.text_value, '` + Doing + `'), CASE WHEN st.text_value IS NULL THEN 'ato_work_backlog' ELSE 'ato_work_todo' END)`

// ItemOrder is the board's order: by state, then each column's own order.
const ItemOrder = ` ORDER BY array_position(ARRAY['ato_work_blocked', 'ato_work_todo', 'ato_work_backlog', 'ato_work_closed'], ` + StateOption + `),
	          w.rank, w.number`

// epicFrom is every epic of the projects in $1 with what it holds and how its
// work items stand: $2 is today and $3 the start of "lately". An archived item
// is in none of the counts, but for the total and the closed of a dated epic,
// whose progress a closed item is part of wherever it is.
var epicFrom = `
	  FROM project_work w
	  JOIN projects pr ON pr.id = w.project_id
	  JOIN portal_knowledge_pages pg ON pg.id = w.page_id AND pg.deleted_at IS NULL` +
	Value("es", "w.page_id", EpicStatus) + Value("eo", "w.page_id", EpicOwner) + Value("eb", "w.page_id", EpicStart) + Value("ed", "w.page_id", EpicDue) + `
	  LEFT JOIN LATERAL (
	       SELECT COUNT(*) AS n,
	              COUNT(*) FILTER (WHERE COALESCE(s.text_value, '') <> 'ato_work_closed') AS open,
	              COUNT(*) FILTER (WHERE s.text_value = 'ato_work_closed') AS closed,
	              COUNT(*) FILTER (WHERE s.text_value = 'ato_work_closed' AND s.set_at >= $3) AS lately,
	              COUNT(*) FILTER (WHERE COALESCE(s.text_value, '') <> 'ato_work_closed' AND d.text_value <> '' AND d.text_value < $2) AS late,
	              COUNT(*) FILTER (WHERE s.text_value = 'ato_work_blocked') AS blocked
	         FROM project_work i
	         JOIN portal_knowledge_pages ip ON ip.id = i.page_id AND ip.deleted_at IS NULL` +
	Value("s", "i.page_id", State) + Value("d", "i.page_id", Due) + `
	        WHERE i.epic_id = w.page_id AND i.kind = 'work_item' AND i.archived_at IS NULL) c ON TRUE
	  LEFT JOIN LATERAL (
	       SELECT COUNT(*) AS n FROM project_work z WHERE z.epic_id = w.page_id AND z.archived_closed AND NOT w.perpetual) a ON TRUE
	 WHERE w.kind = 'epic' AND w.project_id = ANY($1)`

const epicColumns = `w.page_id, w.project_id, pr.name, pr.work_key, w.number, pg.title, %s, w.version, w.perpetual,
	       COALESCE(w.sub_project_id, ''), COALESCE(es.text_value, ''), COALESCE(eo.text_value, ''), COALESCE(eb.text_value, ''),
	       COALESCE(ed.text_value, ''),
	       pg.created_by, pg.created_at, pg.updated_at, c.n + a.n, c.open, c.closed + a.n, c.lately, c.late, c.blocked`

// epicOrder lists open epics first, then by due date, the perpetual last
// among them, then the newest.
const epicOrder = ` ORDER BY COALESCE(es.text_value, '') IN ('ato_epic_closed', 'ato_epic_archived'), w.perpetual,
	          NULLIF(ed.text_value, '') NULLS LAST, w.number DESC`

// AtRiskSQL is the open work items due after their dated epic is.
func AtRiskSQL() string {
	return `
	SELECT i.epic_id, i.page_id, pr.work_key, i.number, ip.title, d.text_value
	  FROM project_work i
	  JOIN projects pr ON pr.id = i.project_id
	  JOIN portal_knowledge_pages ip ON ip.id = i.page_id AND ip.deleted_at IS NULL` +
		Value("s", "i.page_id", State) + Value("d", "i.page_id", Due) + Value("ed", "i.epic_id", EpicDue) + `
	 WHERE i.kind = 'work_item' AND i.archived_at IS NULL AND i.epic_id = ANY($1) AND i.project_id = ANY($2)
	   AND COALESCE(s.text_value, '') <> 'ato_work_closed'
	   AND d.text_value <> '' AND ed.text_value <> '' AND d.text_value > ed.text_value
	 ORDER BY d.text_value, i.number`
}

// ItemsSQL is a list of work items under st's conditions, reading body as
// each item's text, then order and limit.
func ItemsSQL(body string, st *Statement, order, limit string) string {
	return "SELECT " + fmt.Sprintf(itemColumns, body) + itemFrom + st.And() + order + limit
}

// EpicsSQL is a list of epics under st's conditions, reading body as each
// epic's text, then limit.
func EpicsSQL(body string, st *Statement, limit string) string {
	return "SELECT " + fmt.Sprintf(epicColumns, body) + epicFrom + st.And() + epicOrder + limit
}

// MatchingSQL is the epics and work items a reference names under st.
func MatchingSQL(st *Statement) string {
	return `
		SELECT w.page_id, w.kind, w.project_id, pr.name, pr.work_key, w.number, pg.title
		  FROM project_work w
		  JOIN projects pr ON pr.id = w.project_id
		  JOIN portal_knowledge_pages pg ON pg.id = w.page_id AND pg.deleted_at IS NULL
		 WHERE w.project_id = ANY($1)` + st.And() + ` ORDER BY pr.name LIMIT 10`
}

// BesideSQL is the nearest rank in an item's column on one side: near is MAX
// with op <, before it, or MIN with op >, after it.
func BesideSQL(near, op string) string {
	return `
		SELECT ` + near + `(w.rank) FROM project_work w
		  JOIN portal_knowledge_pages pg ON pg.id = w.page_id AND pg.deleted_at IS NULL` + Value("st", "w.page_id", State) + `
		 WHERE w.project_id = $1 AND w.kind = 'work_item' AND w.archived_at IS NULL AND w.page_id <> $2
		   AND ` + StateOption + ` = $3 AND w.rank ` + op + ` $4`
}

// EpicStatusSQL is an epic's status option, "" when it holds none.
func EpicStatusSQL() string {
	return `
		SELECT COALESCE((SELECT text_value FROM item_attribute_values
		                  WHERE item_kind = 'knowledge_page' AND item_id = $1 AND attribute_id = '` + EpicStatus + `' AND position = 0), '')`
}

// EpicOpenSQL is how many of an epic's work items are open.
func EpicOpenSQL() string {
	return `
		SELECT COUNT(*) FROM project_work i
		  JOIN portal_knowledge_pages ip ON ip.id = i.page_id AND ip.deleted_at IS NULL` +
		Value("s", "i.page_id", State) + `
		 WHERE i.epic_id = $1 AND i.kind = 'work_item' AND i.archived_at IS NULL AND COALESCE(s.text_value, '') <> 'ato_work_closed'`
}

// Text keeps the epics or work items whose title, text or discussion holds q,
// or that q names by reference. The discussion is the threads on the page,
// which only its project's team reads.
func (s *Statement) Text(q string) {
	q = strings.TrimSpace(q)
	if q == "" {
		return
	}
	like := s.Arg("%" + likeEscape(q) + "%")
	cond := "(pg.title ILIKE " + like + " OR pg.body ILIKE " + like + `
	        OR EXISTS (SELECT 1 FROM portal_threads t LEFT JOIN portal_thread_events ev ON ev.thread_id = t.id AND ev.deleted_at IS NULL
	                    WHERE t.knowledge_page_id = w.page_id AND t.deleted_at IS NULL
	                      AND (t.title ILIKE ` + like + ` OR ev.body ILIKE ` + like + `))`
	if key, n, ok := workref.Split(q); ok {
		cond += " OR (pr.work_key = " + s.Arg(key) + " AND w.number = " + s.Arg(n) + ")"
	}
	s.Keep(cond + ")")
}

// likeEscape keeps % and _ in a search literal.
func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// HistorySQL is the changes of the item $2 of the project $1. An attribute's
// entry names it, and is there for a Lead, $3, and for anyone when the attribute
// is one every reader sees, now and when it was changed; it has what the
// attribute held where a log was compared with it. An entry of a log names the
// log and itself.
const HistorySQL = `
		SELECT e.action, e.actor, e.by_agent, CASE WHEN at.id IS NULL AND e.subject_kind <> 'log_entry' THEN e.from_value ELSE '' END,
		       COALESCE(at.label, lg.label, e.to_value), e.created_at, CASE WHEN e.subject_kind = 'log_entry' THEN e.subject_id ELSE '' END,
		       CASE WHEN e.value_before <> e.value_after THEN e.value_before END, CASE WHEN e.value_before <> e.value_after THEN e.value_after END
		  FROM project_events e LEFT JOIN attributes at ON e.subject_kind = 'attribute' AND at.id = e.subject_id
		  LEFT JOIN attribute_groups lg ON e.subject_kind = 'log_entry' AND lg.id = e.to_value
		 WHERE e.project_id = $1 AND ((e.subject_kind IN ('work_item', 'epic') AND e.subject_id = $2)
		       OR (e.from_value = $2 AND (e.subject_kind = 'log_entry' OR $3 AND at.id IS NOT NULL OR at.visibility = 'readers' AND NOT e.managers_only)))
		 ORDER BY e.created_at, e.id`
