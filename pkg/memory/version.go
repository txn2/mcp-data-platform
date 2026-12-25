package memory

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	sq "github.com/Masterminds/squirrel"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/sharedtx"
)

// What a review writes beside a record.
const (
	metaReviewedBy   = "reviewed_by"
	metaReviewedAt   = "reviewed_at"
	metaReviewNotes  = "review_notes"
	metaSupersededBy = "superseded_by"
)

// said reads a text that the platform keeps with a record.
func (r *Record) said(key string) string {
	s, _ := r.Metadata[key].(string)
	return s
}

// ReviewStatus is where the review of an insight stands: what the review
// wrote, else what an older release wrote, else what the state of the row
// implies.
func (r *Record) ReviewStatus() string {
	if s := r.said(MetaKeyInsightStatus); s != "" {
		return s
	}
	if s := r.said(MetaKeyLegacyStatus); s != "" {
		return s
	}
	switch r.Status {
	case StatusArchived:
		return insightStatusRejected
	case StatusSuperseded:
		return InsightStatusSuperseded
	default:
		return InsightStatusPending
	}
}

// Version changes with everything a person changes, and with a decision. What
// the platform notes by itself, such as a look at the tables, does not count.
func (r *Record) Version() string { return r.VersionOf(TextSum(r.Content)) }

// TextSum is what a version keeps of a text.
func TextSum(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// TextSumSQL is TextSum of a column, for a list that does not read the texts.
func TextSumSQL(column string) string {
	return "encode(sha256(convert_to(" + column + ", 'UTF8')), 'hex')"
}

// VersionOf is the version of a record whose text has this sum.
func (r *Record) VersionOf(textSum string) string {
	put := ""
	if r.Status == StatusArchived || r.Status == StatusSuperseded {
		put = r.Status
	}
	sink := r.SinkClass
	if sink == "" {
		sink = DeriveSinkClass(r.Dimension, len(r.EntityURNs) > 0)
	}
	h := sha256.New()
	_ = json.NewEncoder(h).Encode([]any{ // a hash takes every write
		textSum, r.Dimension, sink, r.Category, r.EntityURNs, r.ReviewStatus(), put, r.said(metaReviewedAt), r.said(metaReviewNotes), r.said(metaSupersededBy), r.Metadata[MetaKeySuggestedActions],
	})
	return hex.EncodeToString(h.Sum(nil)[:8])
}

// LastChange is who changed a record last, and when: the reviewer when a
// decision was the last change of it.
func (r *Record) LastChange() (by string, at time.Time) {
	if reviewed, err := time.Parse(time.RFC3339Nano, r.said(metaReviewedAt)); err == nil && !r.UpdatedAt.After(reviewed.Add(time.Second)) {
		return r.said(metaReviewedBy), reviewed
	}
	return r.CreatedBy, r.UpdatedAt
}

// WithVersion is ctx for a decision made on this version of a record.
func WithVersion(ctx context.Context, version string) context.Context {
	return basedon.With(ctx, version)
}

// CheckVersion refuses a decision when ctx says it was made on another version
// than the current one, which by made at that time. It refuses nothing when ctx
// says none.
func CheckVersion(ctx context.Context, current, by string, at time.Time) error {
	return basedon.Check(ctx, current, by, at)
}

// refuseMoved locks the row that is about to be written, and refuses the write
// when it is not the version ctx says it began from.
func refuseMoved(ctx context.Context, tx *sharedtx.Tx, id string) error {
	query, args, err := psq.Select(recordColumns()...).From(tableName).Where(sq.Eq{"id": id}).Suffix("FOR UPDATE").ToSql()
	if err != nil {
		return fmt.Errorf("building the version query: %w", err)
	}
	r, err := scanRecord(tx.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return notFoundErr(id)
	}
	if err != nil {
		return fmt.Errorf("reading the version: %w", err)
	}
	by, at := r.LastChange()
	return basedon.Check(ctx, r.Version(), by, at)
}
