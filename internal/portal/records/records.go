// Package records reads and changes the rows that hold both memories and
// insights (#3338, #3339, #3341). An insight is a memory that waits for a
// review or had one, so the pages of both read a row the same way and take a
// change back the same way.
package records

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/internal/sentence"
	"github.com/txn2/mcp-data-platform/internal/sharedtx"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/memory"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// Column is a column that a record is about, and why it matters.
type Column struct {
	URN       string `json:"urn" example:"mcp:dataset:(trino,warehouse,hive.sales.orders)"`
	Column    string `json:"column" example:"amount"`
	Relevance string `json:"relevance" example:"the price before tax"`
}

// Record is one row.
type Record struct {
	ID          string         `json:"id"`
	By          string         `json:"by"`
	Persona     string         `json:"persona"`
	CreatedAt   time.Time      `json:"created_at"`
	UpdatedAt   time.Time      `json:"updated_at"`
	Text        string         `json:"text"`
	Dimension   string         `json:"dimension"`
	Sink        string         `json:"sink"`
	Category    string         `json:"category"`
	Confidence  string         `json:"confidence"`
	References  []string       `json:"references"`
	Columns     []Column       `json:"columns"`
	Meta        map[string]any `json:"meta"`
	Status      string         `json:"status"`
	StaleReason string         `json:"stale_reason"`
	StaleAt     *time.Time     `json:"stale_at"`
	Verified    *time.Time     `json:"verified"`
	// ByName and ReviewerName are the names shown, for the order of a list.
	ByName       string `json:"-"`
	ReviewerName string `json:"-"`
	// textSum is set when only the beginning of the text was read.
	textSum string
}

// Said reads a text that the platform keeps with a record.
func (r *Record) Said(key string) string {
	s, _ := r.Meta[key].(string)
	return s
}

// When reads a time that the platform keeps with a record, nil for none.
func (r *Record) When(key string) *time.Time {
	t, err := time.Parse(time.RFC3339Nano, r.Said(key))
	if err != nil {
		return nil
	}
	return &t
}

// Name is the first sentence, which stands for a title.
func (r *Record) Name() string {
	name, _ := sentence.First(r.Text)
	return name
}

// Insight reports whether the record is one that is reviewed.
func (r *Record) Insight() bool { return r.Dimension == memory.DimensionKnowledge }

// kept is the row as the memory store reads it.
func (r *Record) kept() *memory.Record {
	return &memory.Record{
		CreatedBy: r.By, Persona: r.Persona, UpdatedAt: r.UpdatedAt, Dimension: r.Dimension, SinkClass: r.Sink, Content: r.Text,
		Category: r.Category, EntityURNs: r.References, Metadata: r.Meta, Status: r.Status,
	}
}

// ReviewStatus is where the review of an insight stands.
func (r *Record) ReviewStatus() string { return r.kept().ReviewStatus() }

// Version changes with everything a person changes, and with a decision.
func (r *Record) Version() string {
	if r.textSum != "" {
		return r.kept().VersionOf(r.textSum)
	}
	return r.kept().Version()
}

// Audience is who can read the record.
func (r *Record) Audience() memory.Audience { return memory.AudienceOf(r.kept()) }

// WrittenBy reports whether the record is of the person at an address, however
// it is written (#3617).
func (r *Record) WrittenBy(email string) bool { return user.SameAddress(r.By, email) }

// Readable reports whether who can read the record.
func (r *Record) Readable(who memory.Reader) bool { return who.CanRead(r.kept()) }

// LastChange is who changed the record last, and when.
func (r *Record) LastChange() (by string, at time.Time) { return r.kept().LastChange() }

// AdminChange is who changed the record last as an administrator, and when, and
// whether one did.
func (r *Record) AdminChange() (by string, at time.Time, ok bool) { return r.kept().AdminChange() }

// TakenBack reports that whoever found an insight took it back. A decline puts
// the row away too, and says so.
func (r *Record) TakenBack() bool { return memory.Withdrawn(r.kept()) }

// ReplacedBy is the reference of what replaced the record, empty for none. A
// newer note that took its place by itself is kept by its id alone.
func (r *Record) ReplacedBy() string {
	by := r.Said("superseded_by")
	if by == "" || strings.HasPrefix(by, refscheme.Prefix) {
		return by
	}
	return refscheme.Insight + by
}

// Table is a table a record is about.
type Table struct {
	Reference string `json:"reference" example:"mcp:dataset:(trino,warehouse,hive.sales.orders)"`
	Name      string `json:"name" example:"orders"`
}

// Tables are the tables a record is about.
func (r *Record) Tables() []Table {
	out := []Table{}
	for _, ref := range r.References {
		if parsed, err := catalog.ParseRef(ref); err == nil && parsed.Kind == catalog.KindDataset && len(parsed.Path) > 0 {
			out = append(out, Table{Reference: ref, Name: parsed.Path[len(parsed.Path)-1]})
		}
	}
	return out
}

// columnID is the id of the record m.
const columnID = "m.id"

// beginning is how much of a text is read for a list, which shows its first
// sentence.
const beginning = "left(m.content, 700)"

// Read reads the rows that match, whole or only the beginning of each text.
func Read(ctx context.Context, db sharedtx.DB, which sq.Sqlizer, whole, lock bool) ([]*Record, error) {
	text, textSum := beginning, memory.TextSumSQL("m.content")
	if whole {
		text, textSum = "m.content", "''"
	}
	q := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).
		Select(columnID, "m.created_by", "m.persona", "m.created_at", "m.updated_at", text, "m.dimension",
			"COALESCE(m.sink_class, '')", "m.category", "m.confidence", "m.entity_urns", "m.related_columns", "m.metadata",
			"m.status", "COALESCE(m.stale_reason, '')", "m.stale_at", "m.last_verified", textSum,
			listquery.NameOf("m.created_by"), listquery.NameOf("COALESCE(m.metadata->>'reviewed_by', '')")).
		From("memory_records m").Where(which)
	if lock {
		q = q.OrderBy(columnID).Suffix("FOR UPDATE OF m")
	}
	query, args, err := q.ToSql()
	if err != nil {
		return nil, fmt.Errorf("asking for records: %w", err)
	}
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("reading records: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []*Record
	for rows.Next() {
		r, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading records: %w", err)
	}
	return out, nil
}

func scan(rows *sql.Rows) (*Record, error) {
	r := &Record{}
	var refs, columns, meta []byte
	if err := rows.Scan(&r.ID, &r.By, &r.Persona, &r.CreatedAt, &r.UpdatedAt, &r.Text, &r.Dimension, &r.Sink, &r.Category, &r.Confidence,
		&refs, &columns, &meta, &r.Status, &r.StaleReason, &r.StaleAt, &r.Verified, &r.textSum, &r.ByName, &r.ReviewerName); err != nil {
		return nil, fmt.Errorf("reading a record: %w", err)
	}
	for _, part := range []struct {
		raw  []byte
		into any
	}{{refs, &r.References}, {columns, &r.Columns}, {meta, &r.Meta}} {
		if err := json.Unmarshal(part.raw, part.into); err != nil {
			return nil, fmt.Errorf("reading a record: %w", err)
		}
	}
	if r.Sink == "" {
		r.Sink = memory.DeriveSinkClass(r.Dimension, len(r.References) > 0)
	}
	if r.Meta == nil {
		r.Meta = map[string]any{}
	}
	return r, nil
}

// One reads one row whole, nil when there is none.
func One(ctx context.Context, db sharedtx.DB, id string) (*Record, error) {
	found, err := Read(ctx, db, sq.Eq{columnID: id}, true, false)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return found[0], nil
}

// Save writes a row back. A text that is another one loses what the search by
// meaning kept of it, which the index writes again.
func Save(ctx context.Context, db sharedtx.DB, r *Record) error {
	refs, columns := r.References, r.Columns
	if refs == nil {
		refs = []string{}
	}
	if columns == nil {
		columns = []Column{}
	}
	var fields [3][]byte
	for i, v := range []any{refs, columns, r.Meta} {
		raw, err := json.Marshal(v)
		if err != nil {
			return fmt.Errorf("writing a record: %w", err)
		}
		fields[i] = raw
	}
	_, err := db.ExecContext(ctx, `UPDATE memory_records SET
		embedding = CASE WHEN content = $2 THEN embedding END,
		embedding_model = CASE WHEN content = $2 THEN embedding_model ELSE '' END,
		embedding_text_hash = CASE WHEN content = $2 THEN embedding_text_hash END,
		content = $2, dimension = $3, sink_class = $4, category = $5, entity_urns = $6, related_columns = $7, metadata = $8,
		status = $9, stale_reason = NULLIF($10, ''), stale_at = $11, last_verified = $12, updated_at = $13 WHERE id = $1`,
		r.ID, r.Text, r.Dimension, r.Sink, r.Category, fields[0], fields[1], fields[2], r.Status, r.StaleReason, r.StaleAt, r.Verified, r.UpdatedAt)
	if err != nil {
		return fmt.Errorf("writing a record: %w", err)
	}
	return nil
}

// Remove deletes a row for good, and what is kept to take a change of it back.
func Remove(ctx context.Context, db sharedtx.DB, id string) error {
	holds, err := json.Marshal([]map[string]any{{"was": map[string]string{"id": id}}})
	if err != nil {
		return fmt.Errorf("deleting a record: %w", err)
	}
	if _, err := db.ExecContext(ctx, `WITH gone AS (DELETE FROM memory_records WHERE id = $1)
		DELETE FROM undo_steps WHERE kind = ANY($2) AND before @> $3::jsonb`, id, pq.Array(kinds), holds); err != nil {
		return fmt.Errorf("deleting a record: %w", err)
	}
	return nil
}

// TablesOf are those of refs that the catalog has or had, with when each was
// deleted.
func TablesOf(ctx context.Context, db sharedtx.DB, refs []string) (map[string]*time.Time, error) {
	out := map[string]*time.Time{}
	rows, err := db.QueryContext(ctx, `SELECT reference, removed_at FROM catalog_entities WHERE reference = ANY($1) AND kind = 'dataset'`, pq.Array(refs))
	if err != nil {
		return nil, fmt.Errorf("looking for tables: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var ref string
		var removed *time.Time
		if err := rows.Scan(&ref, &removed); err != nil {
			return nil, fmt.Errorf("looking for tables: %w", err)
		}
		out[ref] = removed
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("looking for tables: %w", err)
	}
	return out, nil
}

// Trimmed is a text as it is stored.
func Trimmed(text string) string { return strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n")) }

// Distinct are the ids of a request, each once and none empty.
func Distinct(ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// InsightID is the id in a reference to an insight, and whether it is one.
func InsightID(ref string) (string, bool) { return strings.CutPrefix(ref, refscheme.Insight) }
