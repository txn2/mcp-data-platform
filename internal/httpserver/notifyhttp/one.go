package notifyhttp

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	sq "github.com/Masterminds/squirrel"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// Shown is a notification as the Inbox of its recipient shows it.
type Shown struct {
	notification.Notification
	Unread   bool
	ThreadID string
}

// One is the notification id as the Inbox of email shows it now, nil when it does
// not: it is somebody else's, or not shown yet, or about something they can no
// longer open. ctx is the context of a request of theirs that the portal admitted.
func One(ctx context.Context, db *sql.DB, email string, id int64) (*Shown, error) {
	l := notifications(ctx, email)
	l.Reach = sq.And{l.Reach, sq.Eq{"n.id": id}}
	var out *Shown
	err := read(ctx, db, l, listquery.Request{Page: 1, PerPage: 1}, func(s *Shown) { out = s })
	return out, err
}

// Since is the unread notifications that the Inbox of email began to show in the
// last away, the newest at most most of them.
func Since(ctx context.Context, db *sql.DB, email string, away time.Duration, most int) ([]int64, error) {
	l := notifications(ctx, email)
	l.Reach = sq.And{l.Reach, sq.Expr("n.read_at IS NULL"), sq.Expr("n.visible_at > NOW() - make_interval(secs => ?)", away.Seconds())}
	var out []int64
	err := read(ctx, db, l, listquery.Request{Page: 1, PerPage: most}, func(s *Shown) { out = append(out, s.ID) })
	return out, err
}

func read(ctx context.Context, db *sql.DB, l listquery.SQL, req listquery.Request, each func(*Shown)) error {
	q, err := l.Rows(req, shownColumns...)
	if err != nil {
		return fmt.Errorf("asking for notifications: %w", err)
	}
	err = l.Read(ctx, db, q, func(rows *sql.Rows) error {
		s, err := shownOf(rows)
		if err == nil {
			each(s)
		}
		return err
	})
	if err != nil {
		return fmt.Errorf("reading notifications: %w", err)
	}
	return nil
}

// told is the notifications with who each tells of and the comment it is about.
const told = `notifications n LEFT JOIN users u ON u.email = lower(n.payload->>'actor')
			LEFT JOIN portal_thread_events e ON e.id = n.payload->>'event_id'`

// shownColumns is what shownOf reads of a row of told.
var shownColumns = []string{"n.id", "n.recipient", "n.category", "COALESCE(n.channel, '')", "n.payload", "n.visible_at", "n.read_at IS NULL", "COALESCE(e.thread_id, '')"}

func shownOf(rows *sql.Rows) (*Shown, error) {
	var s Shown
	var payload []byte
	if err := rows.Scan(&s.ID, &s.Recipient, &s.Category, &s.Channel, &payload, &s.VisibleAt, &s.Unread, &s.ThreadID); err != nil {
		return nil, fmt.Errorf("reading a notification: %w", err)
	}
	if err := json.Unmarshal(payload, &s.Payload); err != nil {
		return nil, fmt.Errorf("reading what a notification says: %w", err)
	}
	return &s, nil
}

// itemOf is a notification as a row of the page.
func itemOf(s *Shown) ListItem {
	it := ListItem{HistoryItem: historyItem(s.Notification), Channel: s.Channel, ThreadID: s.ThreadID}
	it.Unread = s.Unread
	return it
}
