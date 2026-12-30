package notifyqueue

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"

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

// reachedPagesSQL finds the page by the thread, and by what the notice itself
// says it is about once the thread was purged.
const reachedPagesSQL = `NOT EXISTS (SELECT 1 FROM (SELECT COALESCE(
	(SELECT knowledge_page_id FROM portal_threads WHERE id = {table}.payload->>'item_id'),
	CASE WHEN {table}.payload->'about'->>'kind' = 'knowledge_page' AND {table}.payload->>'kind' = ANY(?)
		THEN {table}.payload->'about'->>'id' END) AS knowledge_page_id) nt WHERE NOT (?))`

// ReachedPages leaves out the rows of table about what was said on a knowledge
// page the caller on ctx cannot open now: a person who left a project is not
// shown what was told them of it before (#3596). Nil when they read every page.
// table is a name the calling statement writes, never caller input.
func ReachedPages(ctx context.Context, table string) sq.Sqlizer {
	reads := knowledgepage.ReadableJoined(ctx, "nt.knowledge_page_id")
	if reads == nil {
		return nil
	}
	return sq.Expr(strings.ReplaceAll(reachedPagesSQL, "{table}", table), pq.Array(notification.ThreadKinds()), reads)
}

// numberedReach is ReachedPages with its values numbered after n others.
func numberedReach(ctx context.Context, n int) (clause string, args []any) {
	cond := ReachedPages(ctx, "notifications")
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

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing notifications: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []notification.Notification
	for rows.Next() {
		n, err := scanNotification(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning notification row: %w", err)
		}
		out = append(out, *n)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating notification rows: %w", err)
	}
	return out, nil
}

// Count returns how many rows match the filter, ignoring its paging fields.
func (s *PostgresStore) Count(ctx context.Context, filter notification.HistoryFilter) (int, error) {
	where, args := historyWhere(ctx, filter)
	var total int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM notifications`+where, args...).Scan(&total)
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
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("counting notifications by status: %w", err)
	}
	defer func() { _ = rows.Close() }()

	counts := make(map[string]int)
	for rows.Next() {
		var status string
		var count int
		if err := rows.Scan(&status, &count); err != nil {
			return nil, fmt.Errorf("scanning notification status count: %w", err)
		}
		counts[status] = count
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating notification status counts: %w", err)
	}
	return counts, nil
}

// Verify interface compliance.
var _ notification.HistoryStore = (*PostgresStore)(nil)
