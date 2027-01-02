package notifyqueue

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"strings"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/libscope"
	"github.com/txn2/mcp-data-platform/internal/nojit"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// historyWhere builds the WHERE clause and argument list shared by the three
// history queries. Every filter value is bound as a parameter; nothing the
// caller supplies is ever concatenated into the SQL, so the returned clause
// text is assembled purely from fixed column names and $N placeholders.
func historyWhere(ctx context.Context, filter notification.HistoryFilter) (clause string, args []any) {
	var clauses []string
	add := func(column, value string) {
		if value == "" {
			return
		}
		args = append(args, value)
		clauses = append(clauses, column+" = $"+strconv.Itoa(len(args)))
	}
	add("recipient", filter.Recipient)
	add("status", filter.Status)
	add("category", filter.Category)
	add("channel", filter.Channel)
	if filter.Unread {
		clauses = append(clauses, "read_at IS NULL")
	}
	if filter.Inbox {
		clauses = append(clauses, "visible_at <= NOW()")
	}
	if len(filter.ExceptKinds) > 0 {
		// A row whose payload names no kind is kept: <> ALL over a NULL kind
		// would drop it.
		args = append(args, pq.Array(filter.ExceptKinds))
		clauses = append(clauses, "COALESCE(payload->>'kind', '') <> ALL($"+strconv.Itoa(len(args))+")")
	}
	if filter.Opened {
		if clause, reads := numberedReach(ctx, len(args)); clause != "" {
			clauses, args = append(clauses, clause), append(args, reads...)
		}
	}
	if filter.Emails {
		clauses = append(clauses, "status <> '"+notification.StatusInbox+"'")
	}
	if len(clauses) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(clauses, " AND "), args
}

// reachedThreadsSQL finds the page or the project by the thread, and by what the
// notice itself says it is about once the thread was purged.
const reachedThreadsSQL = `NOT EXISTS (SELECT 1 FROM (SELECT
	COALESCE(MAX(t.knowledge_page_id), MAX(CASE WHEN a.kind = 'knowledge_page' THEN a.id END)) AS knowledge_page_id,
	COALESCE(MAX(t.project_id), MAX(CASE WHEN a.kind = 'project' THEN a.id END)) AS project_id
	FROM (SELECT {table}.payload->'about'->>'kind' AS kind, {table}.payload->'about'->>'id' AS id, {table}.payload->>'item_id' AS thread
		WHERE {table}.payload->>'kind' = ANY(?)) a LEFT JOIN portal_threads t ON t.id = a.thread) nt WHERE NOT (?))`

// Reached leaves out the rows of table about what the caller on ctx cannot open
// now: a person who left a project is not shown what was told them of it before.
// Nil when they open everything. table is a name the calling statement writes,
// never caller input.
func Reached(ctx context.Context, table string) sq.Sqlizer {
	out := sq.And{}
	for _, c := range []sq.Sqlizer{reachedThreads(ctx, table), reachedBudgets(ctx, table), reachedAssigned(ctx, table), reachedChats(ctx, table)} {
		if c != nil {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// budgetsSQL finds the project of what a budget is on as it is now, and whether
// what is compared is for its Leads alone, by the rule a budget itself is shown by
// (worklog's Reader.compared): a figure for Leads alone that takes in a project
// they do not lead is not theirs to read. An item, a field or an attribute that is
// gone is nobody's to read.
const budgetsSQL = `(COALESCE({table}.payload->>'kind', '') <> ? OR EXISTS (SELECT 1
	  FROM projects p
	 WHERE p.id = COALESCE((SELECT w.project_id FROM project_work w WHERE w.page_id = {table}.payload#>>'{about,id}'), {table}.payload#>>'{about,id}')
	   AND p.id = ANY(?)
	   AND (SELECT COUNT(*) FROM attributes a WHERE a.id IN ({table}.payload#>>'{budget,field_id}', {table}.payload#>>'{budget,attribute_id}')
	           AND (a.visibility <> ? OR (p.id = ANY(?)
	                AND NOT (a.id = {table}.payload#>>'{budget,field_id}' AND {table}.payload#>>'{about,kind}' = 'project'
	                         AND (p.id, {table}.payload#>>'{budget,log_id}') IN (` + takesInSQL + `))))) = 2))`

// takesInSQL is each project with each logbook of which its figures take in what is
// recorded in a project below it, for those below it that are asked for. It names
// nothing of a notice, so it is read once for a list or a count, and only when one
// of the notices is about a figure for Leads alone.
const takesInSQL = `
	WITH RECURSIVE up (part, id, depth) AS (
		SELECT s.id, s.parent_id, 1 FROM projects s WHERE s.id = ANY(?) AND s.parent_id IS NOT NULL
		UNION ALL
		SELECT up.part, s.parent_id, up.depth + 1 FROM up JOIN projects s ON s.id = up.id WHERE s.parent_id IS NOT NULL AND up.depth < 16)
	SELECT up.id, l.group_id FROM up CROSS JOIN project_logs l CROSS JOIN LATERAL (
	       SELECT 1 FROM project_log_entries e WHERE e.log_id = l.group_id
	          AND e.item_id = ANY(ARRAY(SELECT up.part UNION ALL SELECT w.page_id FROM project_work w WHERE w.project_id = up.part)) LIMIT 1) one
	 WHERE up.id = ANY(?)`

// reachedBudgets leaves out the rows about a budget the caller does not read
// (#3738): of an item they do not open, or of figures that are for the Leads of
// a project they do not lead.
func reachedBudgets(ctx context.Context, table string) sq.Sqlizer {
	in := knowledgepage.Projects(ctx)
	if in.All {
		return nil
	}
	others := slices.DeleteFunc(slices.Clone(in.Projects), func(id string) bool { return slices.Contains(in.Leads, id) })
	leads := pq.Array(in.Leads)
	return sq.Expr(strings.ReplaceAll(budgetsSQL, "{table}", table), notification.KindBudget, pq.Array(in.Projects), attribute.Managers, leads, pq.Array(others), leads)
}

// assignedSQL finds the projects of the assigned items as they are now. An item that
// is gone is nobody's to read.
const assignedSQL = `(COALESCE({table}.payload->>'kind', '') <> ? OR EXISTS (SELECT 1
	  FROM project_work w JOIN portal_knowledge_pages g ON g.id = w.page_id AND g.deleted_at IS NULL
	 WHERE w.page_id IN (SELECT jsonb_array_elements_text({table}.payload#>'{assigned,items}')) AND w.project_id = ANY(?)))`

// reachedAssigned leaves out the rows about work that was assigned to the caller in
// a project they do not open now (#3756).
func reachedAssigned(ctx context.Context, table string) sq.Sqlizer {
	in := knowledgepage.Projects(ctx)
	if in.All {
		return nil
	}
	return sq.Expr(strings.ReplaceAll(assignedSQL, "{table}", table), notification.KindAssigned, pq.Array(in.Projects))
}

// chatsSQL finds whether a row is of a chat that the caller opens: of General where the
// portal shows them chats, of a project's, which has the project's id, and of one between people that its recipient is in
// now.
const chatsSQL = `(COALESCE({table}.payload->>'kind', '') <> ?
	OR CASE WHEN LEFT({table}.payload->>'item_id', 4) = 'cht_'
		THEN {table}.recipient = ? AND {table}.payload->>'item_id' IN (SELECT m.chat_id FROM chat_people m JOIN users u ON u.person_id = m.person_id WHERE u.email = {table}.recipient)
		WHEN {table}.payload->>'item_id' = '` + libscope.GeneralID + `' THEN ?::BOOLEAN
		ELSE ? OR {table}.payload->>'item_id' = ANY(?) END)`

// reachedChats leaves out the rows about a chat the caller does not open now (#3602,
// #3603). That somebody wrote in a chat between people is told to the person alone,
// signed in themselves: to no key, to no tool and to no administrator.
func reachedChats(ctx context.Context, table string) sq.Sqlizer {
	in := knowledgepage.Projects(ctx)
	return sq.Expr(strings.ReplaceAll(chatsSQL, "{table}", table), notification.KindChat, in.Person, in.Chats, in.All, pq.Array(in.Projects))
}

// reachedThreads leaves out the rows about what was said on a knowledge page
// (#3596) or in a topic of a project (#3597) the caller cannot open.
func reachedThreads(ctx context.Context, table string) sq.Sqlizer {
	reads := sq.And{}
	for _, c := range []sq.Sqlizer{knowledgepage.ReadableJoined(ctx, "nt.knowledge_page_id"), knowledgepage.InOpenedProject(ctx, "nt.project_id")} {
		if c != nil {
			reads = append(reads, c)
		}
	}
	if len(reads) == 0 {
		return nil
	}
	return sq.Expr(strings.ReplaceAll(reachedThreadsSQL, "{table}", table), pq.Array(notification.ThreadKinds()), reads)
}

// numberedReach is Reached with its values numbered after n others.
func numberedReach(ctx context.Context, n int) (clause string, args []any) {
	cond := Reached(ctx, "notifications")
	if cond == nil {
		return "", nil
	}
	clause, args, err := cond.ToSql()
	if err != nil {
		return "FALSE", nil
	}
	for range args {
		n++
		clause = strings.Replace(clause, "?", "$"+strconv.Itoa(n), 1)
	}
	return clause, args
}

// List returns one page of notification history, newest first.
func (s *PostgresStore) List(ctx context.Context, filter notification.HistoryFilter) ([]notification.Notification, error) {
	where, args := historyWhere(ctx, filter)
	args = append(args, filter.EffectiveLimit(), max(filter.Offset, 0))
	order := `created_at`
	if filter.Inbox {
		// The Inbox reads newest first by when each row reached it.
		order = `visible_at`
	}
	// #nosec G202 -- every part is fixed text: notificationColumns is a
	// package constant, `where` is built by historyWhere from constant column
	// names and $N placeholders, `order` is one of two constant column names,
	// and the two trailing placeholder numbers are derived from len(args).
	// Filter values reach the database only as bound parameters below.
	query := `SELECT ` + notificationColumns + ` FROM notifications` + where +
		` ORDER BY ` + order + ` DESC, id DESC` +
		` LIMIT $` + strconv.Itoa(len(args)-1) + ` OFFSET $` + strconv.Itoa(len(args))

	var out []notification.Notification
	err := nojit.Rows(ctx, s.db, func(rows *sql.Rows) error {
		n, err := scanNotification(rows)
		if err != nil {
			return fmt.Errorf("scanning notification row: %w", err)
		}
		out = append(out, *n)
		return nil
	}, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing notifications: %w", err)
	}
	return out, nil
}

// Count returns how many rows match the filter, ignoring its paging fields.
func (s *PostgresStore) Count(ctx context.Context, filter notification.HistoryFilter) (int, error) {
	where, args := historyWhere(ctx, filter)
	var total int
	err := nojit.Row(ctx, s.db, []any{&total}, `SELECT COUNT(*) FROM notifications`+where, args...)
	if err != nil {
		return 0, fmt.Errorf("counting notifications: %w", err)
	}
	return total, nil
}

// CountsByStatus returns the per-status row counts for the filter. Statuses
// with no rows are absent from the map; callers render a zero for them.
func (s *PostgresStore) CountsByStatus(ctx context.Context, filter notification.HistoryFilter) (map[string]int, error) {
	where, args := historyWhere(ctx, filter)
	// #nosec G202 -- `where` is historyWhere's constant clause text; the
	// filter values are bound as args.
	query := `SELECT status, COUNT(*) FROM notifications` + where + ` GROUP BY status`
	counts := make(map[string]int)
	err := nojit.Rows(ctx, s.db, func(rows *sql.Rows) error {
		var status string
		var count int
		if err := rows.Scan(&status, &count); err != nil {
			return fmt.Errorf("scanning notification status count: %w", err)
		}
		counts[status] = count
		return nil
	}, query, args...)
	if err != nil {
		return nil, fmt.Errorf("counting notifications by status: %w", err)
	}
	return counts, nil
}

// Verify interface compliance.
var _ notification.HistoryStore = (*PostgresStore)(nil)
