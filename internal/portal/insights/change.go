package insights

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/portal/records"
	"github.com/txn2/mcp-data-platform/internal/sentence"
	"github.com/txn2/mcp-data-platform/internal/sharedtx"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/memory"
	knowledge "github.com/txn2/mcp-data-platform/pkg/toolkits/knowledge"
)

const (
	maxNote   = 2000
	maxTables = memory.MaxEntityURNs
)

// RefusedError is what a person did wrong, in a sentence for them.
type RefusedError struct{ Msg string }

// Error implements the error interface.
func (e *RefusedError) Error() string { return e.Msg }

// ConflictError refuses a change because of where the insight stands.
type ConflictError struct{ Msg string }

// Error implements the error interface.
func (e *ConflictError) Error() string { return e.Msg }

// Correction is what a person puts in the place of what they said. A part that
// is left out stays as it is.
type Correction struct {
	Text   *string   `json:"text,omitempty" example:"Gift cards count when they are used, also in December."`
	Kind   *string   `json:"kind,omitempty" enums:"correction,business_context,data_quality,usage_guidance,relationship,enhancement,general" example:"correction"`
	Tables *[]string `json:"tables,omitempty" example:"mcp:dataset:(trino,warehouse,hive.sales.orders)"`
}

func (in *Correction) check() error {
	if in.Text != nil {
		*in.Text = records.Trimmed(*in.Text)
		switch n := utf8.RuneCountInString(*in.Text); {
		case n == 0:
			return &RefusedError{"Write what is true."}
		case n < memory.MinContentLen:
			return &RefusedError{"Write at least 10 characters, so that others understand it later."}
		case n > memory.MaxContentLen:
			return &RefusedError{"What is true can have at most 4,000 characters."}
		}
	}
	if in.Kind != nil && (*in.Kind == "" || memory.ValidateCategory(*in.Kind) != nil) {
		return &RefusedError{"The kind must be correction, business_context, data_quality, usage_guidance, relationship, enhancement or general."}
	}
	if in.Tables != nil && len(*in.Tables) > maxTables {
		return &RefusedError{"An insight can be about at most 10 tables."}
	}
	return nil
}

// Changer changes insights: Own is for who found one, and Decisions for who
// reviews.
type Changer struct {
	Store     *Store
	Own       *records.Changer
	Decisions *records.Changer
	// Insights and Pages are the stores a decision is made with.
	Insights knowledge.InsightStore
	Pages    knowledge.PageLookup
	// Tell tells the person who found an insight what was decided, when the
	// decision can no longer be taken back.
	Tell func(ctx context.Context, n Notice)
}

// Notice is a decision for the person who found the insight.
type Notice struct {
	To, By, ID, Name, Status, Note string
	// Event names the decision, for taking the notice back with it.
	Event string
	At    time.Time
}

func current(ctx context.Context, r *records.Record) error {
	by, at := r.LastChange()
	return basedon.Check(ctx, r.Version(), by, at)
}

// single is what one change of one insight answers.
func single(done *records.Changed, err error) (*records.Changed, error) {
	switch {
	case err != nil:
		return nil, err
	case len(done.Skipped) == 0:
		return done, nil
	case done.Skipped[0].Reason == bulkroute.ReasonHidden:
		return nil, ErrNotThere
	}
	return nil, &ConflictError{done.Skipped[0].Reason}
}

// fixed is why the reader cannot change their own insight, which can be done
// while it stands at one of open. It is empty when they can. then is what
// follows from the reason.
func (who Reader) fixed(ctx context.Context, db sharedtx.DB, r *records.Record, then string, open ...string) (string, error) {
	status := statusOf(r)
	switch {
	case !r.Insight() || r.TakenBack() || !who.found(r):
		return bulkroute.ReasonHidden, nil
	case slices.Contains(open, status):
		return "", nil
	}
	why, err := who.standing(ctx, db, r, status)
	return why + ", " + then, err
}

// standing says what happened to an insight that does not wait. The note that
// replaced it is named when the reader may open it.
func (who Reader) standing(ctx context.Context, db sharedtx.DB, r *records.Record, status string) (string, error) {
	switch {
	case status == Approved:
		return "A reviewer approved it already", nil
	case status == Applied:
		return "It is written into a page or the catalog already", nil
	case status == Declined:
		return "A reviewer declined it already", nil
	case r.Said(keyReviewedBy) != "" && !byNote(r):
		return "A reviewer marked it as outdated already", nil
	case !byNote(r):
		return "It is outdated already", nil
	}
	id, _ := records.InsightID(r.ReplacedBy())
	by, err := records.One(ctx, db, id)
	if err != nil {
		return "", fmt.Errorf("reading what replaced an insight: %w", err)
	}
	if by == nil || !who.opens(by) {
		return "Another note replaced it", nil
	}
	return fmt.Sprintf("Another note replaced it, “%s”", by.Name()), nil
}

// Correct changes one's own insight while it waits. One that was declined is
// sent to review again.
func (c *Changer) Correct(ctx context.Context, who Reader, id string, in Correction) (*records.Changed, error) {
	if err := in.check(); err != nil {
		return nil, err
	}
	return single(c.Own.Change(ctx, who.Email, []string{id}, func(ctx context.Context, db sharedtx.DB, r *records.Record) (string, error) {
		status := statusOf(r)
		if reason, err := who.fixed(ctx, db, r, "so it stays as it is.", Waiting, Declined); reason != "" || err != nil {
			return reason, err
		}
		if err := current(ctx, r); err != nil {
			return "", err
		}
		before := r.Version()
		if err := in.put(ctx, db, who, r); err != nil {
			return "", err
		}
		if status == Declined {
			if r.Version() == before {
				return "", &RefusedError{"Nothing is different from what was declined. Change what the reviewer asked for."}
			}
			sendAgain(r)
		}
		r.UpdatedAt = time.Now()
		return "", records.Save(ctx, db, r)
	}))
}

func (in *Correction) put(ctx context.Context, db sharedtx.DB, who Reader, r *records.Record) error {
	if in.Text != nil {
		r.Text = *in.Text
	}
	if in.Kind != nil {
		r.Category = *in.Kind
	}
	if in.Tables == nil {
		return nil
	}
	refs := slices.Compact(slices.Sorted(slices.Values(*in.Tables)))
	if err := who.knows(ctx, db, newTables(r, refs)); err != nil {
		return err
	}
	r.References = withTables(r.References, refs)
	r.Columns = slices.DeleteFunc(r.Columns, func(col records.Column) bool { return col.URN != "" && !slices.Contains(refs, col.URN) })
	return nil
}

// knows refuses a table that is not in the catalog or that the reader does not
// reach.
func (who Reader) knows(ctx context.Context, db sharedtx.DB, refs []string) error {
	if len(refs) == 0 {
		return nil
	}
	known, err := records.TablesOf(ctx, db, refs)
	if err != nil {
		return err
	}
	for _, ref := range refs {
		if removed, ok := known[ref]; !ok || removed != nil || !who.Reaches(ref) {
			return &RefusedError{fmt.Sprintf("%s is not in the catalog, or not for you.", ref)}
		}
	}
	return nil
}

// withTables is what an insight is about when its tables are refs. What is not
// a table, such as a term, stays: the page does not show it.
func withTables(references, refs []string) []string {
	kept := []string{}
	for _, ref := range references {
		if parsed, err := catalog.ParseRef(ref); err != nil || parsed.Kind != catalog.KindDataset || slices.Contains(refs, ref) {
			kept = append(kept, ref)
		}
	}
	for _, ref := range refs {
		if !slices.Contains(kept, ref) {
			kept = append(kept, ref)
		}
	}
	return kept
}

// sendAgain puts a declined insight back into the review, with the review that
// declined it in view.
func sendAgain(r *records.Record) {
	r.Meta[keyDeclined] = Decision{By: r.Said(keyReviewedBy), At: r.When(keyReviewedAt), Note: r.Said(keyNote)}
	for _, key := range []string{keyReviewedBy, keyReviewedAt, keyNote} {
		delete(r.Meta, key)
	}
	r.Meta[memory.MetaKeyInsightStatus] = knowledge.StatusPending
	r.Meta[keySentAt] = time.Now().UTC().Format(time.RFC3339Nano)
	r.Status = memory.StatusActive
}

// TakeBack removes one's own insight from the review and from what the
// assistant uses.
func (c *Changer) TakeBack(ctx context.Context, who Reader, id string) (*records.Changed, error) {
	return single(c.Own.Change(ctx, who.Email, []string{id}, func(ctx context.Context, db sharedtx.DB, r *records.Record) (string, error) {
		if reason, err := who.fixed(ctx, db, r, "so it cannot be taken back.", Waiting); reason != "" || err != nil {
			return reason, err
		}
		r.Status, r.UpdatedAt = memory.StatusArchived, time.Now()
		return "", records.Save(ctx, db, r)
	}))
}

// Verdict is what a reviewer decides.
type Verdict struct {
	Decision string `json:"decision" enums:"approve,decline,outdated" example:"decline"`
	// Note is the reason of a decline, which needs one, or what a reviewer
	// adds to another decision.
	Note string `json:"note" example:"This was true until May."`
	// ReplacedBy is the page or the insight that says it now.
	ReplacedBy string `json:"replaced_by,omitempty" example:"mcp:knowledge_page:kp_1"`
	// read are the versions that were read of several insights, by id.
	read map[string]string
}

// asRead is why the decision is not made on r, "" when r is as it was read or
// nobody said which version they read.
func (v *Verdict) asRead(r *records.Record) string {
	read, said := v.read[r.ID]
	if !said || read == r.Version() {
		return ""
	}
	if by, _ := r.LastChange(); by != "" {
		return by + " changed it since you read it."
	}
	return "It was changed since you read it."
}

// The decisions a reviewer makes; the third is Outdated.
const (
	approve = "approve"
	decline = "decline"
)

var targets = map[string]string{approve: knowledge.StatusApproved, decline: knowledge.StatusRejected, Outdated: knowledge.StatusSuperseded}

func (v *Verdict) check() error {
	v.Note = strings.TrimSpace(v.Note)
	switch {
	case targets[v.Decision] == "":
		return &RefusedError{"The decision must be approve, decline or outdated."}
	case v.Decision == decline && v.Note == "":
		return &RefusedError{"Say why. The person who found it reads this."}
	case utf8.RuneCountInString(v.Note) > maxNote:
		return &RefusedError{"The reason can have at most 2,000 characters."}
	}
	return nil
}

// Decide makes one decision on every one of the insights.
func (c *Changer) Decide(ctx context.Context, who Reader, ids []string, v Verdict) (*records.Changed, error) {
	if err := v.check(); err != nil {
		return nil, err
	}
	status := targets[v.Decision]
	done, err := c.Decisions.Change(ctx, who.Email, ids, func(ctx context.Context, _ sharedtx.DB, r *records.Record) (string, error) {
		if !who.opens(r) {
			return bulkroute.ReasonHidden, nil
		}
		if err := current(ctx, r); err != nil {
			return "", err
		}
		if stale := v.asRead(r); stale != "" {
			return stale, nil
		}
		if now := statusOf(r); !leadsTo(now, status) {
			return "It is " + now + " already.", nil
		}
		err := knowledge.Review(ctx, c.Insights, c.Pages, r.ID, knowledge.Decision{
			Status: status, By: who.Email, Notes: v.Note, SupersededBy: v.ReplacedBy,
		})
		if errors.Is(err, knowledge.ErrBadReplacement) {
			return "", &RefusedError{"What replaces it must be a page or another insight that is still there."}
		}
		return "", err
	})
	if err != nil {
		return nil, err
	}
	c.tell(ctx, who, v.Note, done)
	return done, nil
}

// leadsTo reports whether an insight that stands at now can get the status.
func leadsTo(now, status string) bool {
	return knowledge.ValidateStatusTransition(statusKept(now), status) == nil
}

// statusKept is the insight store's word for where an insight stands.
func statusKept(word string) string {
	for kept, w := range statusWords {
		if w == word {
			return kept
		}
	}
	return word
}

// tell queues a notice for each person who found one of the insights, but not
// for a reviewer about their own.
func (c *Changer) tell(ctx context.Context, who Reader, note string, done *records.Changed) {
	if c.Tell == nil || done.Undo == nil {
		return
	}
	for _, r := range done.After {
		if strings.EqualFold(r.By, who.Email) {
			continue
		}
		name, _ := sentence.First(r.Text)
		c.Tell(ctx, Notice{To: r.By, By: who.Email, ID: r.ID, Name: name, Status: statusOf(r), Note: note, Event: r.Event(), At: done.Undo.Until})
	}
}

// NoticeOf is the notice of a review made with the tool, sent at once: it is
// not taken back. Nobody is told of their own.
func NoticeOf(d knowledge.DecidedInsight) *Notice {
	if d.Insight.CapturedBy == "" || strings.EqualFold(d.Insight.CapturedBy, d.By) {
		return nil
	}
	name, _ := sentence.First(d.Insight.InsightText)
	return &Notice{To: d.Insight.CapturedBy, By: d.By, ID: d.Insight.ID, Name: name, Status: statusWords[d.Status], Note: d.Notes}
}
