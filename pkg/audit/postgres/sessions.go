package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/logsan"
)

// audit_sessions holds one row for each session (#3311). The trigger of
// migration 000350 adds each call as it is written. The calls from before the
// migration are added here, a day at a time from the newest, so that a large
// audit log neither holds the start of the server nor one long transaction.

const (
	// sessionsFillWait is how long after the migration the first day is read,
	// by when most calls made before it are written. The trigger counts those
	// that end later.
	sessionsFillWait = time.Minute
	// sessionsFillEvery is how often a server looks whether days are left,
	// which another one may be adding.
	sessionsFillEvery = time.Minute

	sessionsFillNext = `SELECT added_from FROM audit_sessions_fill
		WHERE NOT done AND kept_from < NOW() - make_interval(secs => $1) FOR UPDATE SKIP LOCKED`
	sessionsFillNewest = `SELECT MAX(timestamp) FROM audit_logs WHERE timestamp < $1`
	sessionsFillDay    = `SELECT audit_sessions_add(s) FROM audit_sessions_of($1, $2) s`
	sessionsFillMark   = `UPDATE audit_sessions_fill SET added_from = $1`
	sessionsFillDone   = `UPDATE audit_sessions_fill SET done = TRUE`
	sessionsFillState  = `SELECT done FROM audit_sessions_fill`
	// sessionsExpired removes the sessions whose last call is past retention,
	// and wordsExpired what the ones removed were for.
	sessionsExpired = `DELETE FROM audit_sessions WHERE last_active_at < $1`
	wordsExpired    = `DELETE FROM audit_session_words w WHERE NOT EXISTS
		(SELECT 1 FROM audit_sessions s WHERE s.session_id = w.session_id AND s.user_id = w.user_id)`

	// wordsFillBatch is how many sessions' purposes are read from the audit log
	// in one statement.
	wordsFillBatch = 200
	// wordsFill adds the purposes of the newest sessions that have stated one
	// and have no row in audit_session_words, and answers how many it found
	// (#3764). One that the trigger or another server adds first stays as it is.
	wordsFill = `WITH missing AS (
		SELECT s.session_id, s.user_id FROM audit_sessions s
		 WHERE s.purpose <> '' AND NOT EXISTS
		       (SELECT 1 FROM audit_session_words w WHERE w.session_id = s.session_id AND w.user_id = s.user_id)
		 ORDER BY s.last_active_at DESC LIMIT $1),
	added AS (
		INSERT INTO audit_session_words (session_id, user_id, purposes)
		SELECT session_id, user_id, audit_session_said(session_id, user_id) FROM missing
		ON CONFLICT (session_id, user_id) DO NOTHING)
	SELECT COUNT(*) FROM missing`
)

// SessionsFilled reports whether the calls from before the sessions were kept
// have all been added.
func (s *Store) SessionsFilled(ctx context.Context) (bool, error) {
	var done bool
	if err := s.db.QueryRowContext(ctx, sessionsFillState).Scan(&done); err != nil {
		return false, fmt.Errorf("reading how far the sessions are filled: %w", err)
	}
	return done, nil
}

// fillSessions adds the older calls, and what each session was for, until none
// are left.
func (s *Store) fillSessions(ctx context.Context) {
	bgloop.Run(ctx, bgloop.Loop{
		Name: bgloop.NameAuditSessionsFill, Every: sessionsFillEvery, Immediate: true,
		Body: func(ctx context.Context) error {
			err := errors.Join(s.fillSessionDays(ctx, sessionsFillWait), s.fillSessionWords(ctx))
			if err != nil && ctx.Err() == nil {
				slog.WarnContext(ctx, "audit: adding older sessions", slogKeyError, logsan.SanitizeForLog(err.Error()))
			}
			if err != nil {
				return fmt.Errorf("adding older sessions: %w", err)
			}
			if done, err := s.SessionsFilled(ctx); err == nil && done {
				return bgloop.ErrStop
			}
			return nil
		},
	})
}

// fillSessionWords adds what the sessions were for that a release before
// audit_session_words kept, a batch at a time from the newest.
func (s *Store) fillSessionWords(ctx context.Context) error {
	for {
		var found int
		if err := s.db.QueryRowContext(ctx, wordsFill, wordsFillBatch).Scan(&found); err != nil {
			return fmt.Errorf("adding what older sessions were for: %w", err)
		}
		if found < wordsFillBatch {
			return nil
		}
	}
}

// fillSessionDays adds day after day until none is left, or another server is
// at it.
func (s *Store) fillSessionDays(ctx context.Context, wait time.Duration) error {
	for {
		more, err := s.fillSessionDay(ctx, wait)
		if err != nil || !more {
			return err
		}
	}
}

// fillSessionDay adds the newest day not yet added. The day and the mark of
// how far it came are one transaction, so no call is counted twice.
func (s *Store) fillSessionDay(ctx context.Context, wait time.Duration) (more bool, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("adding a day of sessions: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var to time.Time
	err = tx.QueryRowContext(ctx, sessionsFillNext, wait.Seconds()).Scan(&to)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("reading which day of sessions is next: %w", err)
	}
	var newest sql.NullTime
	if err := tx.QueryRowContext(ctx, sessionsFillNewest, to).Scan(&newest); err != nil {
		return false, fmt.Errorf("finding the next day of sessions: %w", err)
	}
	if newest.Valid {
		from := newest.Time.AddDate(0, 0, -1)
		if _, err := tx.ExecContext(ctx, sessionsFillDay, from, to); err != nil {
			return false, fmt.Errorf("adding a day of sessions: %w", err)
		}
		_, err = tx.ExecContext(ctx, sessionsFillMark, from)
	} else {
		_, err = tx.ExecContext(ctx, sessionsFillDone)
	}
	if err != nil {
		return false, fmt.Errorf("marking a day of sessions: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("adding a day of sessions: %w", err)
	}
	return newest.Valid, nil
}
