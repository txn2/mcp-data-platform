// Package notifyqueue is the durable delivery queue: the PostgreSQL
// implementation of notification.QueueStore over the notifications table, and
// the NOTIFY side of the pg_notify wakeup it fires on every enqueue.
//
// The store and the listener are two halves of one mechanism — the store
// NOTIFYs on NotifyChannel, a listener LISTENs on it and wakes the send worker
// — so the channel name that binds them lives here. The listener itself is
// internal/pglisten, shared with every other queue that wants the same wakeup.
package notifyqueue

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/notification/notifyrender"
	"github.com/txn2/mcp-data-platform/internal/pglisten"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// NotifyChannel is the pg_notify channel that wakes the send worker when a
// row is enqueued. Producers fire it best-effort; the worker also polls.
const NotifyChannel = "notifications"

// NewListener builds the LISTEN adapter for this queue's channel. It binds the
// channel name so callers wire a listener without repeating it.
func NewListener(dsn string, notifiers ...pglisten.Notifier) *pglisten.Listener {
	return pglisten.New(dsn, NotifyChannel, notifiers...)
}

// dueClause matches rows ready for a worker: pending rows whose schedule has
// arrived, plus sending rows whose lease expired (crashed worker reclaim).
const dueClause = `((status = 'pending' AND scheduled_for <= NOW())
	OR (status = 'sending' AND locked_until < NOW()))`

// PostgresStore implements notification.QueueStore backed by the notifications table.
type PostgresStore struct {
	db *sql.DB
}

// NewPostgresStore creates a PostgreSQL-backed notification queue.
func NewPostgresStore(db *sql.DB) *PostgresStore {
	return &PostgresStore{db: db}
}

// Enqueue inserts a notification row and, for a row to be emailed, fires a
// best-effort pg_notify so a listening worker wakes without waiting for the
// next poll. A row of StatusInbox reaches the recipient's Inbox and is never
// claimed (#2906).
func (s *PostgresStore) Enqueue(ctx context.Context, n notification.Notification) error {
	if err := insert(ctx, s.db, n); err != nil {
		return err
	}
	if n.Status != notification.StatusInbox {
		// Best-effort wakeup; the worker's poll ticker is the fallback.
		_, _ = s.db.ExecContext(ctx, wake, NotifyChannel)
	}
	return nil
}

// EnqueueIn is Enqueue as part of tx: the row is there, and the worker woken,
// once what it reports is.
func EnqueueIn(ctx context.Context, tx *sql.Tx, n notification.Notification) error {
	if err := insert(ctx, tx, n); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, wake, NotifyChannel); err != nil {
		return fmt.Errorf("waking the notification worker: %w", err)
	}
	return nil
}

const wake = `SELECT pg_notify($1, '')`

// execer is the database or a transaction.
type execer interface {
	ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error)
}

func insert(ctx context.Context, db execer, n notification.Notification) error {
	payload, err := json.Marshal(n.Payload)
	if err != nil {
		return fmt.Errorf("encoding notification payload: %w", err)
	}
	if _, err := db.ExecContext(ctx, insertNotification, insertArgs(n, payload)...); err != nil {
		return fmt.Errorf("enqueueing notification: %w", err)
	}
	return nil
}

// insertNotification writes one row. A zero scheduled_for or visible_at means
// "now" by the database clock, not the Go clock, so the claim predicate
// (scheduled_for <= NOW()) and the Inbox (visible_at <= NOW()) see the row at
// once regardless of host/DB clock skew.
const insertNotification = `INSERT INTO notifications
	(recipient, category, payload, digest, scheduled_for, channel, status, visible_at, subject)
	VALUES ($1, $2, $3, $4, COALESCE($5, NOW()), $6, $7, COALESCE($8, NOW()), $9)`

// insertArgs binds insertNotification's parameters for n.
func insertArgs(n notification.Notification, payload []byte) []any {
	// An empty channel is stored as NULL rather than as '': the claim's
	// transport predicate and the partial index both read "addressed to a
	// channel" as "channel IS NOT NULL", and an empty string would be a
	// third state neither of them means.
	var channel any
	if n.Channel != "" {
		channel = n.Channel
	}
	status := n.Status
	if status == "" {
		status = notification.StatusPending
	}
	return []any{n.Recipient, n.Category, payload, n.Digest, nullTime(n.ScheduledFor), channel, status, nullTime(n.VisibleAt), notifyrender.Subject(n)}
}

// nullTime is nil for the zero time, which the insert reads as NOW().
func nullTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t
}

// notificationColumns is the scan list shared by the claim queries.
const notificationColumns = `id, recipient, category, payload, digest, status,
	attempts, last_error, scheduled_for, sent_at, created_at, channel, visible_at`

// channelRowClause matches a row addressed to a channel destination rather
// than to a person: the recipient carries the channel prefix. An email
// channel's fanned-out rows name a channel too, but are addressed to people
// and delivered over SMTP, which is why the test is the recipient and not the
// channel column.
const channelRowClause = `recipient LIKE 'channel:%'`

// transportClause narrows a claim to what filter admits. A filter admitting
// both transports adds no predicate at all, which is every deployment that
// has a mail server and a working gateway.
func transportClause(filter notification.TransportFilter) string {
	switch {
	case filter.Email && filter.Channel:
		return ""
	case filter.Channel:
		return ` AND ` + channelRowClause
	case filter.Email:
		return ` AND NOT (` + channelRowClause + `)`
	default:
		// Unreachable: the worker checks Deliverable before claiming. The
		// predicate is written anyway so a future caller that does not
		// cannot claim rows it has no transport for.
		return ` AND FALSE`
	}
}

// ClaimImmediate claims the next due non-digest row.
func (s *PostgresStore) ClaimImmediate(ctx context.Context, lease time.Duration, filter notification.TransportFilter) (*notification.Notification, error) {
	if !filter.Deliverable() {
		return nil, notification.ErrNoWork
	}
	rows, err := s.claim(ctx, lease,
		`UPDATE notifications
		   SET status = 'sending', attempts = attempts + 1,
		       locked_until = NOW() + ($1 || ' seconds')::INTERVAL
		 WHERE id = (
		     SELECT id FROM notifications
		      WHERE digest = FALSE AND `+dueClause+transportClause(filter)+`
		      ORDER BY scheduled_for, id
		      LIMIT 1
		      FOR UPDATE SKIP LOCKED)
		 RETURNING `+notificationColumns)
	if err != nil {
		return nil, err
	}
	return &rows[0], nil
}

// ClaimDigest claims all due digest rows for the recipient with the oldest
// due digest row. Concurrent workers racing for the same recipient are safe:
// the loser's UPDATE matches zero rows and reports notification.ErrNoWork.
func (s *PostgresStore) ClaimDigest(ctx context.Context, lease time.Duration, filter notification.TransportFilter) ([]notification.Notification, error) {
	if !filter.Deliverable() {
		return nil, notification.ErrNoWork
	}
	transport := transportClause(filter)
	return s.claim(ctx, lease,
		`UPDATE notifications
		   SET status = 'sending', attempts = attempts + 1,
		       locked_until = NOW() + ($1 || ' seconds')::INTERVAL
		 WHERE digest = TRUE AND `+dueClause+transport+`
		   AND recipient = (
		     SELECT recipient FROM notifications
		      WHERE digest = TRUE AND `+dueClause+transport+`
		      ORDER BY scheduled_for, id
		      LIMIT 1)
		 RETURNING `+notificationColumns)
}

// claim runs one of the claim UPDATE queries and scans the returned rows.
func (s *PostgresStore) claim(ctx context.Context, lease time.Duration, query string) ([]notification.Notification, error) {
	rows, err := s.db.QueryContext(ctx, query, int(lease.Seconds()))
	if err != nil {
		return nil, fmt.Errorf("claiming notifications: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var claimed []notification.Notification
	for rows.Next() {
		n, err := scanNotification(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning notification row: %w", err)
		}
		claimed = append(claimed, *n)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating notification rows: %w", err)
	}
	if len(claimed) == 0 {
		return nil, notification.ErrNoWork
	}
	return claimed, nil
}

// MarkSent transitions claimed rows to sent.
func (s *PostgresStore) MarkSent(ctx context.Context, ids []int64) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE notifications
		    SET status = 'sent', sent_at = NOW(), locked_until = NULL, last_error = ''
		  WHERE id = ANY($1)`, pq.Array(ids))
	if err != nil {
		return fmt.Errorf("marking notifications sent: %w", err)
	}
	return nil
}

// Retry returns claimed rows to pending, scheduled after the backoff.
func (s *PostgresStore) Retry(ctx context.Context, ids []int64, sendErr string, backoff time.Duration) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE notifications
		    SET status = 'pending', locked_until = NULL, last_error = $2,
		        scheduled_for = NOW() + ($3 || ' seconds')::INTERVAL
		  WHERE id = ANY($1)`, pq.Array(ids), sendErr, int(backoff.Seconds()))
	if err != nil {
		return fmt.Errorf("retrying notifications: %w", err)
	}
	return nil
}

// KeepAddress notes the address the email of claimed rows goes to, for one
// that is not the address they name.
func (s *PostgresStore) KeepAddress(ctx context.Context, ids []int64, address string) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE notifications SET sent_to = $2 WHERE id = ANY($1)`, pq.Array(ids), address); err != nil {
		return fmt.Errorf("noting where an email goes: %w", err)
	}
	return nil
}

// Fail marks claimed rows permanently failed.
func (s *PostgresStore) Fail(ctx context.Context, ids []int64, sendErr string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE notifications
		    SET status = 'failed', locked_until = NULL, last_error = $2
		  WHERE id = ANY($1)`, pq.Array(ids), sendErr)
	if err != nil {
		return fmt.Errorf("failing notifications: %w", err)
	}
	return nil
}

// PurgeOld marks a person's email not sent within r.PendingTTL failed, so it
// stays in their Inbox, then deletes a person's rows past the Inbox's
// retention and a channel destination's rows past theirs. Two statements:
// one statement that updated and deleted the same row would leave which one
// won unspecified.
func (s *PostgresStore) PurgeOld(ctx context.Context, r notification.Retention) (int64, error) {
	pending := int(r.PendingTTL.Seconds())
	if _, err := s.db.ExecContext(ctx,
		`UPDATE notifications
		    SET status = 'failed', locked_until = NULL, last_error = $2
		  WHERE status IN ('pending', 'sending') AND `+personRowClause+`
		    AND COALESCE(resent_at, created_at) < NOW() - ($1 || ' seconds')::INTERVAL`,
		pending, fmt.Sprintf("not sent within %d days", pending/secondsPerDay)); err != nil {
		return 0, fmt.Errorf("marking unsent notifications failed: %w", err)
	}
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM notifications
		  WHERE (`+personRowClause+` AND created_at < NOW() - ($3 || ' seconds')::INTERVAL)
		     OR (`+channelRowClause+` AND status IN ('sent', 'failed') AND created_at < NOW() - ($1 || ' seconds')::INTERVAL)
		     OR (`+channelRowClause+` AND status IN ('pending', 'sending') AND COALESCE(resent_at, created_at) < NOW() - ($2 || ' seconds')::INTERVAL)`,
		int(r.Resolved.Seconds()), pending, int(r.Inbox.Seconds()))
	if err != nil {
		return 0, fmt.Errorf("purging notifications: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("counting purged notifications: %w", err)
	}
	return n, nil
}

// personRowClause matches a row addressed to a person: everything that is
// not a channel destination's row, an email channel's fanned-out rows
// included.
const personRowClause = `recipient NOT LIKE 'channel:%'`

// secondsPerDay converts the pending window to the days its error names.
const secondsPerDay = 24 * 60 * 60

// scanNotification reads a full notifications row.
func scanNotification(row interface{ Scan(dest ...any) error }) (*notification.Notification, error) {
	var n notification.Notification
	var payload []byte
	var sentAt sql.NullTime
	var channel sql.NullString
	if err := row.Scan(&n.ID, &n.Recipient, &n.Category, &payload, &n.Digest,
		&n.Status, &n.Attempts, &n.LastError, &n.ScheduledFor, &sentAt, &n.CreatedAt, &channel, &n.VisibleAt); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(payload, &n.Payload); err != nil {
		return nil, fmt.Errorf("decoding notification payload: %w", err)
	}
	if sentAt.Valid {
		n.SentAt = &sentAt.Time
	}
	n.Channel = channel.String
	return &n, nil
}

// Verify interface compliance.
var _ notification.QueueStore = (*PostgresStore)(nil)
