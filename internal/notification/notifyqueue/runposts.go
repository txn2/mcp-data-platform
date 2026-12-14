package notifyqueue

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// RunPosts reads the posts one managed-script run made, oldest first: the ones
// to channels, and the messages to people by name (#3044). A post is
// identified by the run recorded on its document and the instant it was
// queued: the rows of one send share the transaction's NOW().
func (s *PostgresStore) RunPosts(ctx context.Context, runID string) ([]notification.RunPost, error) {
	posts, err := s.channelPosts(ctx, runID)
	if err != nil {
		return nil, err
	}
	messages, err := s.peoplePosts(ctx, runID)
	if err != nil {
		return nil, err
	}
	posts = append(posts, messages...)
	slices.SortStableFunc(posts, func(a, b notification.RunPost) int { return a.QueuedAt.Compare(b.QueuedAt) })
	return posts, nil
}

// channelPosts reads the posts a run made to channels.
func (s *PostgresStore) channelPosts(ctx context.Context, runID string) ([]notification.RunPost, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT channel, created_at, MIN(payload->'document'->>'title'), COUNT(*) FILTER (WHERE status <> 'inbox'),
		        COUNT(*) FILTER (WHERE status = 'sent'), COUNT(*) FILTER (WHERE status = 'failed'),
		        MAX(sent_at), COALESCE(MAX(NULLIF(last_error, '')), ''),
		        COALESCE(MAX((payload->>'opted_out')::int), 0),
		        COALESCE(MIN(payload->'document'->>'reply_to'), ''),
		        COALESCE(MIN(payload->'document'->>'reply_to_from'), ''),
		        COALESCE(MIN(payload->'document'->>'reply_to_refused'), '')
		   FROM notifications
		  WHERE channel IS NOT NULL AND payload->'document'->'source'->>'run_id' = $1
		  GROUP BY channel, created_at
		  ORDER BY created_at, channel`, runID)
	if err != nil {
		return nil, fmt.Errorf("reading run %s's posts: %w", runID, err)
	}
	defer func() { _ = rows.Close() }()
	out := []notification.RunPost{}
	for rows.Next() {
		var (
			p      notification.RunPost
			title  sql.NullString
			sentAt sql.NullTime
		)
		if err := rows.Scan(&p.Channel, &p.QueuedAt, &title, &p.Deliveries, &p.Sent, &p.Failed, &sentAt, &p.LastError, &p.OptedOut,
			&p.ReplyTo, &p.ReplyToFrom, &p.ReplyToRefused); err != nil {
			return nil, fmt.Errorf("scanning a run post: %w", err)
		}
		p.Title = title.String
		if sentAt.Valid {
			p.LastSentAt = &sentAt.Time
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating run posts: %w", err)
	}
	return out, nil
}

// peoplePosts reads the messages a run sent to people by name, one post for
// each message with a recipient for each of its rows.
func (s *PostgresStore) peoplePosts(ctx context.Context, runID string) ([]notification.RunPost, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT recipient, status, digest, last_error, sent_at, created_at, payload
		   FROM notifications
		  WHERE channel IS NULL AND payload->>'kind' = 'message' AND payload->'document'->'source'->>'run_id' = $1
		  ORDER BY created_at, id`, runID)
	if err != nil {
		return nil, fmt.Errorf("reading run %s's messages: %w", runID, err)
	}
	defer func() { _ = rows.Close() }()
	out := []notification.RunPost{}
	for rows.Next() {
		n, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		if len(out) == 0 || !out[len(out)-1].QueuedAt.Equal(n.CreatedAt) {
			out = append(out, messagePost(n))
		}
		addRecipient(&out[len(out)-1], n)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating run messages: %w", err)
	}
	return out, nil
}

// scanMessage reads one message row.
func scanMessage(rows *sql.Rows) (notification.Notification, error) {
	var (
		n       notification.Notification
		lastErr sql.NullString
		sentAt  sql.NullTime
		payload []byte
	)
	if err := rows.Scan(&n.Recipient, &n.Status, &n.Digest, &lastErr, &sentAt, &n.CreatedAt, &payload); err != nil {
		return n, fmt.Errorf("scanning a run message: %w", err)
	}
	if err := json.Unmarshal(payload, &n.Payload); err != nil {
		return n, fmt.Errorf("decoding a run message: %w", err)
	}
	if n.Payload.People == nil {
		n.Payload.People = &notification.PeopleMessage{}
	}
	n.LastError = lastErr.String
	if sentAt.Valid {
		n.SentAt = &sentAt.Time
	}
	return n, nil
}

// messagePost is the post a message's first row opens.
func messagePost(n notification.Notification) notification.RunPost {
	return notification.RunPost{
		Title: n.Payload.ItemTitle, QueuedAt: n.CreatedAt, NotSent: n.Payload.People.NotSent,
		AssetID: n.Payload.ItemID, AssetVersion: n.Payload.People.AssetVersion,
	}
}

// addRecipient counts one row into its post and lists its recipient.
func addRecipient(p *notification.RunPost, n notification.Notification) {
	if n.Status == notification.StatusInbox {
		p.OptedOut++
	} else {
		p.Deliveries++
	}
	switch n.Status {
	case notification.StatusSent:
		p.Sent++
	case notification.StatusFailed:
		p.Failed++
	}
	if n.SentAt != nil && (p.LastSentAt == nil || n.SentAt.After(*p.LastSentAt)) {
		p.LastSentAt = n.SentAt
	}
	if n.LastError != "" {
		p.LastError = n.LastError
	}
	p.Recipients = append(p.Recipients, n)
}
