package callrecord

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/lib/pq"
)

// The portal's list of calls (#3313) filters, sorts and counts by what became
// of a call, over the whole catalog. It reads the rules every other read of
// the catalog uses, written over joins: a statement that takes nothing from a
// join leaves the join out, so counting by connection costs a count.

// What a reviewer did with a call, or could.
const (
	// ReviewWaiting is a call something was made from that nobody decided on.
	ReviewWaiting = "waiting"
	// ReviewPublished is a call listed in the catalog.
	ReviewPublished = "published"
	// ReviewDeclined is a call somebody declined.
	ReviewDeclined = "declined"
	// ReviewNever is a GraphQL call: the catalog has no place to list one.
	ReviewNever = "never"
	// ReviewNotYet is a call nothing was made from.
	ReviewNotYet = ""
)

// spelled is a rule with the reference prefix written into it.
func spelled(rule string) string {
	return strings.ReplaceAll(rule, "?", "'"+callReferencePrefix()+"'")
}

var (
	// ListFrom are the tables of the list, the call as r. The person is part of
	// the pass that finds replaced calls so that a list of one person's calls
	// reads only theirs.
	ListFrom = "call_records r LEFT JOIN (" + usedSet + ") used ON used.event_id = r.event_id" + fmt.Sprintf(`
	LEFT JOIN (SELECT p.user_id, p.id, bool_or(p.later) AS later FROM (
		SELECT w.user_id, w.id, bool_or(w.success) OVER (
			PARTITION BY w.user_id, w.session_id, w.kind, w.connection, w.targets::text COLLATE "C"
			ORDER BY w.created_at DESC, w.event_id DESC
			ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING) AS later
		FROM call_records w
		WHERE w.session_id <> '' AND jsonb_array_length(w.targets) > 0 AND %s) p
		GROUP BY p.user_id, p.id) sup ON sup.id = r.id AND sup.user_id = r.user_id
	LEFT JOIN (SELECT call_record_id, COUNT(*) AS n FROM call_record_reuse GROUP BY call_record_id) reuse
		ON reuse.call_record_id = r.id`, readShapedExpr("w"))

	// ListOutcome is the outcome of the call.
	ListOutcome = fmt.Sprintf("CASE WHEN NOT r.success THEN '%s' WHEN %s THEN '%s' WHEN %s THEN '%s' ELSE '%s' END",
		OutcomeFailed, isUsed, OutcomeSatisfied, supersededAtOnce, OutcomeSuperseded, OutcomeRan)

	// ListReview is what a reviewer did with it, or could.
	ListReview = fmt.Sprintf("CASE WHEN r.promoted_urn <> '' THEN '%s' WHEN r.rejected_at IS NOT NULL THEN '%s' WHEN r.kind = '%s' THEN '%s' WHEN r.success AND %s THEN '%s' ELSE '' END",
		ReviewPublished, ReviewDeclined, KindGraphQL, ReviewNever, isUsed, ReviewWaiting)
)

// usedSet is every call something was made from: satisfiedByCase stated as the
// set of the calls it finds rather than asked of one, for a list that decides
// every call at once. The rule opens the assets that name a call once for each
// call, a second of every number beside the list on a catalog of 20,000 calls;
// this opens each asset once. A capture that says it is explicit names every
// call in it, and any other the ones it marks as cited (namedSourceExpr).
// TestListOutcome_DecidesAsTheRuleDoes_RealDB holds the two together.
var usedSet = spelled(memorySources) + `
	UNION
	SELECT ids.v FROM ` + captures + `
	CROSS JOIN LATERAL jsonb_array_elements_text(
		CASE WHEN jsonb_typeof(cap->'event_ids') = 'array' THEN cap->'event_ids' ELSE '[]'::jsonb END) ids(v)
	WHERE a.deleted_at IS NULL AND (cap->>'explicit')::boolean IS TRUE
	UNION
	SELECT c->>'event_id' FROM ` + captures + `
	CROSS JOIN LATERAL jsonb_array_elements(
		CASE WHEN jsonb_typeof(cap->'calls') = 'array' THEN cap->'calls' ELSE '[]'::jsonb END) c
	WHERE a.deleted_at IS NULL AND (c->>'cited')::boolean IS TRUE
	  AND cap->'event_ids' @> to_jsonb(c->>'event_id')`

// isUsed is the rule's answer for the joined call.
const isUsed = "used.event_id IS NOT NULL"

// ListReuse is how many later sessions used the call again.
const ListReuse = "COALESCE(reuse.n, 0)"

// Review is what a reviewer did with the record, or could.
func (r Record) Review() string {
	switch {
	case r.PromotedURN != "":
		return ReviewPublished
	case r.RejectedAt != nil:
		return ReviewDeclined
	case r.Kind == KindGraphQL:
		return ReviewNever
	case r.Outcome == OutcomeSatisfied:
		return ReviewWaiting
	}
	return ReviewNotYet
}

// ByIDs reads records in the order of ids.
func (s *PostgresStore) ByIDs(ctx context.Context, ids []string) ([]Record, error) {
	if len(ids) == 0 {
		return []Record{}, nil
	}
	query, args, err := psq.Select("o.*").
		FromSelect(outcomeOver(derived(Filter{}).Where("r.id = ANY(?::uuid[])", pq.Array(ids))), "o").
		OrderByClause("array_position(?::uuid[], o.id)", pq.Array(ids)).ToSql()
	if err != nil {
		return nil, fmt.Errorf("building call record query: %w", err)
	}
	out := make([]Record, 0, len(ids))
	err = s.withoutJIT(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("querying call records: %w", err)
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			rec, err := scanRecord(rows)
			if err != nil {
				return err
			}
			out = append(out, rec)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("reading call records: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// DecidedError refuses a decision on a call somebody else decided first.
type DecidedError struct {
	// Review is what it is now: published or declined.
	Review string
	By     string
	At     time.Time
}

// Error implements error.
func (e *DecidedError) Error() string {
	return "nothing was changed: somebody already " + e.Review + " this call"
}

// Is makes it one of the reasons a record cannot be promoted.
func (*DecidedError) Is(target error) bool { return target == ErrNotPromotable }

// decided is who published or declined the record, nil for one nobody did.
func (r Record) decided() *DecidedError {
	switch {
	case r.PromotedURN != "":
		return decidedBy(ReviewPublished, r.PromotedBy, r.PromotedAt)
	case r.RejectedAt != nil:
		return decidedBy(ReviewDeclined, r.RejectedBy, r.RejectedAt)
	}
	return nil
}

func decidedBy(review, by string, at *time.Time) *DecidedError {
	e := &DecidedError{Review: review, By: by}
	if at != nil {
		e.At = *at
	}
	return e
}

// Locked runs fn while nobody else decides on the same record, in any replica.
// Decisions on one replica wait for each other without a connection, so that
// any number of them leaves the pool to the one that is being made.
func (s *PostgresStore) Locked(ctx context.Context, id string, fn func() error) error {
	select {
	case s.deciding <- struct{}{}:
		defer func() { <-s.deciding }()
	case <-ctx.Done():
		return fmt.Errorf("waiting to decide on a call record: %w", ctx.Err())
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("locking a call record: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext('call_record'), hashtext($1))`, id); err != nil {
		return fmt.Errorf("locking a call record: %w", err)
	}
	return fn()
}

// Reopen forgets the decision on a record: it waits for review again.
func (s *PostgresStore) Reopen(ctx context.Context, id string) error {
	return s.exec(ctx, `
		UPDATE call_records
		SET promoted_urn = '', promoted_by = '', promoted_at = NULL,
		    rejected_at = NULL, rejected_by = '', rejection_note = '', updated_at = NOW()
		WHERE id = $1`, "reopening call record", id)
}
