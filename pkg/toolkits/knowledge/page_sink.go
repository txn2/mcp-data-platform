package knowledge

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"strings"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// Sink discriminators for the apply action. The default (empty / sinkCatalog)
// writes curation to the platform catalog (#1920); sinkKnowledgePage promotes a
// capture to a canonical portal knowledge page (the internal-knowledge home for
// business_knowledge and operational_rule, #633 Goal 3).
const (
	sinkCatalog       = "catalog"
	sinkKnowledgePage = "knowledge_page"
	// sinkAgentInstructions promotes an operating rule into the deployment's
	// customized agent instructions, the third knowledge home (#1607). Its
	// machinery lives in instructions_sink.go.
	sinkAgentInstructions = "agent_instructions"
)

// errNoPageWriter is the refusal where there is no knowledge-page store.
const errNoPageWriter = "knowledge-page promotion is not configured on this deployment"

// Page changeset markers. The changeset target_urn is free-form text (migration
// 000008), so a page promotion records "kp:<slug>" and shares the same changeset
// store / list / rollback surface as catalog changesets.
// PageTargetURN is the changeset target_urn for a knowledge page, keyed by slug.
// Exported so other packages (the portal lineage endpoint) reference the same
// format instead of duplicating the "kp:" prefix.
func PageTargetURN(slug string) string { return pageTargetPrefix + slug }

const (
	pageTargetPrefix    = "kp:"
	changeCreatePage    = "create_page"
	changeUpdatePage    = "update_page"
	pageFieldTitle      = "title"
	pageFieldSummary    = "summary"
	pageFieldBody       = "body"
	pageFieldTags       = "tags"
	pageFieldVersion    = "version"
	pageFieldEntityURNs = "entity_urns"
)

// Knowledge-page promotion validation bounds. These MUST match the portal REST
// handler's limits (pkg/portal/knowledge_page_handler.go maxKnowledgePage*Len)
// so a page promoted via apply and a page edited via REST obey the same rules on
// the same store.
const (
	maxPageTitleLen   = 200
	maxPageSummaryLen = 2000
	maxPageBodyLen    = 1 << 20 // 1 MiB of markdown (byte-capped, as the REST path does)
	maxPageSlugLen    = 120
	// maxPageReferences bounds the explicit references list so a single apply
	// cannot fan out into an unbounded number of per-reference existence queries
	// (#690). Mirrors the JSON-schema maxItems on page.references.
	maxPageReferences = 50
)

// pageWriter is the slice of the knowledge-page store the sink router needs:
// find-or-create by slug, create, edit (new version), and soft-delete (rollback).
// It matches portal/knowledgepage.Store; declared locally so apply_knowledge
// depends on the capability and tests can supply a fake.
type pageWriter interface {
	Get(ctx context.Context, id string) (*knowledgepage.Page, error)
	GetBySlug(ctx context.Context, slug string) (*knowledgepage.Page, error)
	// SemanticSearch ranks existing pages by pure cosine for the create-time
	// duplicate gate (#705). The postgres store implements it
	// (knowledgepage.DuplicateProber); the gate only acts on a real embedding.
	SemanticSearch(ctx context.Context, vector []float32, limit int) ([]knowledgepage.ScoredPage, error)
	Insert(ctx context.Context, page knowledgepage.Page) error
	Update(ctx context.Context, id string, updates knowledgepage.Update) error
	SoftDelete(ctx context.Context, id string) error
	// Entity references (#664): carry a promoted insight's references onto the page.
	ListEntityRefs(ctx context.Context, pageID string) ([]knowledgepage.EntityRef, error)
	// ValidateRefTargets checks reference targets exist before the page is written,
	// so a bad citation cannot leave a partial page behind (#690).
	ValidateRefTargets(ctx context.Context, refs []knowledgepage.EntityRef) error
	// FilterExistingRefTargets drops references whose target is missing, used for
	// references carried from a source insight that the caller cannot fix (#690).
	FilterExistingRefTargets(ctx context.Context, refs []knowledgepage.EntityRef) ([]knowledgepage.EntityRef, error)
	AddEntityRefs(ctx context.Context, pageID string, refs []knowledgepage.EntityRef) error
	ReplaceEntityRefs(ctx context.Context, pageID string, refs []knowledgepage.EntityRef) error
	ReplaceEntityRefsBySource(ctx context.Context, pageID, source string, refs []knowledgepage.EntityRef) error
}

// PageReverter is the slice of the knowledge-page store a rollback needs: look up
// by slug, restore a prior version, or soft-delete a newly created page. It is
// the read-and-revert subset of pageWriter, satisfied by portal/knowledgepage.
// Store, and is exported so the admin REST rollback (pkg/admin) can supply it via
// RollbackDeps.Pages.
type PageReverter interface {
	// Get reads a page with no slug, whose changesets are recorded under its id.
	Get(ctx context.Context, id string) (*knowledgepage.Page, error)
	GetBySlug(ctx context.Context, slug string) (*knowledgepage.Page, error)
	Update(ctx context.Context, id string, updates knowledgepage.Update) error
	SoftDelete(ctx context.Context, id string) error
	// Entity references (#664): restore the page's promoted references on rollback,
	// scoped to source=promoted so manual and inline references are not clobbered.
	ReplaceEntityRefsBySource(ctx context.Context, pageID, source string, refs []knowledgepage.EntityRef) error
}

// PageEditedError is returned when a knowledge-page promotion cannot be rolled
// back because the page was edited after the promotion (its current version
// advanced past the version the changeset produced), so reverting would clobber
// the later edit. The page sink's counterpart of RollbackConflictError.
type PageEditedError struct {
	Slug             string
	CurrentVersion   int
	ChangesetVersion int
}

// Error implements the error interface.
func (e *PageEditedError) Error() string {
	return fmt.Sprintf(
		"rollback blocked: knowledge page %q was edited after this changeset (page is at v%d, changeset produced v%d); review the page and roll back manually if needed",
		e.Slug, e.CurrentVersion, e.ChangesetVersion)
}

// pagePromotionInput is the caller-curated page payload on apply (sink=knowledge_page),
// the page-sink counterpart of the catalog `changes` list. The caller (which has read
// the source insight) supplies the markdown body and a slug for find-or-create
// consolidation.
type pagePromotionInput struct {
	// ID names an existing page to change, by id, slug or reference (#2917).
	ID string `json:"id,omitempty"`
	// Edits change parts of an existing page's body; BaseVersion is the version
	// they were composed against.
	Edits       []textpatch.Edit `json:"edits,omitempty"`
	BaseVersion int              `json:"base_version,omitempty"`

	Slug    string   `json:"slug,omitempty"`
	Title   string   `json:"title,omitempty"`
	Summary string   `json:"summary,omitempty"`
	Body    string   `json:"body,omitempty"`
	Tags    []string `json:"tags,omitempty"`
	// References are explicit entity references to attach to the page, independent
	// of the body text (#690): a reliable, format-proof citation path for agents.
	// Each is a serialized reference string (mcp:<type>:<id>), parsed
	// and existence-checked before the page is written, and attached with the
	// promotion (source=promoted) so a rollback undoes it.
	References []string `json:"references,omitempty"`
	// ForceNew overrides the create-time duplicate gate (#705): when the page's slug
	// does not exist but its content is highly similar to an existing page, the
	// promotion is blocked and the candidate pages are returned, unless ForceNew is
	// set. Forcing a duplicate is a deliberate, separate act from the confirm flag
	// (which gates promotion confirmation), so it is an auditable choice.
	ForceNew bool `json:"force_new,omitempty"`
}

// SetPageWriter wires the knowledge-page store so apply can promote captures to
// canonical pages (the destination is the sink chosen at apply, not the
// capture-time class). A nil store leaves the page sink unavailable (apply with
// sink=knowledge_page then errors rather than silently no-oping).
func (t *Toolkit) SetPageWriter(pw pageWriter) {
	t.pageWriter = pw
}

// SetPortalBaseURL wires the deployment's public portal address, so a promotion
// can hand back where the page it wrote is read (#1696). An empty value leaves
// the address off the response rather than reporting a relative path no one can
// open: a deployment that has not declared its public address cannot know it.
func (t *Toolkit) SetPortalBaseURL(base string) {
	t.portalBaseURL = strings.TrimRight(strings.TrimSpace(base), "/")
}

// pageRoute is the path a knowledge page is read at, under the deployment's
// public address. It is the one place the address is composed, so both sinks
// that write a page hand back the same one. The "/portal" head is the portal
// app's base path (ui/vite.config.ts) and the rest is the route its own router
// matches (ui/src/components/layout/AppShell.tsx), which is the same shape the
// asset and collection addresses this platform hands back are built on.
const pageRoute = "/portal/knowledge/pages/"

// pagePortalURL is where a person reads the page this promotion wrote. It is
// empty when the deployment declared no public portal address.
//
// A page id addresses it, not the slug: the id is what the page keeps through a
// rename, and a built-in page's id differs per deployment. The route resolves
// either (a slug is what the platform's own shipped text names a page by), so a
// caller holding only a slug is not stuck; the address handed back names the id
// because that is the one that cannot go stale.
func (t *Toolkit) pagePortalURL(pageID string) string {
	if t.portalBaseURL == "" || pageID == "" {
		return ""
	}
	return t.portalBaseURL + pageRoute + pageID
}

// promoteToPage promotes a business_knowledge / operational_rule capture into a
// canonical knowledge page (find-or-create by slug), recording a changeset for
// audit + rollback parity with the catalog path and marking the source insights
// applied.
func (t *Toolkit) promoteToPage(ctx context.Context, input applyKnowledgeInput) (*mcp.CallToolResult, any, error) {
	if t.pageWriter == nil {
		return toolkit.ErrorResult(errNoPageWriter), nil, nil
	}
	if input.Page == nil {
		return toolkit.ErrorResult("page object (slug, title, body) is required for sink=knowledge_page"), nil, nil
	}
	target, err := t.pageTargetOf(ctx, *input.Page)
	if err != nil {
		return pageErrorResult(err), nil, nil
	}
	page, existing := &target.page, target.existing
	input.Page = page

	// Mis-routing guard: every source insight must be page-class. This also
	// collects the references the source insights carried, so they survive
	// promotion onto the page instead of being dropped (#664).
	originClass, entityURNs, err := t.collectPageInsightRefs(ctx, input.InsightIDs)
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}

	// Parse the caller's explicit references (independent of body text, #690). A
	// malformed or cross-namespace reference is a clean client error here rather
	// than a silently dropped citation.
	explicitRefs, err := t.parsePageReferences(ctx, page.References)
	if err != nil {
		return toolkit.ErrorResult("invalid page reference: " + err.Error()), nil, nil
	}

	// Create-time duplicate gate (#705): on a slug miss, block a near-duplicate
	// create and return the candidate pages to consolidate against, unless the
	// caller passed force_new. Runs before the confirmation gate so the agent
	// resolves the duplicate question first.
	candidates, err := t.duplicateCandidates(ctx, *page, existing)
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	if len(candidates) > 0 {
		return toolkit.JSONResultTyped(map[string]any{
			"duplicate_blocked": true,
			"candidates":        candidates,
			fieldMessage: "A similar knowledge page already exists. Prefer updating existing knowledge over creating a duplicate: " +
				"re-apply with a candidate's slug to consolidate onto that page (a candidate marked builtin is the platform's " +
				"own read-only documentation and cannot be consolidated onto), or set page.force_new: true to create a " +
				"separate page anyway.",
		})
	}

	if t.requireConfirmation && !input.Confirm {
		out := map[string]any{
			"confirmation_required": true,
			"slug":                  page.Slug,
			fieldMessage:            "Set confirm: true to promote this knowledge to a page.",
		}
		if target.patch != nil {
			maps.Copy(out, textpatch.PatchFields(*target.patch, false))
		}
		return toolkit.JSONResultTyped(out)
	}

	appliedBy := authorFromContext(ctx)

	// Prepare the references that will land on the page (#690), all resolved BEFORE
	// any write: the explicit references[] are hard-validated (a missing target
	// rejects the apply, the caller can fix the payload), while insight-carried and
	// inline body references are filtered to those that still exist (a stale one is
	// skipped, not fatal, so a typo in prose or a deleted entity cannot block the
	// page or leave it partially written).
	plan, err := t.preparePageRefs(ctx, *page, entityURNs, explicitRefs, appliedBy)
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}

	tags := tagsWithOrigin(page.Tags, originClass)
	prom, err := t.applyPagePromotion(ctx, pageWrite{
		input: *page, tags: tags, appliedBy: appliedBy, existing: existing,
	}, plan)
	if err != nil {
		return pageErrorResult(err), nil, nil
	}
	prom.patch = target.patch

	return t.recordPageChangesetAndMarkApplied(ctx, input, prom, appliedBy)
}

// duplicateCandidates runs the create-time dedup gate (#705) and returns the
// existing pages a promotion would duplicate. It returns no candidates (so the
// promotion proceeds) when force_new is set, the gate is disabled or has no real
// embedding provider, or the slug already exists (a slug hit is an update, which
// the find-or-create path already consolidates, not a create). Only a genuine
// store lookup failure returns an error.
func (t *Toolkit) duplicateCandidates(ctx context.Context, page pagePromotionInput, existing *knowledgepage.Page) ([]knowledgepage.DedupCandidate, error) {
	// existing != nil means the slug resolves to a live page: this is an update (the
	// find-or-create consolidation), not a guarded create.
	if page.ForceNew || t.pageGuards.DedupThreshold <= 0 || existing != nil {
		return nil, nil
	}
	// Embed the candidate over IndexChunks (title+body+tags, split to the provider's
	// input budget), the same composition the stored page chunks use, so the query
	// vectors live in the same space (#705) and a candidate larger than the budget is
	// compared in full rather than by its head alone (#1242).
	emb := knowledgepage.CandidateEmbeddings(ctx, t.embeddingProv, page.Title, page.Body, page.Tags)
	candidates, err := knowledgepage.NearDuplicatePages(ctx, t.pageWriter, emb, t.pageGuards.DedupThreshold)
	if err != nil {
		return nil, fmt.Errorf("checking for duplicate pages: %w", err)
	}
	return candidates, nil
}

// lookupExistingPage returns the live page for a slug, or (nil, nil) when none
// exists, so a promotion does one slug lookup feeding both the dedup gate and the
// find-or-create write (#705). A real store failure is returned.
func (t *Toolkit) lookupExistingPage(ctx context.Context, slug string) (*knowledgepage.Page, error) {
	existing, err := t.pageWriter.GetBySlug(ctx, slug)
	switch {
	case err == nil:
		return existing, nil
	case errors.Is(err, knowledgepage.ErrNotFound):
		// (nil, nil) is the "no such page, proceed to create" signal; a live page is
		// never nil, so the absence is unambiguous.
		return nil, nil //nolint:nilnil // nil page + nil error means "not found, create path"
	default:
		return nil, fmt.Errorf("looking up knowledge page by slug: %w", err)
	}
}

// pageRefPlan is the reference set to write for a promotion (#690). promoted holds
// the explicit references[] merged with the insight-carried references, both written
// first so a target also mentioned in the body is held as a durable promoted
// reference; inline holds the body-scanned references (filtered to those that exist).
type pageRefPlan struct {
	promoted []knowledgepage.EntityRef // explicit references[] + insight-carried refs (written first)
	inline   []knowledgepage.EntityRef // existing references scanned from the body
	// dropped is the de-duplicated set of insight-carried and inline-body reference
	// URNs that did not land on the page (#696), reported on the apply response so an
	// agent learns a citation did not attach. It covers both ways a reference is lost:
	// the existence filter removed it (deleted target), or it was an insight-carried
	// reference that could not be parsed into a citable ref at all (a non-citable
	// per-user mcp:memory:/mcp:insight: ref, or a malformed token). Explicit
	// references[] are never here: a missing explicit target is a hard error before
	// any filtering runs.
	dropped []string
	// attached is the count of distinct reference targets this apply writes onto the
	// page (the promoted and inline sets, de-duplicated), so an agent can reconcile
	// intended vs landed (#696).
	attached int
}

// preparePageRefs builds the reference plan for a promotion before any page write
// (#690). The caller's explicit references[] are existence-checked and a miss is a
// hard error (the caller can fix the payload, and the list is bounded by the
// maxPageReferences cap). Insight-carried references and inline body references are
// filtered to those that still exist, so a stale one (a deleted entity, or a typo in
// prose) is skipped rather than blocking the promotion or FK-failing the inline
// reconcile after the page is written. Explicit and insight references are attached
// as source=promoted and written first, so a target also mentioned in the body is
// stored as a durable promoted reference rather than a body-only inline one.
func (t *Toolkit) preparePageRefs(ctx context.Context, page pagePromotionInput, entityURNs []string, explicit []knowledgepage.EntityRef, appliedBy string) (pageRefPlan, error) {
	if len(explicit) > 0 {
		if err := t.pageWriter.ValidateRefTargets(ctx, explicit); err != nil {
			return pageRefPlan{}, fmt.Errorf("validating page references: %w", err)
		}
	}

	insightRefs, err := t.pageWriter.FilterExistingRefTargets(ctx, promotedRefsFromURNs(entityURNs))
	if err != nil {
		return pageRefPlan{}, fmt.Errorf("filtering insight references: %w", err)
	}

	// Filter the body's inline references to those that exist, so a stale token
	// in prose is skipped rather than FK-failing the inline reconcile after the
	// page is written.
	inlineWant := knowledgepage.ScanBodyRefs(page.Body)
	inline, err := t.pageWriter.FilterExistingRefTargets(ctx, inlineWant)
	if err != nil {
		return pageRefPlan{}, fmt.Errorf("filtering inline references: %w", err)
	}

	// Merge explicit + insight references into one promoted set, de-duplicated by
	// target so a target cited both ways is written once. `landed` accumulates the
	// URN of every reference this apply writes (promoted, then inline below), so its
	// size is the attached count and its membership tells droppedRefURNs what did not
	// land.
	promoted := make([]knowledgepage.EntityRef, 0, len(explicit)+len(insightRefs))
	landed := make(map[string]struct{}, len(explicit)+len(insightRefs))
	for _, group := range [][]knowledgepage.EntityRef{explicit, insightRefs} {
		for i := range group {
			if _, dup := landed[group[i].URN()]; dup {
				continue
			}
			landed[group[i].URN()] = struct{}{}
			group[i].CreatedBy = appliedBy
			promoted = append(promoted, group[i])
		}
	}
	for i := range inline {
		landed[inline[i].URN()] = struct{}{}
	}

	return pageRefPlan{
		promoted: promoted,
		inline:   inline,
		dropped:  droppedRefURNs(entityURNs, inlineWant, landed),
		attached: len(landed),
	}, nil
}

// droppedRefURNs returns the de-duplicated reference URNs that did not land on the
// page (#696), given the set of URNs that did (`landed`). It reports two kinds of
// loss: an insight-carried URN that promotedRefsFromURNs could not parse into a
// citable ref (a non-citable per-user mcp:memory:/mcp:insight: ref, or a malformed
// token) and so never reached the existence filter, and any insight-carried or
// inline-body reference the existence filter removed because its target is gone. An
// insight URN is matched in its parsed (canonical) form when it parses, falling
// back to the raw string the insight carried, so a parse failure is still reported.
// Explicit references[] are not considered here: a missing explicit target is a
// hard error before any of this runs.
func droppedRefURNs(insightURNs []string, inlineWant []knowledgepage.EntityRef, landed map[string]struct{}) []string {
	var dropped []string
	seen := make(map[string]struct{})
	add := func(urn string) {
		if urn == "" {
			return
		}
		if _, ok := landed[urn]; ok {
			return
		}
		if _, dup := seen[urn]; dup {
			return
		}
		seen[urn] = struct{}{}
		dropped = append(dropped, urn)
	}
	for _, urn := range insightURNs {
		key := urn
		if ref, pErr := knowledgepage.ParseCitableRef(urn); pErr == nil {
			key = ref.URN()
		}
		add(key)
	}
	for i := range inlineWant {
		add(inlineWant[i].URN())
	}
	return dropped
}

// pagePromotion holds the result of writing the page, for changeset recording.
type pagePromotion struct {
	pageID     string
	slug       string
	changeType string // changeCreatePage | changeUpdatePage
	prev       map[string]any
	next       map[string]any
	after      pageSnapshot      // the page as written; next is it with its references
	dropped    []string          // insight-carried / inline references dropped as non-existent (#696)
	attached   int               // distinct references this apply attached to the page (#696)
	patch      *textpatch.Result // the edits that made the page's body, nil for a whole body (#2917)
}

// pageWrite carries the resolved inputs for a page promotion write. existing is the
// live page for input.Slug (nil for a create), fetched once by promoteToPage (#705)
// so the find-or-create write and the dedup gate share one slug lookup rather than
// each issuing its own.
type pageWrite struct {
	input     pagePromotionInput
	tags      []string
	appliedBy string
	existing  *knowledgepage.Page
}

// applyPagePromotion find-or-creates the page by slug, writes the prepared
// reference plan onto it, and returns the before/after images for the changeset.
//
// Atomicity (#690): every caller-controlled reference is existence-validated by
// preparePageRefs BEFORE this runs, so a bad citation rejects the promotion before
// any write rather than leaving a partial page. The page write, reference writes,
// and changeset record of a single page are still separate operations, so a
// transient store failure mid-sequence can leave a written page; the reference
// writes use ON CONFLICT DO NOTHING and re-applying the same slug is idempotent.
// A list of targets writes them all in one transaction (apply_list.go).
func (t *Toolkit) applyPagePromotion(ctx context.Context, w pageWrite, plan pageRefPlan) (*pagePromotion, error) {
	prom, err := t.writePage(ctx, w)
	if err != nil {
		return nil, err
	}
	if err := t.attachPageRefs(ctx, prom, plan); err != nil {
		return nil, err
	}
	return prom, nil
}

// writePage creates or updates the page, without its references.
func (t *Toolkit) writePage(ctx context.Context, w pageWrite) (*pagePromotion, error) {
	if w.existing != nil {
		return t.updatePromotedPage(ctx, w)
	}
	id := knowledgepage.NewID()
	if iErr := t.pageWriter.Insert(ctx, knowledgepage.Page{
		ID: id, Slug: w.input.Slug, Title: w.input.Title, Summary: w.input.Summary, Body: w.input.Body,
		Tags: w.tags, CreatedBy: w.appliedBy, CreatedEmail: w.appliedBy,
	}); iErr != nil {
		return nil, fmt.Errorf("creating knowledge page: %w", iErr)
	}
	return &pagePromotion{
		pageID: id, slug: w.input.Slug, changeType: changeCreatePage,
		prev:  pageImageWithRefs(pageSnapshot{}),
		after: pageSnapshot{title: w.input.Title, summary: w.input.Summary, body: w.input.Body, tags: w.tags, version: 1},
	}, nil
}

// updatePromotedPage consolidates a promotion onto an existing page (a new version),
// snapshotting the before-image first so the changeset records the prior content.
func (t *Toolkit) updatePromotedPage(ctx context.Context, w pageWrite) (*pagePromotion, error) {
	existing := w.existing
	producedVersion := existing.CurrentVersion + 1
	prevURNs, err := t.pageEntityURNs(ctx, existing.ID)
	if err != nil {
		return nil, err
	}
	prev := pageImageWithRefs(pageSnapshot{existing.Title, existing.Summary, existing.Body, existing.Tags, existing.CurrentVersion, prevURNs})
	if uErr := t.pageWriter.Update(ctx, existing.ID, knowledgepage.Update{
		Title: &w.input.Title, Summary: &w.input.Summary, Body: &w.input.Body, Tags: &w.tags,
		UpdatedBy: w.appliedBy, ChangeSummary: pageChangeSummary(w.input), BaseVersion: w.input.BaseVersion,
	}); errors.Is(uErr, knowledgepage.ErrVersionMoved) {
		return nil, stalePage(textpatch.ConcurrentWriteError())
	} else if uErr != nil {
		return nil, fmt.Errorf("updating knowledge page: %w", uErr)
	}
	return &pagePromotion{
		pageID: existing.ID, slug: w.input.Slug, changeType: changeUpdatePage,
		prev: prev,
		after: pageSnapshot{
			title: w.input.Title, summary: w.input.Summary, body: w.input.Body, tags: w.tags, version: producedVersion,
		},
	}, nil
}

// attachPageRefs writes a written page's references and completes its
// after-image with them.
func (t *Toolkit) attachPageRefs(ctx context.Context, prom *pagePromotion, plan pageRefPlan) error {
	urns, err := t.writePageRefs(ctx, prom.pageID, plan)
	if err != nil {
		return err
	}
	prom.after.entityURNs = urns
	prom.next = pageImageWithRefs(prom.after)
	prom.dropped, prom.attached = plan.dropped, plan.attached
	return nil
}

// writePageRefs writes the prepared reference plan onto a page: the promoted
// references (explicit references[] plus insight-carried refs) are unioned first
// (idempotent ON CONFLICT DO NOTHING), then the page's source=inline references are
// reconciled from the body. Writing promoted first means a target cited both
// explicitly and inline is held as a durable promoted reference; the inline insert
// for that target is then a no-op, not a competing row. It returns the page's
// promoted-reference URNs for the changeset image, so a rollback restores them.
// CreatedBy is already stamped by preparePageRefs.
func (t *Toolkit) writePageRefs(ctx context.Context, pageID string, plan pageRefPlan) ([]string, error) {
	if len(plan.promoted) > 0 {
		if err := t.pageWriter.AddEntityRefs(ctx, pageID, plan.promoted); err != nil {
			return nil, fmt.Errorf("attaching page references: %w", err)
		}
	}
	// Reconcile the body's inline references (#678), identical to the portal save
	// path and rollback. A target already attached as promoted conflicts here and
	// stays promoted.
	if err := t.pageWriter.ReplaceEntityRefsBySource(ctx, pageID, knowledgepage.RefSourceInline, plan.inline); err != nil {
		return nil, fmt.Errorf("reconciling inline page references: %w", err)
	}
	return t.pageEntityURNs(ctx, pageID)
}

// pageEntityURNs returns the serialized URNs of the page's promoted references
// (every type), for the changeset before/after image.
func (t *Toolkit) pageEntityURNs(ctx context.Context, pageID string) ([]string, error) {
	refs, err := t.pageWriter.ListEntityRefs(ctx, pageID)
	if err != nil {
		return nil, fmt.Errorf("listing page references: %w", err)
	}
	var urns []string
	for _, r := range refs {
		if r.Source == knowledgepage.RefSourcePromoted {
			urns = append(urns, r.URN())
		}
	}
	return urns, nil
}

// parsePageReferences parses the caller's explicit reference strings (#690) into
// EntityRefs attached by the promotion. They carry source=promoted, the same as
// references carried from a source insight: both are part of what this apply
// attaches, so both are recorded in the changeset and undone by a rollback, and
// neither collides with a human's source=manual picker references. Unlike the body
// scan, which silently skips an unparseable token, an explicit reference that does
// not parse (or crosses the urn:/mcp: namespaces) is a clean error so the caller
// learns the citation was rejected rather than silently dropped.
//
// A page is named by its id or its slug, as fetch takes it, and stored by id.
func (t *Toolkit) parsePageReferences(ctx context.Context, raw []string) ([]knowledgepage.EntityRef, error) {
	refs := make([]knowledgepage.EntityRef, 0, len(raw))
	for _, s := range raw {
		// ParseCitableRef, not ParseEntityRef: a personal-memory reference parses and
		// is fetchable but is rejected here, since it cannot be cited on a shared page
		// (#699).
		ref, err := knowledgepage.ParseCitableRef(s)
		if err != nil {
			return nil, fmt.Errorf("reference %q: %w", s, err)
		}
		if err := t.pageRefID(ctx, &ref); err != nil {
			return nil, fmt.Errorf("reference %q: %w", s, err)
		}
		ref.Source = knowledgepage.RefSourcePromoted
		refs = append(refs, ref)
	}
	return refs, nil
}

// promotedRefsFromURNs parses serialized references into promoted EntityRefs.
// An unparseable or non-citable reference is skipped. This carries every
// citable reference type an insight holds onto the page (#664); a personal
// memory reference an insight might carry is dropped here, since memory is not
// citable on a shared page (#699).
func promotedRefsFromURNs(urns []string) []knowledgepage.EntityRef {
	refs := make([]knowledgepage.EntityRef, 0, len(urns))
	for _, urn := range urns {
		ref, err := knowledgepage.ParseCitableRef(urn)
		if err != nil {
			continue
		}
		ref.Source = knowledgepage.RefSourcePromoted
		refs = append(refs, ref)
	}
	return refs
}

// recordPageChangesetAndMarkApplied records the promotion changeset (target
// "kp:<slug>") and marks the source insights applied, mirroring
// recordCatalogChangeset for the catalog path.
func (t *Toolkit) recordPageChangesetAndMarkApplied(ctx context.Context, input applyKnowledgeInput, prom *pagePromotion, appliedBy string) (*mcp.CallToolResult, any, error) {
	csID, err := generateID()
	if err != nil {
		return toolkit.ErrorResult("internal error generating changeset ID"), nil, nil
	}
	insightIDs := input.InsightIDs
	if insightIDs == nil {
		insightIDs = []string{}
	}
	cs := Changeset{
		ID:               csID,
		TargetURN:        pageTargetPrefix + prom.slug,
		ChangeType:       prom.changeType,
		PreviousValue:    prom.prev,
		NewValue:         prom.next,
		SourceInsightIDs: insightIDs,
		AppliedBy:        appliedBy,
	}
	if err := t.changesetStore.InsertChangeset(ctx, cs); err != nil {
		return toolkit.ErrorResult("failed to record changeset: " + err.Error()), nil, nil
	}
	for _, insID := range insightIDs {
		if err := t.store.MarkApplied(ctx, insID, appliedBy, csID); err != nil {
			slog.Warn("knowledge: failed to mark insight applied",
				"insight_id", insID, "changeset_id", csID, "error", err)
		}
	}

	action := "updated"
	if prom.changeType == changeCreatePage {
		action = "created"
	}
	msg := fmt.Sprintf("Knowledge page %s.", action)
	// Where the page is read, named in the message as well as the payload,
	// because the caller's next act is to tell a person where it is and the
	// message is what they repeat (#1696). Composing an address from the slug
	// instead produced a link that opened nothing.
	portalURL := t.pagePortalURL(prom.pageID)
	if portalURL != "" {
		msg += " Read it at " + portalURL + "."
	}
	msg += fmt.Sprintf(" Roll back with action=rollback changeset_id=%s.", csID)
	result := map[string]any{
		"changeset_id":            csID,
		"page_id":                 prom.pageID,
		"slug":                    prom.slug,
		"action":                  action,
		"insights_marked_applied": len(insightIDs),
		// A page promotion reverts through the page sink, so it is always structurally
		// revertible; carry the same `revertible` field the catalog apply path and
		// list_changesets expose so the contract is uniform across apply responses (#922).
		"revertible": true,
		// references_attached is always present (a count, 0 when this apply attached
		// none) so a consumer can read it unconditionally.
		"references_attached": prom.attached,
		pageFieldVersion:      prom.next[pageFieldVersion],
	}
	if prom.patch != nil {
		maps.Copy(result, textpatch.PatchFields(*prom.patch, false))
	}
	if portalURL != "" {
		result["portal_url"] = portalURL
	}
	// Surface references that did not land (#696): an insight-carried or inline-body
	// citation that could not be attached (target deleted, or a non-citable / malformed
	// insight-carried ref) is dropped so it cannot block the promotion, but the agent
	// must be told so it can fix the payload or the prose.
	if len(prom.dropped) > 0 {
		result["references_dropped"] = prom.dropped
		msg += fmt.Sprintf(" Note: %d cited reference(s) did not resolve and were not attached (see references_dropped).", len(prom.dropped))
	}
	// Oversized-page soft signal (#705 Part B): non-blocking; the write already
	// succeeded. Suggests splitting a large page into focused, cross-linked sub-pages.
	if input.Page != nil {
		if suggestion, ok := knowledgepage.SplitSuggestion(input.Page.Body, t.pageGuards.OversizeBytes, t.pageGuards.OversizeSections); ok {
			result["split_suggestion"] = suggestion
			msg += " " + suggestion + "."
		}
	}
	result[fieldMessage] = msg
	return toolkit.JSONResultTyped(result)
}

// collectPageInsightRefs fetches each source insight and gathers the references
// it carried so they survive promotion onto the page (#664), returning the last
// source insight's class as a non-binding origin tag. Empty insight_ids is
// allowed (a curator authoring a page directly). It does not gate by sink-class:
// the destination is the sink chosen at apply, suggested by whether the insight
// is entity-anchored, not frozen at capture (#686).
func (t *Toolkit) collectPageInsightRefs(ctx context.Context, insightIDs []string) (origin string, entityURNs []string, err error) {
	seen := map[string]struct{}{}
	for _, id := range insightIDs {
		ins, gErr := t.store.Get(ctx, id)
		if gErr != nil {
			return "", nil, fmt.Errorf("insight %s not found", id)
		}
		origin = ins.SinkClass
		// Collect the references the insight carried so they survive promotion
		// onto the page (#664). De-duped across all source insights.
		for _, urn := range insightReferenceURNs(ins) {
			if urn == "" {
				continue
			}
			if _, dup := seen[urn]; dup {
				continue
			}
			seen[urn] = struct{}{}
			entityURNs = append(entityURNs, urn)
		}
	}
	return origin, entityURNs, nil
}

// insightReferenceURNs returns the serialized reference URNs an insight carries:
// its entity_urns plus the mcp: references mentioned inline in its
// text. These are carried onto the page on promotion (and by the backfill), so an
// insight's references of every type survive synthesis into a knowledge page.
func insightReferenceURNs(ins *Insight) []string {
	urns := make([]string, 0, len(ins.EntityURNs))
	urns = append(urns, ins.EntityURNs...)
	for _, ref := range knowledgepage.ScanBodyRefs(ins.InsightText) {
		urns = append(urns, ref.URN())
	}
	return urns
}

// validatePagePromotion checks the caller-supplied page payload.
func validatePagePromotion(p pagePromotionInput) string {
	if strings.TrimSpace(p.Slug) == "" {
		return "page.slug is required for sink=knowledge_page"
	}
	if strings.TrimSpace(p.Title) == "" {
		return "page.title is required for sink=knowledge_page"
	}
	if strings.TrimSpace(p.Body) == "" {
		return "page.body is required for sink=knowledge_page"
	}
	// Rune-based to match the REST handler (a multi-byte title must obey the same
	// character limit on both write paths).
	if utf8.RuneCountInString(p.Slug) > maxPageSlugLen {
		return fmt.Sprintf("page.slug exceeds %d characters", maxPageSlugLen)
	}
	if utf8.RuneCountInString(p.Title) > maxPageTitleLen {
		return fmt.Sprintf("page.title exceeds %d characters", maxPageTitleLen)
	}
	if utf8.RuneCountInString(p.Summary) > maxPageSummaryLen {
		return fmt.Sprintf("page.summary exceeds %d characters", maxPageSummaryLen)
	}
	if len(p.Body) > maxPageBodyLen {
		return fmt.Sprintf("page.body exceeds %d bytes", maxPageBodyLen)
	}
	if len(p.References) > maxPageReferences {
		return fmt.Sprintf("page.references exceeds %d entries", maxPageReferences)
	}
	return ""
}

// tagsWithOrigin appends the origin sink-class as a tag (deduped) so operational
// rules and business knowledge stay filterable on the page. A blank origin (no
// source insights) leaves tags unchanged.
func tagsWithOrigin(tags []string, origin string) []string {
	out := make([]string, 0, len(tags)+1)
	seen := make(map[string]bool, len(tags)+1)
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" || seen[tag] {
			continue
		}
		seen[tag] = true
		out = append(out, tag)
	}
	if origin != "" && !seen[origin] {
		out = append(out, origin)
	}
	return out
}

// intFromMap reads an int from a JSONB-roundtripped changeset value (numbers
// decode to float64).
func intFromMap(m map[string]any, key string) int {
	switch v := m[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	default:
		return 0
	}
}

// strsFromMap reads a string slice from a changeset value map (JSONB arrays
// decode to []any).
func strsFromMap(m map[string]any, key string) []string {
	out := []string{}
	switch v := m[key].(type) {
	case []string:
		return v
	case []any:
		for _, e := range v {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

// pageSnapshot is the page state captured in a changeset before/after image.
type pageSnapshot struct {
	title, summary, body string
	tags                 []string
	version              int
	entityURNs           []string
}

// pageImageWithRefs renders a page before/after snapshot for a changeset value,
// including the page's promoted references so a rollback can restore them
// (#664).
func pageImageWithRefs(s pageSnapshot) map[string]any {
	return map[string]any{
		pageFieldTitle:      s.title,
		pageFieldSummary:    s.summary,
		pageFieldBody:       s.body,
		pageFieldTags:       s.tags,
		pageFieldVersion:    s.version,
		pageFieldEntityURNs: s.entityURNs,
	}
}
