package notifyqueue

import (
	"context"
	"fmt"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// The read state of a person's notifications in the portal (#2512), and the
// removal of a deleted message's text from the rows it produced (#2514).

// UnreadAmong reports which of ids are the recipient's unread rows.
func (s *PostgresStore) UnreadAmong(ctx context.Context, recipient string, ids []int64) (map[int64]bool, error) {
	out := make(map[int64]bool, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id FROM notifications WHERE recipient = $1 AND read_at IS NULL AND id = ANY($2)`,
		recipient, pq.Array(ids))
	if err != nil {
		return nil, fmt.Errorf("reading unread notifications: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scanning unread notification: %w", err)
		}
		out[id] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating unread notifications: %w", err)
	}
	return out, nil
}

// MarkRead marks the recipient's rows read: those in ids, or all of them when
// ids is empty. The recipient is in every statement, so an id belonging to
// someone else matches nothing.
func (s *PostgresStore) MarkRead(ctx context.Context, recipient string, ids []int64) (int64, error) {
	query := `UPDATE notifications SET read_at = NOW() WHERE recipient = $1 AND read_at IS NULL`
	args := []any{recipient}
	if len(ids) > 0 {
		query += ` AND id = ANY($2)`
		args = append(args, pq.Array(ids))
	}
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, fmt.Errorf("marking notifications read: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("counting notifications marked read: %w", err)
	}
	return n, nil
}

// MarkReadAbout marks the recipient's unread rows about one item read: the
// rows whose payload names it, which is how opening the item or thread a
// notification is about clears it (#2906).
func (s *PostgresStore) MarkReadAbout(ctx context.Context, recipient, itemID string) (int64, error) {
	if itemID == "" {
		return 0, nil
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE notifications SET read_at = NOW()
		  WHERE recipient = $1 AND read_at IS NULL AND payload ->> 'item_id' = $2`, recipient, itemID)
	if err != nil {
		return 0, fmt.Errorf("marking notifications about an item read: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("counting notifications marked read: %w", err)
	}
	return n, nil
}

// RetractEvent takes a deleted thread message's text out of the queue: the
// rows not yet sent are never sent, and every row loses the snippet and reads
// as read, so neither the mail worker nor any listing repeats what it said.
// The rows stay in their recipients' Inboxes, as the ones already sent always
// did (#2906).
func (s *PostgresStore) RetractEvent(ctx context.Context, eventID string) error {
	if eventID == "" {
		return nil
	}
	if _, err := s.db.ExecContext(ctx,
		`UPDATE notifications
		    SET status = CASE WHEN status = $2 THEN $3 ELSE status END,
		        payload = payload - 'message', read_at = COALESCE(read_at, NOW())
		  WHERE payload ? 'event_id' AND payload ->> 'event_id' = $1`,
		eventID, notification.StatusPending, notification.StatusInbox); err != nil {
		return fmt.Errorf("removing a deleted message's text: %w", err)
	}
	return nil
}

// Withhold keeps claimed rows from being sent: they stay in their recipients'
// Inboxes, which show them only while the recipient opens what they are about.
func (s *PostgresStore) Withhold(ctx context.Context, ids []int64) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE notifications SET status = $2 WHERE id = ANY($1)`,
		pq.Array(ids), notification.StatusInbox); err != nil {
		return fmt.Errorf("withholding notifications: %w", err)
	}
	return nil
}

// PutBack returns claimed rows to the queue for wait, as if they had not been
// claimed: nothing was tried, so the attempt is not counted (#3738).
func (s *PostgresStore) PutBack(ctx context.Context, ids []int64, wait time.Duration) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE notifications
		    SET status = $2, locked_until = NULL, attempts = GREATEST(attempts - 1, 0),
		        scheduled_for = NOW() + ($3 || ' seconds')::INTERVAL
		  WHERE id = ANY($1)`,
		pq.Array(ids), notification.StatusPending, int(wait.Seconds())); err != nil {
		return fmt.Errorf("putting back notifications: %w", err)
	}
	return nil
}

// DropPending stops the not-yet-sent email of one kind about one item and
// returns how many rows it stopped: an approval request decided before its
// approvers' notices went out sends none (#2725). The rows stay in their
// recipients' Inboxes, read, since nothing waits on them any longer (#2906).
// A row already sent, or being sent, is left alone.
func (s *PostgresStore) DropPending(ctx context.Context, kind, itemID string) (int64, error) {
	if kind == "" || itemID == "" {
		return 0, nil
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE notifications SET status = $4, read_at = COALESCE(read_at, NOW())
		  WHERE status = $1 AND payload ->> 'kind' = $2 AND payload ->> 'item_id' = $3`,
		notification.StatusPending, kind, itemID, notification.StatusInbox)
	if err != nil {
		return 0, fmt.Errorf("stopping pending notifications: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("counting stopped notifications: %w", err)
	}
	return n, nil
}

// WithdrawStatus deletes the notice of a status change that was undone
// (#2908), of a request to validate or its answer (#3306), or of a decision
// about an insight (#3339): every row of
// those kinds naming the change that no one was sent, so nobody is told of a change that did not happen. A row already
// sent, or being sent, is left alone; the undo window it waited out makes
// that a row whose window an undo could not have been inside.
func (s *PostgresStore) WithdrawStatus(ctx context.Context, eventID string) (int64, error) {
	if eventID == "" {
		return 0, nil
	}
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM notifications
		  WHERE payload ? 'event_id' AND payload ->> 'event_id' = $1 AND payload ->> 'kind' = ANY($2)
		    AND status IN ($3, $4)`,
		eventID, pq.Array([]string{notification.KindThreadStatus, notification.KindValidationRequest, notification.KindValidationAnswer, notification.KindInsightDecision}),
		notification.StatusPending, notification.StatusInbox)
	if err != nil {
		return 0, fmt.Errorf("withdrawing a status change's notice: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("counting withdrawn notices: %w", err)
	}
	return n, nil
}

var _ notification.InboxStore = (*PostgresStore)(nil)
