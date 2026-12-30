package knowledge

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// SourceKnowledgePages is the provenance label for knowledge-page hits.
const SourceKnowledgePages = "knowledge_pages"

// PageSearcher is what the provider needs from the knowledge-page store:
// relevance search over page content (the text path) and the reverse lookup of the
// pages that reference an entity (the entity path, #634). Declared locally so the
// provider depends on the capability and tests can supply a fake.
type PageSearcher interface {
	Search(ctx context.Context, q knowledgepage.SearchQuery) ([]knowledgepage.ScoredPage, error)
	ListPagesReferencing(ctx context.Context, ref knowledgepage.EntityRef) ([]knowledgepage.PageRef, error)
	// Get reads one page by id (the other half of search: a hit's reference
	// dereferenced to the full body). Returns knowledgepage.ErrNotFound for a
	// missing id.
	Get(ctx context.Context, id string) (*knowledgepage.Page, error)
	// GetBySlug reads one live page by slug, the fallback that makes a page
	// referenceable from shipped text: a built-in page's row id is generated per
	// deployment at reconcile time, so only its slug is stable across them
	// (#1476). Returns knowledgepage.ErrNotFound for a missing or deleted slug.
	GetBySlug(ctx context.Context, slug string) (*knowledgepage.Page, error)
	// List returns the offset/limit page of live pages plus the total live-page
	// count, ordered deterministically, for exhaustive enumeration (#695).
	List(ctx context.Context, filter knowledgepage.Filter) ([]knowledgepage.Page, int, error)
	// ListEntityRefs returns the references a page declares (the pages and entities
	// it links to), so a fetch can surface the page's outbound graph edges (#705).
	ListEntityRefs(ctx context.Context, pageID string) ([]knowledgepage.EntityRef, error)
}

// PagesProvider exposes the platform's canonical knowledge pages (the
// internal-knowledge home for business/domain ontology) to the router. Pages are
// org-shared, so this provider is shared: it is queried for every request and
// needs no caller identity, and it never holds per-user records.
type PagesProvider struct {
	searcher PageSearcher
	// opens decides which of a page's references a fetch caller is shown; nil
	// shows none of the kinds it judges (ReferenceOpener).
	opens ReferenceOpener
	// portalBase is the deployment's public portal address, for the
	// portal_url a hit and a fetched page carry (#3143); "" sets none.
	portalBase string
}

// ReferenceOpener reports whether a caller may open what one of a page's
// references names, by the rule that thing's own surfaces apply: an asset to
// its owner, an administrator and the people it is shared with, a collection
// likewise, a prompt by its visibility, a resource by the resource scopes
// (#2028). The portal's references route applies the same rules, so fetch and
// the portal show one reader the same list.
type ReferenceOpener func(ctx context.Context, ref knowledgepage.EntityRef, caller Caller) bool

// SetReferenceOpener wires the rule a fetched page's references are judged by.
func (p *PagesProvider) SetReferenceOpener(opens ReferenceOpener) { p.opens = opens }

// SetPortalBase wires the public portal address a page's portal_url is
// built on: a project's page opens inside its project (#3143).
func (p *PagesProvider) SetPortalBase(base string) { p.portalBase = base }

// judged reports whether a reference names something a reader may be denied:
// the kinds the portal withholds from a reader who cannot open them. A page,
// a script and a catalog entity are readable by everyone signed in.
func judged(targetType string) bool {
	switch targetType {
	case knowledgepage.RefTargetAsset, knowledgepage.RefTargetCollection,
		knowledgepage.RefTargetPrompt, knowledgepage.RefTargetResource:
		return true
	}
	return false
}

// NewKnowledgePagesProvider builds the knowledge-pages provider over a searcher.
func NewKnowledgePagesProvider(searcher PageSearcher) *PagesProvider {
	return &PagesProvider{searcher: searcher}
}

// Name returns the provenance label.
func (*PagesProvider) Name() string { return SourceKnowledgePages }

// Scope marks knowledge pages shared (global canonical knowledge, always queried).
func (*PagesProvider) Scope() Scope { return ScopeShared }

// Search returns knowledge pages matching the query: the pages that REFERENCE each
// requested entity (the entity path, via the reverse lookup) plus the pages relevant
// to the intent (the text path, ranked over title/body/tags), merged and de-duplicated
// by page id. So an entity-keyed search surfaces "the knowledge about this entity",
// not just text matches (#634).
func (p *PagesProvider) Search(ctx context.Context, q Query) ([]Hit, error) {
	return mergeArms(ctx, q, p.searchByEntity, p.searchByText)
}

// searchByEntity returns the knowledge pages that reference each requested entity
// URN (the reverse lookup). A URN that does not parse as a reference, or that no
// page references, is skipped rather than failing the search.
func (p *PagesProvider) searchByEntity(ctx context.Context, q Query, seen map[string]bool) []Hit {
	var hits []Hit
	for _, urn := range q.EntityURNs {
		ref, err := knowledgepage.ParseEntityRef(urn)
		if err != nil {
			continue
		}
		pages, err := p.searcher.ListPagesReferencing(ctx, ref)
		if err != nil {
			slog.Debug("knowledge-page reverse lookup skipped", "urn", urn, "error", err)
			continue
		}
		for _, pg := range pages {
			if seen[pg.ID] {
				continue
			}
			seen[pg.ID] = true
			hits = append(hits, Hit{
				Text:       knowledgePageRefHitText(pg),
				Source:     SourceKnowledgePages,
				Ref:        pg.ID,
				Score:      entityMatchScore,
				EntityURNs: []string{urn},
				Reference:  knowledgepage.PageReference(pg.ID),
			})
		}
	}
	return hits
}

// searchByText returns knowledge pages relevant to the intent, ranked over page
// content. A query with no intent yields nothing.
func (p *PagesProvider) searchByText(ctx context.Context, q Query, seen map[string]bool) ([]Hit, error) {
	if q.Intent == "" {
		return nil, nil
	}

	scored, err := p.searcher.Search(ctx, knowledgepage.SearchQuery{
		QueryText: q.Intent,
		Embedding: q.Embedding,
		Limit:     q.Limit,
	})
	if err != nil {
		return nil, fmt.Errorf("knowledge page search: %w", err)
	}

	hits := make([]Hit, 0, len(scored))
	for i := range scored {
		if tooFar(q, scored[i].MeaningOnly, scored[i].Score) {
			continue
		}
		if seen[scored[i].Page.ID] {
			continue
		}
		seen[scored[i].Page.ID] = true
		hits = append(hits, Hit{
			Text:      knowledgePageHitText(scored[i].Page),
			Source:    SourceKnowledgePages,
			Ref:       scored[i].Page.ID,
			Score:     scored[i].Score,
			Match:     matchedBy(scored[i].MeaningOnly),
			Names:     []string{scored[i].Page.Title},
			Reference: knowledgepage.PageReference(scored[i].Page.ID),
			PortalURL: knowledgepage.PagePortalURL(p.portalBase, scored[i].Page.ProjectID, scored[i].Page.ID),
		})
	}
	return hits, nil
}

// Fetch dereferences an mcp:knowledge_page:<key> reference to the page's full body
// (#694), the consumer the search snippet was built to anticipate ("a hit conveys
// what the page covers without a fetch"). It owns only the knowledge-page reference
// form; any other reference is declined (owned=false) so the Router tries the next
// provider. A missing key, or a soft-deleted page, is ErrNotFound: a page-handler
// Get returns soft-deleted rows (it is the editor's undelete path), so the live
// read must filter them exactly as the portal HTTP handler does.
func (p *PagesProvider) Fetch(ctx context.Context, ref string, caller Caller) (*Document, bool, error) {
	parsed, err := knowledgepage.ParseEntityRef(ref)
	if err != nil || parsed.TargetType != knowledgepage.RefTargetKnowledgePage {
		// Not a knowledge-page reference: decline so the Router tries the next provider.
		return nil, false, nil //nolint:nilerr // a non-page reference is a decline, not a failure
	}
	page, err := p.readPage(ctx, parsed.RefPageID)
	if err != nil {
		return nil, true, err
	}
	refs, withheld := p.outboundRefs(ctx, page.ID, caller)
	return &Document{
		Reference:          ref,
		Source:             SourceKnowledgePages,
		Title:              page.Title,
		Slug:               page.Slug,
		Version:            page.CurrentVersion,
		PortalURL:          knowledgepage.PagePortalURL(p.portalBase, page.ProjectID, page.ID),
		Body:               page.Body,
		References:         refs,
		ReferencesWithheld: withheld,
	}, true, nil
}

// readPage resolves the key a knowledge-page reference carries: by id first,
// then by slug when no row holds that id. The slug read is what lets shipped
// text name a page at all, since a built-in page's row id is generated per
// deployment at reconcile time and differs everywhere (#1476). The order is the
// contract: an id read is never shadowed by a slug read, so a page whose slug
// happens to equal another page's id still resolves as the id it was asked for,
// and a soft-deleted page the id read found is not-found rather than a reason to
// go looking for a different page under the same key.
func (p *PagesProvider) readPage(ctx context.Context, key string) (*knowledgepage.Page, error) {
	page, err := p.searcher.Get(ctx, key)
	if errors.Is(err, knowledgepage.ErrNotFound) {
		page, err = p.searcher.GetBySlug(ctx, key)
	}
	if err != nil {
		if errors.Is(err, knowledgepage.ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("getting knowledge page %s: %w", key, err)
	}
	if page == nil || page.DeletedAt != nil {
		return nil, ErrNotFound
	}
	return page, nil
}

// outboundRefs returns the page's declared references as fetchable graph edges
// (#705): the other pages and entities it links to, so an agent can deep-crawl
// deliberately rather than re-parsing the markdown body. It is best-effort: a
// listing error degrades to no edges rather than failing the fetch, since the body
// is the primary content. A reference whose serialized form is empty (an
// unrecognized target type) is skipped. A reference to something the caller
// cannot open is left out and counted, so its id is not handed to a reader it
// was not shared with (#2028).
func (p *PagesProvider) outboundRefs(ctx context.Context, pageID string, caller Caller) (out []DocumentRef, withheld int) {
	refs, err := p.searcher.ListEntityRefs(ctx, pageID)
	if err != nil {
		slog.Debug("knowledge-page outbound refs skipped", "page_id", pageID, "error", err)
		return nil, 0
	}
	out = make([]DocumentRef, 0, len(refs))
	for i := range refs {
		urn := refs[i].URN()
		if urn == "" {
			continue
		}
		if judged(refs[i].TargetType) && (p.opens == nil || !p.opens(ctx, refs[i], caller)) {
			withheld++
			continue
		}
		// A catalog citation that names a connection is handed only to a
		// reader whose persona may reach it, the rule fetching it applies.
		if refs[i].TargetType == knowledgepage.RefTargetCatalog && !caller.allowsURN(urn) {
			withheld++
			continue
		}
		out = append(out, DocumentRef{Reference: urn, Type: refs[i].TargetType})
	}
	if len(out) == 0 {
		return nil, withheld
	}
	return out, withheld
}

// Browse enumerates knowledge pages in full (#695): the offset/limit page of live
// pages plus the total live-page count, with no relevance threshold, so an agent can
// page the whole corpus to audit or migrate it. Pages are org-shared, so no
// per-caller scope applies; the store's List excludes soft-deleted pages and orders
// by (updated_at DESC, id) - a deterministic total order whose unique id tiebreaker
// keeps pagination stable across pages even when timestamps collide, so a sweep
// neither skips nor double-returns a page of a fixed corpus. Each member carries the
// same Reference search emits, so a browse page feeds directly into fetch.
func (p *PagesProvider) Browse(ctx context.Context, q BrowseQuery) (BrowsePage, error) {
	pages, total, err := p.searcher.List(ctx, knowledgepage.Filter{Offset: q.Offset, Limit: q.Limit})
	if err != nil {
		return BrowsePage{}, fmt.Errorf("listing knowledge pages: %w", err)
	}
	hits := make([]Hit, 0, len(pages))
	for i := range pages {
		hits = append(hits, Hit{
			Text:      knowledgePageHitText(pages[i]),
			Source:    SourceKnowledgePages,
			Ref:       pages[i].ID,
			Reference: knowledgepage.PageReference(pages[i].ID),
			PortalURL: knowledgepage.PagePortalURL(p.portalBase, pages[i].ProjectID, pages[i].ID),
		})
	}
	return BrowsePage{Hits: hits, Total: total}, nil
}

// knowledgePageRefHitText renders a reverse-lookup page hit: its title, noting it
// is knowledge about the queried entity.
func knowledgePageRefHitText(pg knowledgepage.PageRef) string {
	return pg.Title
}

// knowledgePageHitText renders a page as a knowledge snippet: its title and its
// summary when present, so a hit conveys what the page covers without a fetch.
func knowledgePageHitText(page knowledgepage.Page) string {
	if page.Summary == "" {
		return page.Title
	}
	return strings.TrimSpace(page.Title + "\n" + page.Summary)
}
