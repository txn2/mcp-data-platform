package knowledge

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/memory"
	"github.com/txn2/mcp-data-platform/pkg/semantic"
)

// SourceCatalog is the provenance label for technical-catalog hits.
const SourceCatalog = "catalog"

// tableSearcher is the catalog capability the catalog provider needs: relevance
// search (text path) and exact entity lookup by table identifier (entity path).
// It matches semantic.Provider; declared locally so the provider depends on the
// capability and tests can supply a fake.
type tableSearcher interface {
	SearchTables(ctx context.Context, filter semantic.SearchFilter) ([]semantic.TableSearchResult, error)
	GetTableContext(ctx context.Context, table semantic.TableIdentifier) (*semantic.TableContext, error)
}

// CatalogIndexQuery is one ranking request against the platform's own index of
// catalog datasets. A non-nil Embedding selects hybrid ranking; a nil one
// selects the lexical fallback, so a query whose intent could not be embedded
// still ranks against the index rather than dropping it.
type CatalogIndexQuery struct {
	QueryText string
	Embedding []float32
	Limit     int
}

// CatalogIndexHit is one catalog dataset the platform's own index matched: the
// URN it is cited and fetched by, the text a search hit renders, and the
// index's own relevance score.
type CatalogIndexHit struct {
	URN         string
	Name        string
	Description string
	// Columns are the "name: description" lines of the columns the query's
	// words are in.
	Columns []string
	Score   float64
	// MeaningOnly is true for a dataset found by its meaning alone, whose text
	// does not hold the query's words.
	MeaningOnly bool
}

// CatalogIndexSearcher ranks the platform's own index of catalog dataset text
// (#1131). It is what makes a fact written into a dataset's description
// reachable from a topical query that shares none of its words: the catalog's
// own search matches words, so without it a fact applied to a description was
// discoverable only through the entity path. The index is an accelerator over
// the same corpus, never a second source of truth: every hit it produces is
// dereferenced against the catalog by reference.
//
// Implemented by the platform's catalog-dataset index; nil on a deployment with
// no database or with the index disabled, which leaves the catalog ranked by
// its own word search alone.
type CatalogIndexSearcher interface {
	SearchCatalogIndex(ctx context.Context, q CatalogIndexQuery) ([]CatalogIndexHit, error)
}

// CatalogProvider exposes the platform catalog's datasets to the router. It
// serves two query shapes: a relevance search on Intent and an exact
// entity-keyed lookup on EntityURNs that returns the catalog entity itself, so
// handing search a dataset reference surfaces its catalog entry alongside the
// reference-linked memory and insights. Fetching a dataset, and browsing a
// connection's catalog, are the native catalog provider's.
//
// It is shared: the catalog holds no per-user records, so it is queried for
// every request. Its entities are still connection-scoped (#1108): a dataset
// belongs to the connections that can serve its URN, and a caller whose persona
// is not granted any of them does not see it. A URN that maps to no connection
// stays visible — the mapping failed, not the permission check, and hiding on a
// guess would silently drop entities no connection claims.
//
// The catalog's search orders its results but returns no numeric score, so the
// provider derives a descending positional score from the result order;
// entity-keyed hits take the max score. The router's per-provider normalization
// then places these on the common scale.
type CatalogProvider struct {
	searcher tableSearcher
	index    CatalogIndexSearcher
}

// NewCatalogProvider builds the catalog provider over a catalog searcher.
func NewCatalogProvider(searcher tableSearcher) *CatalogProvider {
	return &CatalogProvider{searcher: searcher}
}

// SetIndexSearcher attaches the platform's own index of catalog dataset text to
// the text path (#1131). Nil (the default) leaves the text path ranked by the
// catalog's word search alone. Not safe for concurrent use with Search; call
// once at wiring time.
func (p *CatalogProvider) SetIndexSearcher(index CatalogIndexSearcher) {
	p.index = index
}

// Name returns the provenance label.
func (*CatalogProvider) Name() string { return SourceCatalog }

// Scope marks the catalog shared (global, always queried).
func (*CatalogProvider) Scope() Scope { return ScopeShared }

// Search returns catalog entities for the query: the entities named by
// EntityURNs (entity path) plus those relevant to Intent (text path), merged and
// de-duplicated by URN.
func (p *CatalogProvider) Search(ctx context.Context, q Query) ([]Hit, error) {
	return mergeArms(ctx, q, p.searchByEntity, p.searchByText)
}

// searchByEntity fetches the catalog entity for each requested URN (already
// lineage-expanded by the Router). A URN that does not parse as a dataset, or
// that the catalog cannot resolve, is skipped rather than failing the search:
// the entity set is probed across many (lineage-expanded) URNs, most of which
// legitimately have no catalog entry, so a miss must not blank the provider.
// Only entities the catalog actually holds yield a hit, so a URN that names
// nothing produces nothing. The catalog settles that itself: a reference it
// does not hold is a read error (semantic.ErrNotFound), which this arm skips
// like any other miss, leaving the reference unseen so the text arm may still
// match it on its own evidence.
//
// The connection boundary is applied after resolution, against the URN the
// CATALOG returned rather than the one the caller passed. Those differ, and only
// the resolved one can be trusted: the lookup keys on the table identifier and
// re-derives the platform from the adapter's configuration, so a caller who
// writes a real table name under a platform no connection claims would otherwise
// make its dataset unattributable — and therefore visible — while still
// resolving it. Checking after resolution also makes the withheld count mean "an
// entity exists here that you may not see" rather than counting URNs that
// resolve to nothing.
func (p *CatalogProvider) searchByEntity(ctx context.Context, q Query, seen map[string]bool) []Hit {
	var hits []Hit
	withheld := 0
	for _, urn := range q.EntityURNs {
		if seen[urn] {
			continue
		}
		table, err := memory.ParseURNToTable(urn)
		if err != nil {
			continue
		}
		tc, err := p.searcher.GetTableContext(ctx, table)
		if err != nil {
			slog.Debug("catalog entity lookup skipped", logKeyURN, logsan.SanitizeForLog(urn), logKeyError, logsan.SanitizeForLog(err.Error()))
			continue
		}
		if tc == nil || tc.URN == "" {
			continue
		}
		// Mark the URN handled before the boundary check so the text arm does not
		// re-consider (and re-count) an entity this arm already withheld.
		seen[urn] = true
		if !q.Caller.allowsURN(tc.URN) {
			withheld++
			continue
		}
		hits = append(hits, Hit{
			Text:       catalogContextText(table, tc),
			Source:     SourceCatalog,
			Ref:        urn,
			Score:      entityMatchScore,
			EntityURNs: []string{urn},
			// A catalog dataset is cited by its reference verbatim.
			Reference: urn,
		})
	}
	q.Caller.withhold(withheld)
	return hits
}

// catalogCandidate is one catalog entity a text arm surfaced, before scoring:
// the URN it is keyed, cited, and boundary-checked by, and the snippet a hit
// renders.
type catalogCandidate struct {
	urn  string
	text string
	// name is the entity's name, and match how it matched when the arm knows.
	name, match string
}

// searchByText returns catalog entities relevant to the intent, minus those
// belonging to connections the caller's persona may not reach. A query with no
// intent yields nothing.
//
// Two sources feed it: the platform's own index of dataset text (#1131) and
// the catalog's word search. The index leads because it ranks the same corpus
// semantically, so a fact applied to a description is reachable from a topical
// query that shares none of its words; the word search contributes the recall
// tail, matching a name or a path the index ranked low. A dataset both return
// is emitted once, at its index rank.
//
// Scores are positional over the merged order rather than each source's own
// scale: the word search returns no numeric score at all, so a blend of the index's
// cosine-derived score with an invented one would be a false precision. The
// Router's per-provider normalization then places these on the common scale.
func (p *CatalogProvider) searchByText(ctx context.Context, q Query, seen map[string]bool) ([]Hit, error) {
	if q.Intent == "" {
		return nil, nil
	}

	indexed := p.indexCandidates(ctx, q)
	remote, err := p.catalogCandidates(ctx, q)
	if err != nil {
		return nil, err
	}
	// The de-duplication and the connection boundary run INSIDE the merge, ahead
	// of its truncation, so neither an entity the caller already has from the
	// entity arm nor one their persona may not see consumes a candidate slot. A
	// dropped candidate that consumed a slot is not only recall lost for no
	// reason: it also makes a truncated arm come back short, which is how the
	// router reads "this source had nothing more to give" (#1585).
	withheld := 0
	candidates := mergeCandidates(q.Limit, func(urn string) bool {
		if seen[urn] {
			return false
		}
		seen[urn] = true
		if !q.Caller.allowsURN(urn) {
			withheld++
			return false
		}
		return true
	}, indexed, remote)

	n := len(candidates)
	hits := make([]Hit, 0, n)
	for i := range candidates {
		hits = append(hits, Hit{
			Text:       candidates[i].text,
			Source:     SourceCatalog,
			Ref:        candidates[i].urn,
			Score:      positionalScore(i, n),
			Match:      candidates[i].match,
			Names:      tableNames(candidates[i].name),
			EntityURNs: []string{candidates[i].urn},
			// A catalog dataset is cited by its reference verbatim.
			Reference: candidates[i].urn,
		})
	}
	q.Caller.withhold(withheld)
	return hits, nil
}

// mergeCandidates round-robins several ranked candidate lists into one, keeping
// the earliest list's copy of a URN that appears in more than one, and truncates
// to the per-source candidate budget. Lists are consumed in argument order within
// each round, so the first list leads.
//
// Interleaving rather than concatenating is what keeps the arms from crowding
// each other out of a fixed budget: concatenation would let a full page from one
// arm consume every slot. In the catalog source that would drop exactly the
// keyword matches (a column name, a glossary term) the index cannot produce,
// while the reverse order would bury the semantic hits the source exists to
// surface; in the governance source it would let one vocabulary hide the other
// two. The first list still leads, so the top hit is its top hit.
//
// keep is the caller's per-candidate predicate (de-duplication against an arm
// that already ran, the persona connection boundary), and it is applied BEFORE
// the truncation rather than by the caller afterwards. Order matters twice: a
// rejected candidate must not consume one of the limited slots, and the router
// reads a full list as evidence that the source had more to give, so a slot
// spent on something never emitted would report a truncated source as exhausted
// (#1585). A nil keep admits every candidate.
//
// The truncation is what keeps the coverage contract honest: SourceCoverage
// documents Matched as bounded by the per-source candidate depth, and unbounded
// arms would report a multiple of that.
func mergeCandidates(limit int, keep func(urn string) bool, lists ...[]catalogCandidate) []catalogCandidate {
	total, longest := mergeSpans(lists)
	merged := make([]catalogCandidate, 0, total)
	seen := make(map[string]bool, total)
	for i := range longest {
		for _, l := range lists {
			if i < len(l) && admitCandidate(seen, keep, l[i].urn) {
				merged = append(merged, l[i])
			}
		}
	}
	if limit > 0 && len(merged) > limit {
		merged = merged[:limit]
	}
	return merged
}

// mergeSpans reports the combined length of the candidate lists and the length
// of the longest: the capacity one merged slice needs, and the number of
// round-robin rounds that visits every element.
func mergeSpans(lists [][]catalogCandidate) (total, longest int) {
	for _, l := range lists {
		total += len(l)
		if len(l) > longest {
			longest = len(l)
		}
	}
	return total, longest
}

// admitCandidate records a URN as considered and reports whether it belongs in
// the merged set: a URN an earlier list already contributed is a duplicate, and
// one the caller's predicate rejects is dropped. Marking before the predicate
// runs is what keeps a rejected URN from being re-examined (and, where the
// predicate counts withheld candidates, re-counted) from a later list.
func admitCandidate(seen map[string]bool, keep func(urn string) bool, urn string) bool {
	if seen[urn] {
		return false
	}
	seen[urn] = true
	return keep == nil || keep(urn)
}

// indexCandidates ranks the intent against the platform's own index of catalog
// dataset text. No index wired means no candidates. An index failure is logged
// and degrades to the word search rather than blanking the provider: the index
// is an accelerator over a corpus the catalog still serves, so losing it must
// cost recall, not the whole catalog source.
func (p *CatalogProvider) indexCandidates(ctx context.Context, q Query) []catalogCandidate {
	if p.index == nil {
		return nil
	}
	hits, err := p.index.SearchCatalogIndex(ctx, CatalogIndexQuery{
		QueryText: q.Intent,
		Embedding: q.Embedding,
		Limit:     q.Limit,
	})
	if err != nil {
		slog.Debug("catalog index search skipped", logKeyError, err)
		return nil
	}
	out := make([]catalogCandidate, 0, len(hits))
	for i := range hits {
		if hits[i].URN == "" || tooFar(q, hits[i].MeaningOnly, hits[i].Score) {
			continue
		}
		out = append(out, catalogCandidate{
			urn:   hits[i].URN,
			text:  strings.Join(append([]string{catalogSnippet(hits[i].Name, hits[i].Description)}, hits[i].Columns...), "\n"),
			name:  hits[i].Name,
			match: matchedBy(hits[i].MeaningOnly),
		})
	}
	return out
}

// catalogCandidates ranks the intent through the catalog's word search. Its
// failure DOES blank the provider (the error propagates): unlike the index, it
// is the catalog itself, so an error here means the source is unhealthy rather
// than an accelerator being unavailable.
func (p *CatalogProvider) catalogCandidates(ctx context.Context, q Query) ([]catalogCandidate, error) {
	results, err := p.searcher.SearchTables(ctx, semantic.SearchFilter{
		Query: q.Intent,
		Limit: q.Limit,
	})
	if err != nil {
		return nil, fmt.Errorf("catalog search: %w", err)
	}
	out := make([]catalogCandidate, 0, len(results))
	for i := range results {
		out = append(out, catalogCandidate{urn: results[i].URN, text: catalogHitText(results[i]), name: results[i].Name})
	}
	return out, nil
}

// logKeyError and logKeyURN are the structured-log keys an error and the
// reference it concerns are recorded under.
const (
	logKeyError = "error"
	logKeyURN   = "urn"
)

// positionalScore turns a 0-based rank into a descending score in (0,1],
// highest for the first result. The catalog's search returns an ordered list
// without numeric scores, so order is the only relevance signal available.
func positionalScore(i, n int) float64 {
	if n <= 1 {
		return entityMatchScore
	}
	return float64(n-i) / float64(n)
}

// tableNames are what a person calls a dataset: its path, and the table alone.
func tableNames(path string) []string {
	return []string{path, path[strings.LastIndex(path, ".")+1:]}
}

// catalogHitText renders a search-ranked catalog entity as a knowledge snippet:
// its name and its description when present.
func catalogHitText(r semantic.TableSearchResult) string {
	return catalogSnippet(r.Name, r.Description)
}

// catalogContextText renders an entity-keyed catalog hit: the table's dotted
// name and its description when present.
func catalogContextText(table semantic.TableIdentifier, tc *semantic.TableContext) string {
	return catalogSnippet(table.String(), tc.Description)
}

// catalogSnippet joins a catalog entity's name and optional description into one
// knowledge snippet.
func catalogSnippet(name, description string) string {
	if description == "" {
		return name
	}
	return strings.TrimSpace(name + "\n" + scrub(description))
}
