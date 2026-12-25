package knowledge

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/pkg/memory"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// Retirement is one supersede of an insight (#3022): who did it, the note
// they left, and what replaced the insight, as a canonical mcp: reference or
// empty for nothing named.
type Retirement struct {
	By           string
	Notes        string
	SupersededBy string
}

// InsightRetirer is the store side of retiring an insight as superseded,
// in one write of its status, review fields and replacement. The
// memory-backed insight store implements it.
type InsightRetirer interface {
	MarkSuperseded(ctx context.Context, id string, r Retirement) error
}

// PageLookup reads a knowledge page by id or by slug, which is how a
// replacement page reference is checked to exist.
type PageLookup interface {
	Get(ctx context.Context, id string) (*knowledgepage.Page, error)
	GetBySlug(ctx context.Context, slug string) (*knowledgepage.Page, error)
}

// Errors a supersede is refused with. The admin route answers each with its
// status; the tool reports the sentence.
var (
	// ErrSupersedeUnavailable is a store that cannot retire an insight.
	ErrSupersedeUnavailable = errors.New("this deployment's insight store cannot supersede insights")
	// ErrInsightNotFound is an insight id that names nothing.
	ErrInsightNotFound = errors.New("insight not found")
	// ErrBadReplacement is a superseded_by that is not an existing insight
	// or knowledge page, or that names the insight itself.
	ErrBadReplacement = errors.New("superseded_by must name an existing insight or knowledge page")
	// ErrSupersedeTransition is an insight in a state that cannot be
	// superseded: one already rejected or superseded, or approved and not yet
	// applied.
	ErrSupersedeTransition = errors.New("this insight cannot be superseded from its status")
)

// ReadableBy reports whether who can read the insight: the rule of
// memory.AudienceOf. One that its author forgot is given to nobody (#3341).
func (in *Insight) ReadableBy(who memory.Reader) bool {
	if in.Withdrawn {
		return false
	}
	r := &memory.Record{
		CreatedBy: in.CapturedBy, Dimension: memory.DimensionKnowledge, Status: mapInsightStatusToMemory(in.Status),
		Metadata: map[string]any{metaKeyInsightStatus: in.Status},
	}
	if in.AppliedAt != nil {
		r.Metadata[metaKeyAppliedAt] = in.AppliedAt.Format(time.RFC3339Nano)
	}
	return who.CanRead(r)
}

// AsRead refuses a decision on another version of an insight than ctx says it
// is made on (memory.WithVersion). Without one in ctx it refuses nothing. The
// store compares again when it writes.
func AsRead(ctx context.Context, in *Insight) error {
	if err := memory.CheckVersion(ctx, in.Version, in.ChangedBy, in.ChangedAt); err != nil {
		return fmt.Errorf("insight %s: %w", in.ID, err)
	}
	return nil
}

// SupersedeInsight retires the insight id as superseded (#3022). An applied
// insight leaves search and its changeset stays applied with the text it
// wrote, which a rollback still undoes; a pending insight is superseded as it
// always could be. The replacement, when named, must be another insight or a
// knowledge page that exists. pages may be nil, which refuses a page
// replacement it cannot check.
func SupersedeInsight(ctx context.Context, store InsightStore, pages PageLookup, id string, r Retirement) error {
	retirer, ok := store.(InsightRetirer)
	if !ok {
		return ErrSupersedeUnavailable
	}
	insight, err := openInsight(ctx, store, id)
	if err != nil {
		return fmt.Errorf("superseding %s: %w", id, ErrInsightNotFound)
	}
	if err := AsRead(ctx, insight); err != nil {
		return err
	}
	if err := ValidateStatusTransition(insight.Status, StatusSuperseded); err != nil {
		return fmt.Errorf("superseding %s, which is %s: %w", id, insight.Status, ErrSupersedeTransition)
	}
	ref, err := checkReplacement(ctx, store, pages, id, r.SupersededBy)
	if err != nil {
		return err
	}
	r.SupersededBy = ref
	if err := retirer.MarkSuperseded(ctx, id, r); err != nil {
		return fmt.Errorf("superseding %s: %w", id, err)
	}
	return nil
}

// checkReplacement is superseded_by as a canonical reference, "" for none,
// after checking it names an existing insight other than id, or an existing
// knowledge page.
func checkReplacement(ctx context.Context, store InsightStore, pages PageLookup, id, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	ref, err := knowledgepage.ParseEntityRef(raw)
	if err != nil {
		return "", fmt.Errorf("superseded_by %q: %w", raw, ErrBadReplacement)
	}
	switch ref.TargetType {
	case knowledgepage.RefTargetInsight:
		if ref.InsightID == id {
			return "", fmt.Errorf("an insight cannot supersede itself: %w", ErrBadReplacement)
		}
		if in, err := store.Get(ctx, ref.InsightID); err != nil || in == nil {
			return "", fmt.Errorf("no insight %s: %w", ref.InsightID, ErrBadReplacement)
		}
	case knowledgepage.RefTargetKnowledgePage:
		if !pageExists(ctx, pages, ref.RefPageID) {
			return "", fmt.Errorf("no knowledge page %s: %w", ref.RefPageID, ErrBadReplacement)
		}
	default:
		return "", fmt.Errorf("superseded_by %q is a %s reference: %w", raw, ref.TargetType, ErrBadReplacement)
	}
	return ref.URN(), nil
}

// pageExists reports whether a knowledge page answers to key, as an id or
// a slug.
func pageExists(ctx context.Context, pages PageLookup, key string) bool {
	if pages == nil || key == "" {
		return false
	}
	if p, err := pages.Get(ctx, key); err == nil && p != nil {
		return true
	}
	p, err := pages.GetBySlug(ctx, key)
	return err == nil && p != nil
}

// handleSupersede retires each insight named (#3022), reporting the ones it
// superseded and, for each it could not, why.
func (t *Toolkit) handleSupersede(ctx context.Context, input applyKnowledgeInput) (*mcp.CallToolResult, any, error) {
	if len(input.InsightIDs) == 0 {
		return toolkit.ErrorResult("insight_ids is required for supersede action"), nil, nil
	}
	ctx = input.basedOn(ctx)
	r := Retirement{By: authorFromContext(ctx), Notes: input.ReviewNotes, SupersededBy: input.SupersededBy}
	var pages PageLookup
	if t.pageWriter != nil {
		pages = t.pageWriter
	}
	updated, failures := 0, []string{}
	for _, id := range input.InsightIDs {
		if err := SupersedeInsight(ctx, t.store, pages, id, r); err != nil {
			failures = append(failures, err.Error())
			continue
		}
		if in, err := t.store.Get(ctx, id); err == nil {
			t.tellDecided(ctx, in, StatusSuperseded, r.By, r.Notes)
		}
		updated++
	}
	recordReviews(ctx, StatusSuperseded, updated)
	result := map[string]any{
		fieldAction:  input.Action,
		fieldUpdated: updated,
		fieldTotal:   len(input.InsightIDs),
		fieldMessage: "A superseded insight leaves search, and its fetch names what replaced it. " +
			"The changeset an applied one produced stays applied; action=rollback still undoes it.",
	}
	if len(failures) > 0 {
		result["errors"] = failures
	}
	return toolkit.JSONResultTyped(result)
}

// Decision is one review decision on an insight: the status it moves the
// insight to, and who made it with their note and, for a supersede, the
// replacement.
type Decision struct {
	Status string
	Retirement
}

// Review records one review decision on an insight, as the portal's review
// queue makes it: approve or reject through the store's status update, and
// supersede through SupersedeInsight, with its replacement and note (#3022).
func Review(ctx context.Context, store InsightStore, pages PageLookup, id string, d Decision) error {
	if d.Status == StatusSuperseded {
		return SupersedeInsight(ctx, store, pages, id, d.Retirement)
	}
	return store.UpdateStatus(ctx, id, d.Status, d.By, d.Notes)
}

// ReviewFailure is the HTTP status and message a failed Review answers with.
func ReviewFailure(err error) (status int, msg string) {
	if from, ok := errors.AsType[*TransitionError](err); ok {
		return http.StatusConflict, from.Error()
	}
	switch {
	case errors.Is(err, ErrInsightNotFound):
		return http.StatusNotFound, "insight not found"
	case errors.Is(err, ErrSupersedeTransition):
		return http.StatusConflict, err.Error()
	case errors.Is(err, ErrBadReplacement):
		return http.StatusBadRequest, err.Error()
	case errors.Is(err, ErrSupersedeUnavailable):
		return http.StatusNotImplemented, err.Error()
	}
	return http.StatusInternalServerError, err.Error()
}
