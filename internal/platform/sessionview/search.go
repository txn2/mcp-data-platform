package sessionview

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/nojit"
)

// A session is found by what its caller said they were doing. The purposes the
// calls stated (#1317) are the only words a session has of its own; the names
// of the assets it saved are the words it left behind. Together they are the
// document a session is ranked against, so "what did I do about churn last
// week" reaches the session rather than only the individual calls inside it.
//
// The match is lexical. The words are kept beside the session, one row for each
// (audit_session_words, migration 000450), as its times and its counts are
// (audit_sessions), so a search reads none of the calls: reading those of every
// session that matched outlasted the search's time on a large audit log (#3764).
// The assets are found by the index of their own search (migration 000063).

// SearchQuery is one search over the caller's own sessions.
type SearchQuery struct {
	// Text is the natural-language query, matched against the purposes the
	// session's calls stated and the names of the assets it saved.
	Text string
	// UserID scopes the search to the sessions that caller ran. A search with
	// no caller returns nothing rather than everyone's sessions.
	UserID string
	Limit  int
}

// Match is one session found by relevance: enough of it to rank and to render
// a result, without loading the timeline a fetch would.
//
// It is deliberately not a Summary. A summary states who ran the session, under
// which persona, and which tools and connections it touched; a match knows none
// of that, and returning a Summary with those fields blank would say the
// session had no caller rather than that the search did not read one.
type Match struct {
	SessionID    string
	Kind         Kind
	StartedAt    time.Time
	LastActiveAt time.Time
	CallCount    int
	FailureCount int
	// Purposes are the distinct reasons the session's calls stated. Empty on a
	// session whose calls were all ungated, which is then reachable only
	// through the names of what it produced.
	Purposes []string
	// AssetNames are the names of the assets the session saved, oldest first.
	AssetNames []string
	// Score is the lexical relevance of the session's document to the query.
	Score float64
}

// defaultSearchLimit bounds a search that states no limit.
const defaultSearchLimit = 10

// effectiveLimit returns the bounded page size for a search.
func (q SearchQuery) effectiveLimit() int {
	if q.Limit <= 0 || q.Limit > MaxPerPage {
		return defaultSearchLimit
	}
	return q.Limit
}

// searchQuery ranks the caller's sessions against one query.
//
// The caller's sessions are read by their user id, and one of them matches when
// its purposes do or when an asset it saved does. What that reads is one small
// row for each session the caller has, whatever number of calls they made. The
// purposes themselves are read only for the sessions returned.
//
// The caller is stated on the session, which is what makes one found through an
// asset safe: its id still has to be a session this caller made calls in. The
// scoping is the predicate itself, exactly as it is in Get and Timeline, so
// another caller's session is indistinguishable from one that never existed.
//
// Sessions rank by words alone, so a session matches when its purposes or
// assets hold any word of the query (#2838): the tsquery is
// ftsquery.AnyWord("$2"), spelled out here so the statement is one constant
// the statement gate can prepare; TestSearchQueryMatchesAnyWord holds the two
// together.
const searchQuery = `
WITH asked AS (
    SELECT replace(plainto_tsquery('english', $2)::text, ' & ', ' | ')::tsquery AS q
),
named AS (
    SELECT DISTINCT p.session_id
      FROM portal_assets p, asked
     WHERE p.owner_id = $1
       AND p.session_id <> ''
       AND p.deleted_at IS NULL
       AND p.search_fts @@ asked.q
),
found AS (
    SELECT s.session_id, s.started_at, s.last_active_at, s.call_count, s.failure_count, w.purposes, w.words
      FROM audit_sessions s
      CROSS JOIN asked
      LEFT JOIN audit_session_words w ON w.session_id = s.session_id AND w.user_id = s.user_id
     WHERE s.user_id = $1
       AND (w.words @@ asked.q OR s.session_id IN (SELECT session_id FROM named))
),
produced AS (
    SELECT p.session_id,
           array_agg(COALESCE(p.name, '') ORDER BY p.created_at) AS asset_names
      FROM portal_assets p
      JOIN found f ON f.session_id = p.session_id
     WHERE p.deleted_at IS NULL
     GROUP BY p.session_id
)
SELECT f.session_id, f.started_at, f.last_active_at, f.call_count, f.failure_count,
       COALESCE(f.purposes, '{}'::text[]) AS purposes,
       COALESCE(pr.asset_names, '{}'::text[]) AS asset_names,
       ts_rank_cd(
           COALESCE(f.words, ''::tsvector) ||
           to_tsvector('english', array_to_string(COALESCE(pr.asset_names, '{}'::text[]), ' ')),
           asked.q) AS score
  FROM found f
  CROSS JOIN asked
  LEFT JOIN produced pr ON pr.session_id = f.session_id
 ORDER BY score DESC, f.last_active_at DESC
 LIMIT $3`

// Search returns the caller's sessions ranked against the query text, most
// relevant first. It returns nothing for an empty caller or an empty query
// rather than falling back to an unscoped or unranked listing.
func (s *PostgresStore) Search(ctx context.Context, q SearchQuery) ([]Match, error) {
	if q.UserID == "" || strings.TrimSpace(q.Text) == "" {
		return nil, nil
	}
	limit := q.effectiveLimit()

	matches := make([]Match, 0, listCapacity(limit))
	err := nojit.Rows(ctx, s.db, func(rows *sql.Rows) error {
		m, err := scanMatch(rows)
		if err != nil {
			return err
		}
		matches = append(matches, m)
		return nil
	}, searchQuery, q.UserID, q.Text, limit)
	if err != nil {
		return nil, fmt.Errorf("searching sessions: %w", err)
	}
	return matches, nil
}

// scanMatch reads one ranked session.
func scanMatch(rows *sql.Rows) (Match, error) {
	var (
		m                    Match
		purposes, assetNames pq.StringArray
	)
	if err := rows.Scan(
		&m.SessionID, &m.StartedAt, &m.LastActiveAt, &m.CallCount, &m.FailureCount,
		&purposes, &assetNames, &m.Score,
	); err != nil {
		return m, fmt.Errorf("scanning session match: %w", err)
	}
	m.Kind = KindOf(m.SessionID)
	m.Purposes = []string(purposes)
	m.AssetNames = []string(assetNames)
	return m, nil
}
