package workitem

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/project/workref"
)

// closeParen ends a condition opened around a value.
const closeParen = ")"

// stmt is a statement being built: its conditions and the arguments they
// number.
type stmt struct {
	args []any
	cond []string
}

// arg adds a value and is its placeholder.
func (s *stmt) arg(v any) string {
	s.args = append(s.args, v)
	return "$" + strconv.Itoa(len(s.args))
}

// where adds a condition built around one new value.
func (s *stmt) where(before string, v any, after string) {
	s.cond = append(s.cond, before+s.arg(v)+after)
}

// and is the conditions joined, each after AND.
func (s *stmt) and() string {
	if len(s.cond) == 0 {
		return ""
	}
	return " AND " + strings.Join(s.cond, " AND ")
}

// value joins one built-in attribute's value at position 0 as alias. It is
// read by the item's key once per row, whatever the planner knows of the table:
// as a plain join it compared every item with every value until the table was
// next analyzed, which took seconds on 2,000 items just archived (#3575). The
// attribute is an expression so only the item's index serves the read: the one
// on an attribute's text reads every item's value of it.
func value(alias, of, attr string) string {
	return " LEFT JOIN LATERAL (SELECT v.text_value, v.set_at FROM item_attribute_values v WHERE v.item_kind = 'knowledge_page' AND v.item_id = " + of +
		" AND v.attribute_id || '' = '" + attr + "' AND v.position = 0 LIMIT 1) " + alias + " ON TRUE"
}

// assignedTo keeps the items of a person whose address follows it, found once
// by the index on a value's text; endAssigned ends it.
const endAssigned, assignedTo = "))", "w.page_id = ANY(ARRAY(SELECT item_id FROM item_attribute_values WHERE item_kind = 'knowledge_page' AND attribute_id = '" +
	attrAssignee + "' AND position = 0 AND text_value = "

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
		{"st", attrState}, {"asg", attrAssignee}, {"due", attrDue}, {"brs", attrBlockedReason}, {"bby", attrBlockedBy}, {"oc", attrOutcome},
	} {
		if cond == "" || strings.Contains(cond, v[0]+".") {
			_, _ = out.WriteString(value(v[0], "w.page_id", v[1]))
		}
	}
	return out.String()
}

// countSQL is how many work items st's conditions keep.
func countSQL(st *stmt) string {
	return "SELECT COUNT(*)" + itemPages + itemValues(itemWhere+st.and()) + itemWhere + st.and()
}

// openCountSQL is how many open work items the person $2 has, how many are late
// and how many are late or due by $3.
func openCountSQL() string {
	const cond = " AND w.archived_at IS NULL AND COALESCE(st.text_value, '') <> 'ato_work_closed' AND " + assignedTo + "$2" + endAssigned
	return `
		SELECT COUNT(*),
		       COUNT(*) FILTER (WHERE due.text_value <> '' AND due.text_value < $3),
		       COUNT(*) FILTER (WHERE due.text_value <> '' AND due.text_value <= $3)` +
		itemPages + itemValues("st. due.") + itemWhere + cond
}

// itemColumns is what an item row answers; %s is the body or ”.
const itemColumns = `w.page_id, w.project_id, pr.name, pr.work_key, w.number, COALESCE(w.epic_id, ''), COALESCE(ew.number, 0),
	       COALESCE(ep.title, ''), pg.title, %s, w.version, pg.created_by, pg.created_at, pg.updated_at,
	       COALESCE(st.text_value, ''), COALESCE(st.set_at, pg.created_at), COALESCE(asg.text_value, ''), COALESCE(due.text_value, ''),
	       COALESCE(brs.text_value, ''), COALESCE(bby.text_value, ''), COALESCE(oc.text_value, ''), w.rank, w.archived_at, w.archived_by`

// stateSQL is an item's state option: Backlog for one that holds none, and To
// Do for a Doing written by a replica that still has it.
const stateSQL = `COALESCE(NULLIF(st.text_value, '` + optionDoing + `'), CASE WHEN st.text_value IS NULL THEN 'ato_work_backlog' ELSE 'ato_work_todo' END)`

// itemOrder is the board's order: by state, then each column's own order.
const itemOrder = ` ORDER BY array_position(ARRAY['ato_work_blocked', 'ato_work_todo', 'ato_work_backlog', 'ato_work_closed'], ` + stateSQL + `),
	          w.rank, w.number`

// epicFrom is every epic of the projects in $1 with what it holds and how its
// work items stand: $2 is today and $3 the start of "lately". An archived item
// is in none of the counts, but for the total and the closed of a dated epic,
// whose progress a closed item is part of wherever it is.
var epicFrom = `
	  FROM project_work w
	  JOIN projects pr ON pr.id = w.project_id
	  JOIN portal_knowledge_pages pg ON pg.id = w.page_id AND pg.deleted_at IS NULL` +
	value("es", "w.page_id", attrEpicStatus) + value("eo", "w.page_id", attrEpicOwner) + value("ed", "w.page_id", attrEpicDue) + `
	  LEFT JOIN LATERAL (
	       SELECT COUNT(*) AS n,
	              COUNT(*) FILTER (WHERE COALESCE(s.text_value, '') <> 'ato_work_closed') AS open,
	              COUNT(*) FILTER (WHERE s.text_value = 'ato_work_closed') AS closed,
	              COUNT(*) FILTER (WHERE s.text_value = 'ato_work_closed' AND s.set_at >= $3) AS lately,
	              COUNT(*) FILTER (WHERE COALESCE(s.text_value, '') <> 'ato_work_closed' AND d.text_value <> '' AND d.text_value < $2) AS late,
	              COUNT(*) FILTER (WHERE s.text_value = 'ato_work_blocked') AS blocked
	         FROM project_work i
	         JOIN portal_knowledge_pages ip ON ip.id = i.page_id AND ip.deleted_at IS NULL` +
	value("s", "i.page_id", attrState) + value("d", "i.page_id", attrDue) + `
	        WHERE i.epic_id = w.page_id AND i.kind = 'work_item' AND i.archived_at IS NULL) c ON TRUE
	  LEFT JOIN LATERAL (
	       SELECT COUNT(*) AS n FROM project_work z WHERE z.epic_id = w.page_id AND z.archived_closed AND NOT w.perpetual) a ON TRUE
	 WHERE w.kind = 'epic' AND w.project_id = ANY($1)`

const epicColumns = `w.page_id, w.project_id, pr.name, pr.work_key, w.number, pg.title, %s, w.version, w.perpetual,
	       COALESCE(w.sub_project_id, ''), COALESCE(es.text_value, ''), COALESCE(eo.text_value, ''), COALESCE(ed.text_value, ''),
	       pg.created_by, pg.created_at, pg.updated_at, c.n + a.n, c.open, c.closed + a.n, c.lately, c.late, c.blocked`

// epicOrder lists open epics first, then by due date, the perpetual last
// among them, then the newest.
const epicOrder = ` ORDER BY COALESCE(es.text_value, '') IN ('ato_epic_closed', 'ato_epic_archived'), w.perpetual,
	          NULLIF(ed.text_value, '') NULLS LAST, w.number DESC`

// The statements below are built of fixed text, the joins value writes and
// the placeholders stmt numbers: no part is ever a value. SQLSamples renders
// each for the gate that prepares the module's SQL (#1512).

// atRiskSQL is the open work items due after their dated epic is.
func atRiskSQL() string {
	return `
	SELECT i.epic_id, i.page_id, pr.work_key, i.number, ip.title, d.text_value
	  FROM project_work i
	  JOIN projects pr ON pr.id = i.project_id
	  JOIN portal_knowledge_pages ip ON ip.id = i.page_id AND ip.deleted_at IS NULL` +
		value("s", "i.page_id", attrState) + value("d", "i.page_id", attrDue) + value("ed", "i.epic_id", attrEpicDue) + `
	 WHERE i.kind = 'work_item' AND i.archived_at IS NULL AND i.epic_id = ANY($1) AND i.project_id = ANY($2)
	   AND COALESCE(s.text_value, '') <> 'ato_work_closed'
	   AND d.text_value <> '' AND ed.text_value <> '' AND d.text_value > ed.text_value
	 ORDER BY d.text_value, i.number`
}

// itemsSQL is a list of work items under st's conditions, reading body as
// each item's text, then order and limit.
func itemsSQL(body string, st *stmt, order, limit string) string {
	return "SELECT " + fmt.Sprintf(itemColumns, body) + itemFrom + st.and() + order + limit
}

// epicsSQL is a list of epics under st's conditions, reading body as each
// epic's text, then limit.
func epicsSQL(body string, st *stmt, limit string) string {
	return "SELECT " + fmt.Sprintf(epicColumns, body) + epicFrom + st.and() + epicOrder + limit
}

// matchingSQL is the epics and work items a reference names under st.
func matchingSQL(st *stmt) string {
	return `
		SELECT w.page_id, w.kind, w.project_id, pr.name, pr.work_key, w.number, pg.title
		  FROM project_work w
		  JOIN projects pr ON pr.id = w.project_id
		  JOIN portal_knowledge_pages pg ON pg.id = w.page_id AND pg.deleted_at IS NULL
		 WHERE w.project_id = ANY($1)` + st.and() + ` ORDER BY pr.name LIMIT 10`
}

// besideSQL is the nearest rank in an item's column on one side: near is MAX
// with op <, before it, or MIN with op >, after it.
func besideSQL(near, op string) string {
	return `
		SELECT ` + near + `(w.rank) FROM project_work w
		  JOIN portal_knowledge_pages pg ON pg.id = w.page_id AND pg.deleted_at IS NULL` + value("st", "w.page_id", attrState) + `
		 WHERE w.project_id = $1 AND w.kind = 'work_item' AND w.archived_at IS NULL AND w.page_id <> $2
		   AND ` + stateSQL + ` = $3 AND w.rank ` + op + ` $4`
}

// epicStatusSQL is an epic's status option, "" when it holds none.
func epicStatusSQL() string {
	return `
		SELECT COALESCE((SELECT text_value FROM item_attribute_values
		                  WHERE item_kind = 'knowledge_page' AND item_id = $1 AND attribute_id = '` + attrEpicStatus + `' AND position = 0), '')`
}

// epicOpenSQL is how many of an epic's work items are open.
func epicOpenSQL() string {
	return `
		SELECT COUNT(*) FROM project_work i
		  JOIN portal_knowledge_pages ip ON ip.id = i.page_id AND ip.deleted_at IS NULL` +
		value("s", "i.page_id", attrState) + `
		 WHERE i.epic_id = $1 AND i.kind = 'work_item' AND i.archived_at IS NULL AND COALESCE(s.text_value, '') <> 'ato_work_closed'`
}

// ItemFilter narrows a list of work items. Every list is of the projects the
// reader opens; a filter only narrows that.
type ItemFilter struct {
	// Projects keeps these projects' items.
	Projects []string
	// Epic keeps one epic's items, by its page id.
	Epic string
	// States keeps items in these states.
	States []string
	// Assignee keeps one person's items, by address; "none" keeps the items
	// no one is assigned.
	Assignee string
	// Late keeps open items past their due date.
	Late bool
	// DueBy keeps items due on or before a date (YYYY-MM-DD).
	DueBy string
	// Query keeps items whose title or text holds it.
	Query string
	// ClosedSince leaves out the items closed before it. AllClosed keeps a
	// board from setting it, for every closed item.
	ClosedSince time.Time
	AllClosed   bool
	// IDs keeps these items, by page id, archived or not.
	IDs []string
	// Archived says whether the list holds archived items: it leaves them out
	// when unset.
	Archived Archived
	// Archive narrows and orders a list of archived items.
	Archive ArchiveFilter
	// Body reads each item's text.
	Body  bool
	Limit int
}

// conditions adds the filter's conditions to s.
func (f *ItemFilter) conditions(s *stmt, today string) {
	if len(f.Projects) > 0 {
		s.where("w.project_id = ANY(", pq.Array(f.Projects), closeParen)
	}
	if f.Epic != "" {
		s.where("w.epic_id = ", f.Epic, "")
	}
	if len(f.States) > 0 {
		s.where(stateSQL+" = ANY(", pq.Array(optionIDs(optionPrefixWork, f.States)), closeParen)
	}
	f.person(s)
	f.dates(s, today)
	text(s, f.Query)
	if len(f.IDs) > 0 {
		s.where("w.page_id = ANY(", pq.Array(f.IDs), closeParen)
		return
	}
	f.archive(s)
}

// text keeps the epics or work items whose title, text or discussion holds q,
// or that q names by reference. The discussion is the threads on the page,
// which only its project's team reads.
func text(s *stmt, q string) {
	q = strings.TrimSpace(q)
	if q == "" {
		return
	}
	like := s.arg("%" + likeEscape(q) + "%")
	cond := "(pg.title ILIKE " + like + " OR pg.body ILIKE " + like + `
	        OR EXISTS (SELECT 1 FROM portal_threads t LEFT JOIN portal_thread_events ev ON ev.thread_id = t.id AND ev.deleted_at IS NULL
	                    WHERE t.knowledge_page_id = w.page_id AND t.deleted_at IS NULL
	                      AND (t.title ILIKE ` + like + ` OR ev.body ILIKE ` + like + `))`
	if key, n, ok := workref.Split(q); ok {
		cond += " OR (pr.work_key = " + s.arg(key) + " AND w.number = " + s.arg(n) + closeParen
	}
	s.cond = append(s.cond, cond+closeParen)
}

func (f *ItemFilter) person(s *stmt) {
	switch a := strings.ToLower(strings.TrimSpace(f.Assignee)); a {
	case "":
	case "none":
		s.cond = append(s.cond, "COALESCE(asg.text_value, '') = ''")
	default:
		s.where(assignedTo, a, endAssigned)
	}
}

func (f *ItemFilter) dates(s *stmt, today string) {
	if f.Late {
		s.where("COALESCE(st.text_value, '') <> 'ato_work_closed' AND due.text_value <> '' AND due.text_value < ", today, "")
	}
	if f.DueBy != "" {
		s.where("due.text_value <> '' AND due.text_value <= ", f.DueBy, "")
	}
	if !f.ClosedSince.IsZero() {
		s.where("(COALESCE(st.text_value, '') <> 'ato_work_closed' OR st.set_at >= ", f.ClosedSince, closeParen)
	}
}

// optionIDs is the option ids of keys under a prefix.
func optionIDs(prefix string, keys []string) []string {
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, prefix+k)
	}
	return out
}

// likeEscape keeps % and _ in a search literal.
func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// EpicFilter narrows a list of epics.
type EpicFilter struct {
	Projects []string
	IDs      []string
	// Open leaves out closed and archived epics.
	Open bool
	// Query keeps epics whose title, text or discussion holds it, or that it
	// names by reference.
	Query string
	Body  bool
	Limit int
}

func (f *EpicFilter) conditions(s *stmt) {
	if len(f.Projects) > 0 {
		s.where("w.project_id = ANY(", pq.Array(f.Projects), closeParen)
	}
	if len(f.IDs) > 0 {
		s.where("w.page_id = ANY(", pq.Array(f.IDs), closeParen)
	}
	if f.Open {
		s.cond = append(s.cond, "COALESCE(es.text_value, '') NOT IN ('ato_epic_closed', 'ato_epic_archived')")
	}
	text(s, f.Query)
}
