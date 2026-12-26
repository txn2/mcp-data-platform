package callrecord

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/opsobs"
	"github.com/txn2/mcp-data-platform/internal/platform/callrecord/calltarget"
)

// ErrNotPromotable is returned when a record is not in a state a reviewer can
// act on: it never answered anything, or it has already been promoted or
// declined.
var ErrNotPromotable = errors.New("only a satisfied record that has not already been promoted or rejected can be promoted")

// ErrNoPromotionTarget is returned when the platform has nowhere to promote a
// record to: no platform catalog for a query, no endpoint identity for an API
// call. It is a configuration answer, not a validation failure, and the caller
// reports it as such rather than telling the reviewer they did something wrong.
var ErrNoPromotionTarget = errors.New("no promotion target is configured for this kind of record")

// ErrNotDescribed refuses a request the API catalog does not describe: there is
// no operation to show it on.
var ErrNotDescribed = errors.New("this call cannot be published because the request is not described in the API catalog")

// CuratedQueryWriter is the catalog write path a promoted query takes. It is
// the platform's curated-query write (pkg/toolkits/knowledge's
// CatalogQueryWriter satisfies it), narrowed to the one method promotion needs,
// so a promoted record and an apply_knowledge proposal reach the catalog the
// same way rather than through two write paths that could drift.
type CuratedQueryWriter interface {
	CreateCuratedQuery(ctx context.Context, datasetURNs []string, name, sql, description string) (string, error)
	// RemoveCuratedQuery takes the query off the datasets it is on.
	RemoveCuratedQuery(ctx context.Context, datasetURNs []string, name, sql string) error
	// HeldDatasets are the ones of the datasets the catalog has.
	HeldDatasets(ctx context.Context, datasetURNs []string) ([]string, error)
}

// ExampleWriter saves a promoted API call as an example on its endpoint, so the
// next agent reading that endpoint's schema sees a request that is known to
// have worked. It is the API catalog's counterpart to a dataset's curated
// query.
type ExampleWriter interface {
	SaveExample(ctx context.Context, ex Example) (string, error)
	// DeleteExample removes the example a record was promoted to.
	DeleteExample(ctx context.Context, callRecordID string) error
}

// Example is one endpoint invocation worth keeping.
type Example struct {
	Connection  string
	OperationID string
	Method      string
	Path        string
	Name        string
	Description string
	// CallRecordID is the record the example was promoted from, so the
	// endpoint can lead back to the call that produced it.
	CallRecordID string
	CreatedBy    string
	// Sent is what it sent, nil when that is not published; see callsent.
	Sent json.RawMessage
}

// Publishing is how a call is published.
type Publishing struct {
	// WithValues keeps what a request sent with its example, for everyone who
	// may use the API. Without it neither the values nor the path, which can
	// have some, is published. A query is published as it ran.
	WithValues bool `json:"with_values" example:"true"`
}

// Promoter turns a satisfied record into something the whole platform can see.
type Promoter struct {
	store    Store
	queries  CuratedQueryWriter
	examples ExampleWriter
	// Sent reads the path of a request and what it sent, for its example to
	// keep. Without it an example keeps neither.
	Sent func(ctx context.Context, rec Record) (path string, sent json.RawMessage, err error)
}

// NewPromoter builds the promotion path. Either writer may be nil: a
// deployment with no platform catalog cannot promote a query, and one with no example
// store cannot promote an API call, and each refuses only its own kind.
func NewPromoter(store Store, queries CuratedQueryWriter, examples ExampleWriter) *Promoter {
	return &Promoter{store: store, queries: queries, examples: examples}
}

// Promote publishes one record and records what it became.
//
// The scope is the caller's: an owner promotes their own record from the
// portal, and a reviewer promotes any record from the operator surface. Both
// reach the same code, so what promotion means does not depend on which page it
// was started from.
func (p *Promoter) Promote(ctx context.Context, scope Scope, actor string, how Publishing) (*Record, error) {
	ctx, op := opsobs.Start(ctx, opsobs.OpCallPromote)
	rec, err := p.promoteRecord(ctx, scope, actor, how)
	op.End(ctx, err)
	return rec, err
}

// promoteRecord is the promotion Promote counts.
func (p *Promoter) promoteRecord(ctx context.Context, scope Scope, actor string, how Publishing) (*Record, error) {
	return p.decide(ctx, scope, func(rec *Record) error {
		if err := undecided(rec); err != nil {
			return err
		}
		urn, err := p.publish(ctx, *rec, actor, how)
		if err != nil {
			return err
		}
		if err := p.store.Promote(ctx, rec.ID, Promotion{URN: urn, Actor: actor}); err != nil {
			return fmt.Errorf("recording the promotion: %w", err)
		}
		return nil
	})
}

// decide reads the record with nobody else deciding on it, applies the
// decision, and answers the record as it stands after.
func (p *Promoter) decide(ctx context.Context, scope Scope, apply func(*Record) error) (*Record, error) {
	rec, err := p.reread(ctx, scope)
	if err != nil {
		return nil, err
	}
	err = p.store.Locked(ctx, rec.ID, func() error {
		if rec, err = p.reread(ctx, scope); err != nil {
			return err
		}
		return apply(rec)
	})
	if err != nil {
		return nil, fmt.Errorf("deciding on a call: %w", err)
	}
	return p.reread(ctx, scope)
}

// undecided refuses a record that does not wait for a decision, naming who
// decided when somebody did.
func undecided(rec *Record) error {
	if by := rec.decided(); by != nil {
		return by
	}
	if !rec.Promotable() {
		return ErrNotPromotable
	}
	return nil
}

// ErrNotPublished refuses to take back what is not published.
var ErrNotPublished = errors.New("nothing was changed: this call is not published any more")

// ErrNotDeclined refuses to put back what nobody declined.
var ErrNotDeclined = errors.New("nothing was changed: this call is not declined any more")

// ErrBeyondReach refuses to take back a query that is also on a table the
// person may not use.
var ErrBeyondReach = errors.New("nothing was changed: the query is also on a table you may not use, and an administrator can take it back")

// ErrNotYours refuses a person who would take back what somebody else decided.
var ErrNotYours = errors.New("nothing was changed: you did not decide this yourself, and only an administrator can take back what somebody else decided")

// MayTakeBack reports whether the decision on rec can be taken back within
// scope: any decision by an administrator, whose scope is every record, and
// one's own by the person whose call it is.
func (scope Scope) MayTakeBack(rec Record) bool {
	by := rec.decided()
	if by == nil {
		return false
	}
	return scope.UserID == "" || by.By != "" && (strings.EqualFold(by.By, rec.UserEmail) || by.By == rec.UserID)
}

// Unpublish takes a published record out of the catalog. It waits for review
// again.
func (p *Promoter) Unpublish(ctx context.Context, scope Scope) (*Record, error) {
	return p.decide(ctx, scope, func(rec *Record) error {
		if rec.PromotedURN == "" {
			return ErrNotPublished
		}
		if !scope.MayTakeBack(*rec) {
			return ErrNotYours
		}
		if err := p.withdraw(ctx, *rec); err != nil {
			return err
		}
		return p.reopen(ctx, rec.ID)
	})
}

func (p *Promoter) withdraw(ctx context.Context, rec Record) error {
	var err error
	switch {
	case rec.Kind == KindAPI && p.examples != nil:
		err = p.examples.DeleteExample(ctx, rec.ID)
	case rec.Kind != KindAPI && p.queries != nil:
		err = p.queries.RemoveCuratedQuery(ctx, rec.Targets, PromotedName(rec), rec.Statement)
	default:
		return ErrNoPromotionTarget
	}
	if err != nil {
		return fmt.Errorf("taking the call out of the catalog: %w", err)
	}
	return nil
}

func (p *Promoter) reopen(ctx context.Context, id string) error {
	if err := p.store.Reopen(ctx, id); err != nil {
		return fmt.Errorf("recording that the call waits again: %w", err)
	}
	return nil
}

// PutBack takes a declined record's decline back. It waits for review again.
func (p *Promoter) PutBack(ctx context.Context, scope Scope) (*Record, error) {
	return p.decide(ctx, scope, func(rec *Record) error {
		if rec.RejectedAt == nil {
			return ErrNotDeclined
		}
		if !scope.MayTakeBack(*rec) {
			return ErrNotYours
		}
		return p.reopen(ctx, rec.ID)
	})
}

// Why a record cannot be published, beside what became of it.
const (
	// BlockedNoCatalog is a deployment with nowhere to publish the kind to.
	BlockedNoCatalog = "no_catalog"
	// BlockedNotDescribed is a request the API catalog does not describe.
	BlockedNotDescribed = "not_described"
	// BlockedReadsNothing is a statement that reads no table.
	BlockedReadsNothing = "reads_nothing"
	// BlockedNotInCatalog is a statement none of whose tables the catalog has.
	BlockedNotInCatalog = "not_in_catalog"
	// BlockedNotKept is a statement the connection keeps no record of.
	BlockedNotKept = "not_kept"
)

// Reads are the tables or operations of a record the catalog has, and why the
// record could not be published, "" when nothing about its kind or place
// stands in the way.
func (p *Promoter) Reads(ctx context.Context, rec Record) (held []string, blocked string, err error) {
	named := make([]string, 0, len(rec.Targets))
	for _, t := range rec.Targets {
		if !calltarget.IsRequest(t) {
			named = append(named, t)
		}
	}
	if p.queries != nil && len(named) > 0 {
		if held, err = p.queries.HeldDatasets(ctx, named); err != nil {
			return nil, "", fmt.Errorf("looking up what a call read: %w", err)
		}
	}
	return held, p.blocked(rec, len(named), len(held)), nil
}

func (p *Promoter) blocked(rec Record, named, held int) string {
	if rec.Kind == KindAPI {
		switch {
		case p.examples == nil:
			return BlockedNoCatalog
		case calltarget.Operation(rec.OperationID, rec.Targets) == "":
			return BlockedNotDescribed
		}
		return ""
	}
	switch {
	case p.queries == nil:
		return BlockedNoCatalog
	case rec.ArgumentsNotKept || rec.Statement == "":
		return BlockedNotKept
	case named == 0:
		return BlockedReadsNothing
	case held == 0:
		return BlockedNotInCatalog
	}
	return ""
}

// publish writes the record to wherever its kind belongs and returns the
// reference it now has there.
func (p *Promoter) publish(ctx context.Context, rec Record, actor string, how Publishing) (string, error) {
	if rec.Kind == KindAPI {
		return p.publishExample(ctx, rec, actor, how)
	}
	return p.publishQuery(ctx, rec)
}

// publishQuery keeps a promoted statement as a curated query on every dataset
// the query read rather than one of them: a query that joins three tables
// belongs to all three.
func (p *Promoter) publishQuery(ctx context.Context, rec Record) (string, error) {
	if p.queries == nil {
		return "", ErrNoPromotionTarget
	}
	if rec.Statement == "" {
		return "", fmt.Errorf("the record kept no statement to promote: %w", ErrNotPromotable)
	}
	urn, err := p.queries.CreateCuratedQuery(ctx, rec.Targets, PromotedName(rec), rec.Statement, PromotedDescription(rec))
	if err != nil {
		return "", fmt.Errorf("creating catalog query: %w", err)
	}
	return urn, nil
}

// publishExample saves a promoted API call as an example on its endpoint.
func (p *Promoter) publishExample(ctx context.Context, rec Record, actor string, how Publishing) (string, error) {
	if p.examples == nil {
		return "", ErrNoPromotionTarget
	}
	operation := calltarget.Operation(rec.OperationID, rec.Targets)
	if operation == "" {
		return "", ErrNotDescribed
	}
	path, sent, err := p.values(ctx, rec, how)
	if err != nil {
		return "", err
	}
	ref, err := p.examples.SaveExample(ctx, Example{
		Sent:         sent,
		Connection:   rec.Connection,
		OperationID:  operation,
		Method:       rec.Method,
		Path:         path,
		Name:         PromotedName(rec),
		Description:  PromotedDescription(rec),
		CallRecordID: rec.ID,
		CreatedBy:    actor,
	})
	if err != nil {
		return "", fmt.Errorf("saving endpoint example: %w", err)
	}
	return ref, nil
}

// values are the path and what a request sent, as they are published.
func (p *Promoter) values(ctx context.Context, rec Record, how Publishing) (path string, sent json.RawMessage, err error) {
	if !how.WithValues || p.Sent == nil {
		return "", nil, nil
	}
	if path, sent, err = p.Sent(ctx, rec); err != nil {
		return "", nil, fmt.Errorf("reading what the call sent: %w", err)
	}
	return path, sent, nil
}

// MaxNote is how many letters the reason of a decline may have.
const MaxNote = 1000

// ErrNoteTooLong refuses a longer reason.
var ErrNoteTooLong = fmt.Errorf("the reason has more than %d letters, so nothing was changed; shorten it and send it again", MaxNote)

// Reject records that a reviewer declined the record, so the queue does not
// offer it again.
func (p *Promoter) Reject(ctx context.Context, scope Scope, actor, note string) (*Record, error) {
	if utf8.RuneCountInString(note) > MaxNote {
		return nil, ErrNoteTooLong
	}
	return p.decide(ctx, scope, func(rec *Record) error {
		if err := undecided(rec); err != nil {
			return err
		}
		if err := p.store.Reject(ctx, rec.ID, Rejection{Actor: actor, Note: note}); err != nil {
			return fmt.Errorf("recording the rejection: %w", err)
		}
		return nil
	})
}

// reread returns the record as it stands now, so the caller answers with what
// was written rather than with what it sent.
func (p *Promoter) reread(ctx context.Context, scope Scope) (*Record, error) {
	rec, err := p.store.Get(ctx, scope)
	if err != nil {
		return nil, fmt.Errorf("reading call record: %w", err)
	}
	return rec, nil
}

// maxPromotedNameLen bounds the name a promoted record carries into the
// catalog. A purpose is one sentence, and a catalog list is unreadable when an
// entry is a paragraph.
const maxPromotedNameLen = 120

// PromotedName is what the promoted record is called in the catalog: the
// purpose its caller stated, which is the only human sentence a call ever
// carries. A record with no purpose falls back to what it addressed, so an
// entry is never nameless. For a request to an API that is its operation: its
// path has the values it was made with, which the name of an example never does.
func PromotedName(rec Record) string {
	if name := strings.TrimSpace(rec.Purpose); name != "" {
		return truncate(name, maxPromotedNameLen)
	}
	if operation := calltarget.Operation(rec.OperationID, rec.Targets); rec.Kind == KindAPI && operation != "" {
		return truncate(operation, maxPromotedNameLen)
	}
	switch {
	case rec.OperationID != "":
		return rec.OperationID
	case rec.Path != "" && rec.Kind != KindAPI:
		return truncate(strings.TrimSpace(rec.Method+" "+rec.Path), maxPromotedNameLen)
	default:
		return truncate(rec.ToolName+" on "+rec.Connection, maxPromotedNameLen)
	}
}

// PromotedDescription is what the catalog entry says about itself: the purpose,
// and where the call came from. The session is named because a promoted query
// is evidence, and evidence is worth being able to walk back to.
func PromotedDescription(rec Record) string {
	parts := []string{}
	if purpose := strings.TrimSpace(rec.Purpose); purpose != "" {
		parts = append(parts, purpose)
	}
	if rec.SessionID != "" {
		parts = append(parts, "Recorded from session "+rec.SessionID+".")
	}
	if rec.ReuseCount > 0 {
		parts = append(parts, fmt.Sprintf("Re-run by %d later session(s).", rec.ReuseCount))
	}
	return strings.Join(parts, " ")
}

// truncate shortens s to n runes, marking that it was cut.
func truncate(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n-1]) + "…"
}
