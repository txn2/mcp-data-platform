package knowledge

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/semantic"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// MaxApplyTargets is how many places one apply may write (#3573).
const MaxApplyTargets = 20

// severalTargets is the target_urn of a changeset that wrote more than one
// place; each place is in its targets.
const severalTargets = "multiple targets"

// applyTargetInput is one place of a list: a catalog entity with its changes,
// or a knowledge page.
type applyTargetInput struct {
	EntityURN string              `json:"entity_urn,omitempty"`
	Changes   []ApplyChange       `json:"changes,omitempty"`
	Page      *pagePromotionInput `json:"page,omitempty"`
}

// Transactions runs fn with every store given fn's context writing in one
// transaction, committed when fn returns nil. Inside another call, fn's writes
// are a part of that transaction that is undone alone when fn fails.
type Transactions func(ctx context.Context, fn func(ctx context.Context) error) error

// SetTransactions wires the transaction a list of targets is written in, and
// one is rolled back in. Without it a list is refused.
func (t *Toolkit) SetTransactions(run Transactions) { t.transactions = run }

// listedTarget is one target as it is checked and written. err is why it is
// refused.
type listedTarget struct {
	index int
	in    applyTargetInput
	name  string
	err   error

	page pageTarget
	prom *pagePromotion

	ref     catalog.Ref
	retired *semantic.RetiredCopy
	writes  []string // each value its changes write
	prev    *EntityMetadata
	written curationResult
}

// targetList is a list being applied.
type targetList struct {
	targets  []*listedTarget
	insights []string
	// origin and carried are the class and the references of the insights,
	// which every page written from them keeps (#664).
	origin  string
	carried []string
	// other is why the list is refused beyond any one target.
	other error
	by    string
	// wrote is each catalog value written so far.
	wrote map[string]bool
}

// errListRefused and errListShown end a list's transaction without writing:
// a target was refused, or the caller has not confirmed what it would write.
var (
	errListRefused = errors.New("a target was refused")
	errListShown   = errors.New("the list awaits confirmation")
)

// applyList writes a list of targets in one transaction and records them as
// one changeset, or writes nothing and names each target that refused it.
func (t *Toolkit) applyList(ctx context.Context, input applyKnowledgeInput) (*mcp.CallToolResult, any, error) {
	if msg := t.listRefusal(input); msg != "" {
		return toolkit.ErrorResult(msg), nil, nil
	}
	l := t.checkList(ctx, input)
	if l.refused() {
		return toolkit.ErrorResult(l.refusal()), nil, nil
	}
	var cs Changeset
	var digest string
	err := t.transactions(ctx, func(ctx context.Context) error {
		t.writeList(ctx, l)
		if l.refused() {
			return errListRefused
		}
		digest = l.digest()
		if t.requireConfirmation && (!input.Confirm || input.Confirmation != digest) {
			return errListShown
		}
		var err error
		cs, err = t.recordList(ctx, l)
		return err
	})
	switch {
	case errors.Is(err, errListRefused):
		return toolkit.ErrorResult(l.refusal()), nil, nil
	case errors.Is(err, errListShown):
		return toolkit.JSONResultTyped(l.preview(digest))
	case err != nil:
		return toolkit.ErrorResult("nothing was written: " + err.Error()), nil, nil
	}
	return toolkit.JSONResultTyped(t.listResult(l, cs))
}

// listRefusal is why a call's list is not one, or "".
func (t *Toolkit) listRefusal(input applyKnowledgeInput) string {
	switch {
	case input.Sink == sinkAgentInstructions || input.Instructions != nil:
		return "agent instructions cannot be one of several targets; apply them in a call of their own"
	case input.EntityURN != "" || len(input.Changes) > 0 || input.Page != nil:
		return "send targets, or one entity_urn with changes, or one page, not both: put every place in targets"
	case len(input.Targets) > MaxApplyTargets:
		return fmt.Sprintf("targets takes at most %d (got %d)", MaxApplyTargets, len(input.Targets))
	case len(input.InsightIDs) > MaxInsightIDs:
		return fmt.Sprintf("insight_ids takes at most %d (got %d)", MaxInsightIDs, len(input.InsightIDs))
	case t.transactions == nil:
		return "a list of targets needs a database, which this deployment has none of; apply one target at a time"
	}
	return ""
}

// checkList runs, on every target and before any write, the checks its own
// single call runs, and reads the insights the list is applied from.
func (t *Toolkit) checkList(ctx context.Context, input applyKnowledgeInput) *targetList {
	l := &targetList{by: authorFromContext(ctx), insights: []string{}, wrote: map[string]bool{}}
	for _, id := range input.InsightIDs {
		if !slices.Contains(l.insights, id) {
			l.insights = append(l.insights, id)
		}
	}
	l.origin, l.carried, l.other = t.collectPageInsightRefs(ctx, l.insights)
	named := map[string]int{}
	for i, in := range input.Targets {
		tgt := &listedTarget{index: i, in: in, name: in.named()}
		l.targets = append(l.targets, tgt)
		if tgt.err = t.checkTarget(ctx, tgt); tgt.err != nil {
			continue
		}
		if first, twice := named[tgt.name]; twice {
			tgt.err = fmt.Errorf("targets[%d] names the same place; put its changes in one target", first)
			continue
		}
		named[tgt.name] = i
	}
	t.checkTogether(ctx, l)
	return l
}

// checkTogether checks what a target may hold only beside the others: one
// value is written by one target, since a rollback undoes each value's one
// change, and a page may cite another the same call creates.
func (t *Toolkit) checkTogether(ctx context.Context, l *targetList) {
	wrote := map[string]int{}
	for _, tgt := range l.targets {
		for _, value := range tgt.writes {
			if first, twice := wrote[value]; twice && tgt.err == nil {
				tgt.err = fmt.Errorf("targets[%d] also writes %s; put both changes in one target", first, value)
			}
			wrote[value] = tgt.index
		}
		if tgt.err == nil && tgt.in.Page != nil {
			tgt.err = t.checkCitations(ctx, l, tgt)
		}
	}
}

// checkCitations checks the references a page of the list sends, those naming
// a page the list creates aside: they are checked once it is written.
func (t *Toolkit) checkCitations(ctx context.Context, l *targetList, tgt *listedTarget) error {
	refs, err := t.parsePageReferences(ctx, tgt.page.page.References)
	if err != nil {
		return fmt.Errorf("invalid page reference: %w", err)
	}
	refs = slices.DeleteFunc(refs, func(ref knowledgepage.EntityRef) bool {
		return ref.TargetType == knowledgepage.RefTargetKnowledgePage && slices.ContainsFunc(l.targets, func(o *listedTarget) bool {
			return o.in.Page != nil && o.in.Page.Slug == ref.RefPageID
		})
	})
	if err := t.pageWriter.ValidateRefTargets(ctx, refs); err != nil {
		return fmt.Errorf("validating page references: %w", err)
	}
	return nil
}

// named is the place a target names, as its caller wrote it.
func (in applyTargetInput) named() string {
	if in.Page != nil {
		return cmp.Or(in.Page.ID, in.Page.Slug)
	}
	return strings.TrimSpace(in.EntityURN)
}

// checkTarget checks one target and resolves the place it names.
func (t *Toolkit) checkTarget(ctx context.Context, tgt *listedTarget) error {
	switch {
	case tgt.in.Page != nil && (tgt.in.EntityURN != "" || len(tgt.in.Changes) > 0):
		return errors.New("send entity_urn with changes, or page, not both: each target is one place")
	case tgt.in.Page != nil:
		return t.checkPageTarget(ctx, tgt)
	case tgt.in.EntityURN == "":
		return errors.New("a target needs entity_urn with changes, or page")
	}
	return t.checkCatalogTarget(ctx, tgt)
}

func (t *Toolkit) checkPageTarget(ctx context.Context, tgt *listedTarget) error {
	if t.pageWriter == nil {
		return errors.New(errNoPageWriter)
	}
	page, err := t.pageTargetOf(ctx, *tgt.in.Page)
	if err != nil {
		return err
	}
	candidates, err := t.duplicateCandidates(ctx, page.page, page.existing)
	if err != nil {
		return err
	}
	if len(candidates) > 0 {
		return similarPages(candidates)
	}
	if page.existing != nil {
		// Held to the version read here, so the change shown is the change made
		// and the changeset's before-image is the text it replaced.
		page.page.BaseVersion = page.existing.CurrentVersion
	}
	tgt.page, tgt.name = page, PageTargetURN(page.page.Slug)
	return nil
}

// similarPages refuses a new page close to ones that exist, naming them.
func similarPages(candidates []knowledgepage.DedupCandidate) error {
	names := make([]string, len(candidates))
	for i, c := range candidates {
		names[i] = fmt.Sprintf("%q (%s%s)", c.Title, refscheme.KnowledgePage, cmp.Or(c.Slug, c.ID))
	}
	return fmt.Errorf("a similar knowledge page already exists: %s. Change that page instead, or set page.force_new: true "+
		"to create a separate one", strings.Join(names, ", "))
}

func (t *Toolkit) checkCatalogTarget(ctx context.Context, tgt *listedTarget) error {
	if hasPromptChange(tgt.in.Changes) {
		return errors.New("add_prompt cannot be in a list of targets: a rollback does not delete the prompt it creates; " +
			"apply it in a call of its own")
	}
	if msg := t.catalogApplyRefusal(applyKnowledgeInput{EntityURN: tgt.in.EntityURN, Changes: tgt.in.Changes}); msg != "" {
		return errors.New(msg)
	}
	ref, retired, err := t.applyTarget(ctx, tgt.in.EntityURN)
	if err != nil {
		return err
	}
	if tgt.writes, err = t.listCurator().check(ctx, ref, tgt.in.Changes); err != nil {
		return err
	}
	tgt.ref, tgt.retired, tgt.name = ref, retired, ref.String()
	return nil
}

// listCurator is the curator of a list, which creates no glossary term.
func (t *Toolkit) listCurator() curator {
	c := t.curator
	c.heldTermsOnly = true
	return c
}

// writeList writes every target, each as a part of the list's transaction, so
// one another writer got to first leaves the rest to be judged. Pages are all
// written before any page's references, so one can cite another the same call
// creates.
func (t *Toolkit) writeList(ctx context.Context, l *targetList) {
	for _, tgt := range l.targets {
		tgt.err = t.transactions(ctx, func(ctx context.Context) error {
			if tgt.in.Page == nil {
				return t.writeCuration(ctx, tgt, l)
			}
			var err error
			tgt.prom, err = t.writePage(ctx, pageWrite{
				input: tgt.page.page, tags: tagsWithOrigin(tgt.page.page.Tags, l.origin), appliedBy: l.by, existing: tgt.page.existing,
			})
			return err
		})
	}
	if l.refused() {
		return
	}
	for _, tgt := range l.targets {
		if tgt.prom != nil {
			tgt.err = t.transactions(ctx, func(ctx context.Context) error { return t.citeFromPage(ctx, tgt, l) })
		}
	}
}

// citeFromPage writes a written page's references.
func (t *Toolkit) citeFromPage(ctx context.Context, tgt *listedTarget, l *targetList) error {
	explicit, err := t.parsePageReferences(ctx, tgt.page.page.References)
	if err != nil {
		return fmt.Errorf("invalid page reference: %w", err)
	}
	plan, err := t.preparePageRefs(ctx, tgt.page.page, l.carried, explicit, l.by)
	if err != nil {
		return err
	}
	return t.attachPageRefs(ctx, tgt.prom, plan)
}

// writeCuration writes one entity's changes.
func (t *Toolkit) writeCuration(ctx context.Context, tgt *listedTarget, l *targetList) error {
	prev, err := t.curator.metadata(ctx, tgt.ref)
	if err != nil && !tagNotDefined(tgt.ref, err) {
		return err
	}
	written, err := t.listCurator().apply(ctx, tgt.ref, tgt.in.Changes, l.by)
	if err != nil {
		return err
	}
	for _, c := range written.changes {
		value := fmt.Sprintf("the %s of %s", c.Aspect, c.Reference)
		if l.wrote[value] {
			// A tag one target adds and another deletes everywhere: the check
			// before the write could not see it.
			return fmt.Errorf("another target also writes %s; put both changes in one target", value)
		}
		l.wrote[value] = true
	}
	tgt.prev, tgt.written = prev, written
	return nil
}

// refused reports whether the list cannot be written.
func (l *targetList) refused() bool {
	return l.other != nil || slices.ContainsFunc(l.targets, func(t *listedTarget) bool { return t.err != nil })
}

// refusal names each target that refused the list, and why.
func (l *targetList) refusal() string {
	var lines []string
	if l.other != nil {
		lines = append(lines, "insight_ids: "+l.other.Error())
	}
	for _, t := range l.targets {
		if t.err != nil {
			lines = append(lines, fmt.Sprintf("%s: %s", t.label(), refusalText(t.err)))
		}
	}
	return "Nothing was written, because a list is written whole or not at all.\n" + strings.Join(lines, "\n")
}

// label is a target's position with the place it names.
func (tgt *listedTarget) label() string {
	if tgt.name == "" {
		return fmt.Sprintf("targets[%d]", tgt.index)
	}
	return fmt.Sprintf("targets[%d] (%s)", tgt.index, tgt.name)
}

// refusalText is a refusal with an edit's own advice, when it carries any.
func refusalText(err error) string {
	if e, ok := errors.AsType[*textpatch.Error](err); ok && e.Hint != "" {
		return err.Error() + ". " + e.Hint
	}
	return err.Error()
}

// digest identifies what a confirmation confirms: the list, the insights, the
// person, and the version of everything it changes. It is taken after the
// writes, so it covers what they did.
func (l *targetList) digest() string {
	type before struct {
		Target applyTargetInput
		At     []string
	}
	shown := struct {
		By       string
		Insights []string
		Targets  []before
	}{By: l.by, Insights: l.insights}
	for _, t := range l.targets {
		b := before{Target: t.in}
		if t.prom != nil {
			b.At = append(b.At, fmt.Sprintf("%s@%d", t.name, t.prom.after.version))
		}
		for _, c := range t.written.changes {
			b.At = append(b.At, fmt.Sprintf("%s %s@%d", c.Reference, c.Aspect, c.Version))
		}
		shown.Targets = append(shown.Targets, b)
	}
	raw, _ := json.Marshal(shown) // strings, numbers and bools
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// recordList records the written list as one changeset and marks its insights
// applied, in the list's transaction.
func (t *Toolkit) recordList(ctx context.Context, l *targetList) (Changeset, error) {
	id, err := generateID()
	if err != nil {
		return Changeset{}, err
	}
	cs := l.changeset(id)
	if err := t.changesetStore.InsertChangeset(ctx, cs); err != nil {
		return Changeset{}, fmt.Errorf("recording the changeset: %w", err)
	}
	for _, insight := range l.insights {
		if err := t.store.MarkApplied(ctx, insight, l.by, id); err != nil {
			return Changeset{}, fmt.Errorf("marking insight %s applied: %w", insight, err)
		}
	}
	return cs, nil
}

// changeset is the record of a written list. A list of one is recorded as its
// single call would be.
func (l *targetList) changeset(id string) Changeset {
	cs := Changeset{ID: id, SourceInsightIDs: l.insights, AppliedBy: l.by, Targets: make([]ChangesetTarget, len(l.targets))}
	for i, t := range l.targets {
		cs.Targets[i] = t.record()
	}
	if len(cs.Targets) == 1 {
		return cs.at(cs.Targets[0])
	}
	cs.TargetURN, cs.ChangeType = severalTargets, changeMultiple
	cs.PreviousValue, cs.NewValue = map[string]any{}, map[string]any{}
	return cs
}

// record is what a changeset holds of one written target.
func (tgt *listedTarget) record() ChangesetTarget {
	if tgt.prom != nil {
		return ChangesetTarget{
			TargetURN: tgt.name, ChangeType: tgt.prom.changeType, PreviousValue: tgt.prom.prev, NewValue: tgt.prom.next,
		}
	}
	return ChangesetTarget{
		TargetURN: tgt.name, ChangeType: summarizeChangeTypes(tgt.in.Changes),
		PreviousValue: metadataToMap(tgt.prev), NewValue: curationImage(tgt.in.Changes, tgt.written),
	}
}

// The fields of an answer to a list that a single write's answer has too.
const (
	fieldChangesetID          = "changeset_id"
	fieldMarkedApplied        = "insights_marked_applied"
	fieldRevertible           = "revertible"
	fieldConfirmationRequired = "confirmation_required"
	fieldField                = "field"
)

// listResult is the answer to a written list.
func (t *Toolkit) listResult(l *targetList, cs Changeset) map[string]any {
	places := make([]map[string]any, len(l.targets))
	for i, tgt := range l.targets {
		places[i] = t.placeResult(tgt)
	}
	return map[string]any{
		fieldChangesetID:   cs.ID,
		fieldTargets:       places,
		fieldMarkedApplied: len(l.insights),
		fieldRevertible:    true,
		fieldMessage: fmt.Sprintf("%d targets written as one changeset. Roll all of them back with action=rollback changeset_id=%s.",
			len(places), cs.ID),
	}
}

// placeResult is what one target's own call would have reported of it.
func (t *Toolkit) placeResult(tgt *listedTarget) map[string]any {
	out := map[string]any{fieldTargetURN: tgt.name}
	if tgt.prom == nil {
		out["changes_applied"] = len(tgt.in.Changes)
		if len(tgt.written.created) > 0 {
			out["created_ids"] = tgt.written.created
		}
		if tgt.retired != nil {
			out["retired_copy"] = tgt.retired
			out[fieldMessage] = retiredApplyNote(tgt.retired, tgt.name)
		}
		return out
	}
	out["change_type"], out["page_id"], out["slug"] = tgt.prom.changeType, tgt.prom.pageID, tgt.prom.slug
	out[pageFieldVersion], out["references_attached"] = tgt.prom.after.version, tgt.prom.attached
	if url := t.pagePortalURL(tgt.prom.pageID); url != "" {
		out["portal_url"] = url
	}
	if len(tgt.prom.dropped) > 0 {
		out["references_dropped"] = tgt.prom.dropped
	}
	return out
}

// The bytes a confirmation shows of the values of a list: all of them
// together, and any one.
const (
	previewBytes     = 60000
	previewValueMost = 4000
	previewValueMin  = 200
)

// preview is the one confirmation a list asks for: what changes in each
// target, and the word that confirms exactly that.
func (l *targetList) preview(digest string) map[string]any {
	places := make([]map[string]any, len(l.targets))
	n := 0
	for _, t := range l.targets {
		n += max(len(t.written.changes), 1)
	}
	room := min(max(previewBytes/(2*n), previewValueMin), previewValueMost)
	for i, t := range l.targets {
		places[i] = map[string]any{fieldTargetURN: t.name, "changes": t.changed(room)}
	}
	return map[string]any{
		fieldConfirmationRequired: true,
		"confirmation":            digest,
		fieldTargets:              places,
		fieldMessage: fmt.Sprintf("Nothing is written yet. To write these %d targets together, send the same call with confirm: true "+
			"and this confirmation. A list that changes, or a target written since, is shown again.", len(places)),
	}
}

// changed is what a target's write changes, each value cut to room bytes.
func (tgt *listedTarget) changed(room int) []map[string]any {
	out := []map[string]any{}
	for _, c := range tgt.written.changes {
		out = append(out, map[string]any{
			"reference": c.Reference, fieldField: c.Aspect, "before": shownValue(c.Previous, room), "after": shownValue(c.Value, room),
		})
	}
	if tgt.prom == nil {
		return out
	}
	for _, f := range []string{pageFieldTitle, pageFieldSummary, pageFieldTags} {
		before, _ := json.Marshal(tgt.prom.prev[f]) // strings and lists of them
		after, _ := json.Marshal(tgt.prom.next[f])
		if !bytes.Equal(before, after) {
			out = append(out, map[string]any{fieldField: f, "before": shownValue(before, room), "after": shownValue(after, room)})
		}
	}
	if diff := textpatch.UnifiedDiff(stringField(tgt.prom.prev, pageFieldBody), tgt.prom.after.body, 0); diff != "" {
		out = append(out, map[string]any{fieldField: pageFieldBody, "diff": cutText(textpatch.ElideDiff(diff, 0), 2*room)})
	}
	return out
}

// shownValue is a stored value as a confirmation shows it: text as itself,
// anything else as JSON.
func shownValue(raw json.RawMessage, room int) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return cutText(text, room)
	}
	return cutText(string(raw), room)
}

// cutText is s, or its start with how long it is.
func cutText(s string, room int) string {
	if len(s) <= room {
		return s
	}
	return strings.ToValidUTF8(s[:room], "") + fmt.Sprintf(" [cut: %d bytes in all]", len(s))
}
