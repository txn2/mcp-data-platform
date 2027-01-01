// Package chatsweep erases what the chats (#3602, #3603) do not keep any longer.
package chatsweep

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Sweeper is what the chats are kept in.
type Sweeper struct {
	DB *sql.DB
	// Resource erases a file of a project's Resources, and Object one of the platform's
	// own store. Either is nil where there is none.
	Resource, Object func(ctx context.Context, id string) error
}

const (
	// unsentKept is how long a file is kept that was uploaded and not sent.
	unsentKept = 24 * time.Hour
	// sweptAtOnce is how many of each kind one pass takes.
	sweptAtOnce = 1000
)

const (
	// eraseSQL takes the text, the files, the reactions and the sender's key from
	// what was deleted. What is left is that there was a message, whose, and when.
	eraseSQL = `
WITH old AS (SELECT id FROM chat_messages WHERE deleted_at < $1 AND erased_at IS NULL ORDER BY deleted_at LIMIT $2 FOR UPDATE SKIP LOCKED),
     files AS (DELETE FROM chat_files f USING old WHERE f.message_id = old.id),
     reactions AS (DELETE FROM chat_reactions r USING old WHERE r.message_id = old.id)
UPDATE chat_messages m SET body = '', client_key = m.id, erased_at = NOW() FROM old WHERE m.id = old.id`
	// oldSQL deletes what is from before a time, with its replies, its files and all
	// else of it. The start of a thread stays while a later reply does.
	oldSQL = `
DELETE FROM chat_messages WHERE id IN (
    SELECT m.id FROM chat_messages m WHERE m.created_at < $1
       AND NOT EXISTS (SELECT 1 FROM chat_messages r WHERE r.parent_id = m.id AND r.created_at >= $1)
     ORDER BY m.created_at LIMIT $2 FOR UPDATE SKIP LOCKED)`
	// oldStartsSQL has such a start read as one that was deleted.
	oldStartsSQL = `
WITH old AS (SELECT id FROM chat_messages WHERE created_at < $1 AND erased_at IS NULL ORDER BY created_at LIMIT $2 FOR UPDATE SKIP LOCKED),
     files AS (DELETE FROM chat_files f USING old WHERE f.message_id = old.id),
     reactions AS (DELETE FROM chat_reactions r USING old WHERE r.message_id = old.id),
     named AS (DELETE FROM chat_mentions n USING old WHERE n.message_id = old.id)
UPDATE chat_messages m SET body = '', client_key = m.id, deleted_at = COALESCE(deleted_at, NOW()), erased_at = NOW() FROM old WHERE m.id = old.id`
	// oldNoticesSQL deletes the notices whose newest message was deleted for its age.
	oldNoticesSQL = `
DELETE FROM notifications WHERE id IN (
    SELECT n.id FROM notifications n WHERE n.category = 'chat' AND n.created_at < $1
       AND NOT EXISTS (SELECT 1 FROM chat_messages m WHERE m.chat_id = n.payload ->> 'item_id' AND m.seq = (n.payload #>> '{chat,seq}')::BIGINT AND m.erased_at IS NULL)
     LIMIT $2)`
	unsentSQL  = `DELETE FROM chat_files WHERE id IN (SELECT id FROM chat_files WHERE message_id IS NULL AND created_at < $1 LIMIT $2)`
	goneSQL    = `SELECT id, COALESCE(resource_id, ''), COALESCE(object_key, '') FROM chat_files_gone ORDER BY gone_at LIMIT $1`
	deletedSQL = `DELETE FROM chat_files_gone WHERE id = $1`
	hereOldSQL = `DELETE FROM portal_here WHERE seen_at < NOW() - INTERVAL '1 day'`
)

// Run erases the messages that were deleted before one time, and takes those that
// were written before another. It deletes the files that nobody sent, and then the
// content of every file whose row is gone. It answers how many messages and files it
// took, and runs on one replica at a time. A zero time takes no message.
func (s *Sweeper) Run(ctx context.Context, deleted, written time.Time) (int64, error) {
	var n int64
	var failed []error
	for _, step := range []struct {
		doing, query string
		skip         bool
		args         []any
	}{
		{"erasing deleted messages", eraseSQL, deleted.IsZero(), []any{deleted, sweptAtOnce}},
		{"deleting old messages", oldSQL, written.IsZero(), []any{written, sweptAtOnce}},
		{"erasing the starts of threads that go on", oldStartsSQL, written.IsZero(), []any{written, sweptAtOnce}},
		{"deleting the notices about old messages", oldNoticesSQL, written.IsZero(), []any{written, sweptAtOnce}},
		{"deleting the files nobody sent", unsentSQL, false, []any{time.Now().Add(-unsentKept), sweptAtOnce}},
	} {
		if step.skip {
			continue
		}
		took, err := s.sweepAll(ctx, step.query, step.args...)
		if err != nil {
			failed = append(failed, fmt.Errorf("while %s: %w", step.doing, err))
		}
		n += took
	}
	if _, err := s.DB.ExecContext(ctx, hereOldSQL); err != nil {
		failed = append(failed, fmt.Errorf("forgetting who had the portal open: %w", err))
	}
	for gone := int64(sweptAtOnce); gone == sweptAtOnce; n += gone {
		var err error
		if gone, err = s.dropContent(ctx); err != nil {
			failed = append(failed, err)
			n += gone
			break
		}
	}
	if err := errors.Join(failed...); err != nil {
		return n, fmt.Errorf("sweeping the chats: %w", err)
	}
	return n, nil
}

// sweepAll runs a statement that takes at most sweptAtOnce rows until it takes fewer.
func (s *Sweeper) sweepAll(ctx context.Context, query string, args ...any) (all int64, err error) {
	for n := int64(sweptAtOnce); n == sweptAtOnce; all += n {
		done, err := s.DB.ExecContext(ctx, query, args...)
		if err != nil {
			return all, fmt.Errorf("after %d: %w", all, err)
		}
		if n, err = done.RowsAffected(); err != nil {
			return all, fmt.Errorf("after %d: %w", all, err)
		}
	}
	return all, nil
}

// goneFile is a file whose row is gone.
type goneFile struct{ id, resource, object string }

// dropContent deletes the content of the files whose rows are gone. One whose
// deletion fails stays on the list.
func (s *Sweeper) dropContent(ctx context.Context) (int64, error) {
	files, err := s.gone(ctx)
	if err != nil {
		return 0, err
	}
	var n int64
	var failed []error
	for _, f := range files {
		if err := s.drop(ctx, f); err != nil {
			failed = append(failed, err)
			continue
		}
		n++
	}
	if err := errors.Join(failed...); err != nil {
		return n, fmt.Errorf("deleting the content of files: %w", err)
	}
	return n, nil
}

func (s *Sweeper) gone(ctx context.Context) (out []goneFile, err error) {
	rows, err := s.DB.QueryContext(ctx, goneSQL, sweptAtOnce)
	if err != nil {
		return nil, fmt.Errorf("listing the files to delete: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var f goneFile
		if err := rows.Scan(&f.id, &f.resource, &f.object); err != nil {
			return nil, fmt.Errorf("reading a file to delete: %w", err)
		}
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing the files to delete: %w", err)
	}
	return out, nil
}

func (s *Sweeper) drop(ctx context.Context, f goneFile) error {
	switch {
	case f.resource != "" && s.Resource != nil:
		if err := s.Resource(ctx, f.resource); err != nil {
			return fmt.Errorf("deleting a file of a project's chat: %w", err)
		}
	case f.object != "" && s.Object != nil:
		if err := s.Object(ctx, f.object); err != nil {
			return fmt.Errorf("deleting a stored file of a chat: %w", err)
		}
	default:
		return errors.New("a file of a chat cannot be deleted: this server has no store for it")
	}
	if _, err := s.DB.ExecContext(ctx, deletedSQL, f.id); err != nil {
		return fmt.Errorf("noting a deleted file of a chat: %w", err)
	}
	return nil
}
