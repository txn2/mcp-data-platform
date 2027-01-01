package assettags

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// maxSources is the most tags one change names.
const maxSources = 500

// Retag is one change of tags: every asset carrying any spelling of a source
// tag, or a spelling of the target other than the target itself, carries the
// target instead, once. With Remove the sources are taken off and nothing
// takes their place.
type Retag struct {
	Sources []string
	Target  string
	Remove  bool
	// By is the administrator making the change.
	By string
}

// Normalize trims the request and checks it: a target that is a valid tag,
// and at least one source.
func (r Retag) Normalize() (Retag, error) {
	r.Target = strings.TrimSpace(r.Target)
	if r.Target == "" && !r.Remove {
		return r, errors.New("the new tag is required")
	}
	if len([]rune(r.Target)) > MaxTagLength {
		return r, fmt.Errorf("a tag is at most %d characters", MaxTagLength)
	}
	sources := make([]string, 0, len(r.Sources))
	for _, src := range r.Sources {
		if src = strings.TrimSpace(src); src != "" {
			sources = append(sources, src)
		}
	}
	if len(sources) == 0 {
		return r, errors.New("name the tag to change")
	}
	if len(sources) > maxSources {
		return r, fmt.Errorf("name at most %d tags", maxSources)
	}
	r.Sources = sources
	return r, nil
}

// matchSet is every lowercased spelling the retag rewrites: the sources and
// the target's other spellings.
func (r Retag) matchSet() []string {
	set := []string{}
	for _, tag := range append([]string{r.Target}, r.Sources...) {
		if l := strings.ToLower(tag); l != "" && !slices.Contains(set, l) {
			set = append(set, l)
		}
	}
	return set
}

// retagSQL rewrites each affected asset's tags in place, keeping their order
// and carrying the target once, or no longer carrying the sources when the
// target is empty. Deleted assets are rewritten too, so a restored asset does
// not bring a changed tag back. The embedding is dropped because the indexed
// text (name, description, tags) changed; the reconciler embeds it again off
// the request path. It answers what each asset had and has.
const retagSQL = `WITH was AS (
	SELECT id, tags FROM portal_assets
	WHERE EXISTS (
		SELECT 1 FROM jsonb_array_elements_text(` + listquery.TagsList + `) AS x(v) WHERE LOWER(x.v) = ANY($1) AND x.v <> $2)
	ORDER BY id FOR UPDATE
), done AS (
	UPDATE portal_assets SET tags = (
		SELECT COALESCE(jsonb_agg(d.v ORDER BY d.ord), '[]'::jsonb) FROM (
			SELECT r.v, MIN(r.ord) AS ord FROM (
				SELECT CASE WHEN LOWER(e.v) = ANY($1) THEN $2 ELSE e.v END AS v, e.ord
				FROM jsonb_array_elements_text(was.tags) WITH ORDINALITY AS e(v, ord)
			) r WHERE r.v <> '' GROUP BY r.v
		) d
	), embedding = NULL, embedding_model = '', embedding_text_hash = NULL, updated_at = $3, updated_by = $4
	FROM was WHERE was.id = portal_assets.id
	RETURNING portal_assets.id, was.tags AS before, portal_assets.tags AS after
) SELECT COUNT(*), COALESCE(json_agg(json_build_object('id', id, 'before', before, 'after', after)), '[]') FROM done`

// togetherSQL counts the live assets that have one of several tags.
const togetherSQL = `SELECT COUNT(*) FROM portal_assets WHERE deleted_at IS NULL
	AND EXISTS (SELECT 1 FROM jsonb_array_elements_text(` + listquery.TagsList + `) AS x(v) WHERE LOWER(x.v) = ANY($1))`

// allSQL reads each tag in its spellings, with how many live assets have it.
const allSQL = `WITH e AS (SELECT DISTINCT a.id, t.v FROM portal_assets a
		CROSS JOIN LATERAL jsonb_array_elements_text(` + listquery.TagsList + `) AS t(v)
		WHERE a.deleted_at IS NULL AND t.v <> ''),
	s AS (SELECT LOWER(v) AS k, v, COUNT(*) AS n FROM e GROUP BY LOWER(v), v),
	c AS (SELECT LOWER(v) AS k, COUNT(DISTINCT id) AS n FROM e GROUP BY LOWER(v))
	SELECT c.n, array_agg(s.v ORDER BY s.n DESC, s.v), array_agg(s.n ORDER BY s.n DESC, s.v) FROM s JOIN c USING (k) GROUP BY c.k, c.n`

const undoKind = "assettags.change"

// WithUndo keeps how each change is taken back in steps, by who passes door.
func (s *Store) WithUndo(steps *undo.Steps, door undo.Door) *Store {
	s.steps = steps
	steps.Register(undoKind, door, undo.TheirOwn, s.restore)
	return s
}

// Apply runs one change and answers how many assets it changed.
func (s *Store) Apply(ctx context.Context, r Retag, now time.Time) (RetagResult, error) {
	r, err := r.Normalize()
	if err != nil {
		return RetagResult{}, err
	}
	out := RetagResult{Tag: r.Target}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, fmt.Errorf("beginning a change of tags: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var changed []byte
	if err := tx.QueryRowContext(ctx, retagSQL, pq.Array(r.matchSet()), r.Target, now, strings.ToLower(r.By)).Scan(&out.Moved, &changed); err != nil {
		return out, fmt.Errorf("rewriting tags: %w", err)
	}
	if s.steps != nil && out.Moved > 0 {
		step := undo.Step{Kind: undoKind, Subject: r.Sources[0], By: r.By, Before: json.RawMessage(changed)}
		if out.Undo, err = s.steps.Keep(ctx, tx, step); err != nil {
			return out, fmt.Errorf("keeping the tags as they were: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return out, fmt.Errorf("saving a change of tags: %w", err)
	}
	return out, nil
}

// restore gives each asset the tags it had, in their spelling, except one
// whose tags changed since.
func (s *Store) restore(ctx context.Context, by, _ string, before json.RawMessage) error {
	res, err := s.db.ExecContext(ctx, `UPDATE portal_assets SET tags = b.before, embedding = NULL, embedding_model = '', embedding_text_hash = NULL,
			updated_at = NOW(), updated_by = $2
		FROM jsonb_to_recordset($1::jsonb) AS b(id text, before jsonb, after jsonb)
		WHERE portal_assets.id = b.id AND portal_assets.tags = b.after`, []byte(before), by)
	if err != nil {
		return fmt.Errorf("giving assets their tags back: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return undo.ErrChanged
	}
	return nil
}

// Together counts the live assets that carry any of the tags, in any spelling.
func (s *Store) Together(ctx context.Context, tags []string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, togetherSQL, pq.Array(Retag{Sources: tags}.matchSet())).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("counting the assets of several tags: %w", err)
	}
	return n, nil
}

// All reads every tag on a live asset.
func (s *Store) All(ctx context.Context) ([]Tag, error) {
	rows, err := s.db.QueryContext(ctx, allSQL)
	if err != nil {
		return nil, fmt.Errorf("reading every tag: %w", err)
	}
	defer func() { _ = rows.Close() }()
	return scanAll(rows)
}

func scanAll(rows *sql.Rows) ([]Tag, error) {
	out := []Tag{}
	for rows.Next() {
		var t Tag
		var spellings pq.StringArray
		var counts pq.Int64Array
		if err := rows.Scan(&t.Count, &spellings, &counts); err != nil {
			return nil, fmt.Errorf("reading a tag: %w", err)
		}
		t.Spellings = spellingsOf(spellings, counts)
		t.Tag = t.Spellings[0].Tag
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading every tag: %w", err)
	}
	return out, nil
}
