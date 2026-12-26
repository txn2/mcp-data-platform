package memory

import (
	"errors"

	sq "github.com/Masterminds/squirrel"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// Who can read a record, beside administrators. Its author always can.
const (
	// AudienceAuthor is only who wrote it: it was forgotten or replaced.
	AudienceAuthor = "you"
	// AudienceAssistant is who wrote it, and the assistant of that person.
	AudienceAssistant = "assistant"
	// AudienceReviewers adds the people who review insights.
	AudienceReviewers = "reviewers"
	// AudienceEveryone is everybody: it was written into knowledge.
	AudienceEveryone = "everyone"
)

const (
	metaAppliedAt = "applied_at"
	// insightStatusRejected mirrors knowledgekit.StatusRejected.
	insightStatusRejected = "rejected"
)

// ErrNoAddress refuses a caller without an email address: a record belongs to
// an address, so there is none that is theirs.
var ErrNoAddress = errors.New("this needs an identity with an email address: a memory belongs to the address of who wrote it")

// Audience is who can read a record.
type Audience struct {
	Who string
	// Persona is set for a record about a table that is in use and does not
	// wait for a review: the assistants of people with this persona get it too
	// when a result of theirs names the table.
	Persona string
}

// AudienceOf is the one rule of who can read a record. The memory page shows
// it, Reader.CanRead applies it, and as SQL pushedTo is the part of it for a
// persona, and ReadableSQL the one for a member.
func AudienceOf(r *Record) Audience {
	out := Audience{Who: AudienceAssistant}
	switch {
	case r.Dimension == DimensionKnowledge && !Withdrawn(r):
		out.Who = AudienceReviewers
		if r.wasApplied() {
			out.Who = AudienceEveryone
		}
	case r.Status != StatusActive && r.Status != StatusStale:
		out.Who = AudienceAuthor
	}
	if r.Status == StatusActive && len(r.EntityURNs) > 0 && !r.waits() {
		out.Persona = r.Persona
	}
	return out
}

// wasApplied reports that an insight is in knowledge, or was until something
// else replaced it.
func (r *Record) wasApplied() bool {
	review := r.ReviewStatus()
	return review == InsightStatusApplied || review == InsightStatusSuperseded && r.said(metaAppliedAt) != ""
}

// waits reports that a review is still to come.
func (r *Record) waits() bool {
	return InsightStatusOf(*r) == InsightStatusPending || r.Dimension == DimensionKnowledge && r.ReviewStatus() == InsightStatusPending
}

// Withdrawn reports that the author forgot an insight. A decline archives the
// row too, and says so.
func Withdrawn(r *Record) bool {
	return r.Status == StatusArchived && InsightStatusOf(*r) != insightStatusRejected
}

// pushedTo is AudienceOf(r).Persona == persona for a record that is in use and
// about a table.
func pushedTo(persona string) sq.Sqlizer {
	return sq.And{
		sq.Eq{colPersona: persona},
		sq.Expr("COALESCE("+insightStatusExpr+", CASE WHEN "+colDimension+" = ? THEN ? ELSE '' END) <> ?",
			DimensionKnowledge, InsightStatusPending, InsightStatusPending),
	}
}

// ReadableSQL is Reader.CanRead of a member as SQL, for a statement that reads
// memory_records: their own, and what was written into knowledge. email is the
// expression of their address, such as a placeholder, never caller input.
func ReadableSQL(email string) string {
	const review = "COALESCE(" + insightStatusExpr + ", CASE " + colStatus + " WHEN '" + StatusSuperseded + "' THEN '" + InsightStatusSuperseded + "' ELSE '' END)"
	return "(LOWER(" + colCreatedBy + ") = LOWER(" + email + ") AND " + colCreatedBy + " <> '' OR " +
		colDimension + " = '" + DimensionKnowledge + "' AND " + colStatus + " <> '" + StatusArchived + "' AND (" +
		review + " = '" + InsightStatusApplied + "' OR " +
		review + " = '" + InsightStatusSuperseded + "' AND COALESCE(" + colMetadata + "->>'" + metaAppliedAt + "', '') <> ''))"
}

// Reader is a person who asks for records.
type Reader struct {
	Email string
	// Reviews is set for whoever reviews insights, and All for administrators.
	Reviews, All bool
}

// Wrote reports whether the record is the reader's own. Nobody without an
// address has one, and capitals in it make no other person (#3617).
func (who Reader) Wrote(r *Record) bool { return user.SameAddress(r.CreatedBy, who.Email) }

// CanRead reports whether the reader can ask for the record.
func (who Reader) CanRead(r *Record) bool {
	if who.All || who.Wrote(r) {
		return true
	}
	switch AudienceOf(r).Who {
	case AudienceEveryone:
		return true
	case AudienceReviewers:
		return who.Reviews
	}
	return false
}

// Listing narrows a list to the records that the reader is given: every one
// for an administrator, and their own for everybody else.
func (who Reader) Listing(f Filter) (Filter, error) {
	if who.All {
		return f, nil
	}
	return who.Own(f)
}

// Own narrows a list to the reader's own records.
func (who Reader) Own(f Filter) (Filter, error) {
	if who.Email == "" {
		return f, ErrNoAddress
	}
	f.CreatedBy = who.Email
	return f, nil
}
