package knowledge

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/embedding"
)

// defaultProviderSearchTimeout bounds each knowledge provider's search arm in
// the fan-out. Without a per-provider deadline the fan-out is only as fast as
// its slowest source: a WaitGroup awaits every arm, so one slow store (a lagging
// catalog index, an unreachable provider) stalls the whole search until the
// client's own timeout fires. Five seconds is well above a healthy provider's
// latency yet bounds the worst case; override with
// knowledge.search_provider_timeout.
const defaultProviderSearchTimeout = 5 * time.Second

// defaultSearchEmbedTimeout bounds the serial intent-embedding step in Search.
// It is a distinct knob from the fan-out timeout because the two have different
// failure semantics: a slow fan-out arm should drop out quickly so it does not
// hold up the others, whereas cutting the embedding short silently downgrades
// ranking from hybrid to lexical and loses semantic relevance. Keeping the same
// 5s default preserves v1.98.2 behavior byte-for-byte; operators who want to
// protect ranking quality on a slow (e.g. cold, CPU-only) embedder can raise
// knowledge.search_embed_timeout without loosening the fan-out bound. Override
// with knowledge.search_embed_timeout.
const defaultSearchEmbedTimeout = 5 * time.Second

// Result ranking modes, reported so the caller knows how results were ranked:
// semantically, by keyword, or by exact entity lookup (no text arm).
const (
	rankingHybrid  = "hybrid"
	rankingLexical = "lexical"
	rankingEntity  = "entity"
)

// Limit bounds for a knowledge search.
const (
	defaultLimit = 10
	maxLimit     = 50

	// candidateLimitPerSource is the floor on how many ranked candidates each
	// provider returns to the allocator. It is larger than a typical display
	// budget so the allocator has material to balance across sources and so
	// coverage counts ("14 datasets matched") are meaningful beyond the few
	// that are shown. A display budget larger than this raises the depth to
	// the budget (candidateDepth), so a search narrowed to one source can
	// actually display the limit it asked for (#1585).
	candidateLimitPerSource = 25
)

// Result is one knowledge search response: the balanced, grouped-by-source
// display set, the coverage summary (per-source matched vs shown counts so the
// agent sees breadth beyond what is displayed), and the ranking mode used to
// produce it.
type Result struct {
	Groups   []SourceGroup
	Coverage []SourceCoverage
	Ranking  string
	// RankingNote says, when the ranking is lexical, why and what that means
	// for the answer (#2838): results hold any word of the intent and are
	// ranked by words alone, so a thin answer is not "nothing exists". Empty
	// for hybrid and entity rankings.
	RankingNote string
	// NoMeaning is true when only words were compared because the embedding
	// provider there is did not answer: what is close in meaning is missing
	// (#3716).
	NoMeaning bool
	// UnknownSources lists requested Sources names that match no known source (a
	// typo or an unsupported source), so a caller is told why a narrowed search
	// returned little or nothing instead of being silently given an empty result.
	UnknownSources []string
	// Failed is the sources that did not answer, whose results are missing
	// (#3333).
	Failed []string
}

// LineageExpander optionally widens a set of entity URNs along lineage so an
// entity-keyed lookup also recalls knowledge about upstream and downstream
// datasets (the old memory_recall "graph" strategy). Implemented by an adapter
// over the semantic provider; a nil expander disables expansion, leaving a
// plain entity lookup.
//
// It lives on the Router, not on any single provider, so the expansion runs
// once per search and every entity-keyed provider (memory, insights, the
// technical catalog) sees the same widened URN set, the same way the query
// embedding is computed once and shared.
type LineageExpander interface {
	Expand(ctx context.Context, urns []string) []string
}

// Router fans one query across every registered provider, normalizes each
// provider's local relevance scores onto a common scale, fuses them into one
// ranked list, and enforces per-user scope. It is the single read path behind
// both the search tool and (later) push injection, so the scope and
// fusion rules live here once rather than in each surface.
type Router struct {
	embedder        embedding.Provider
	lineage         LineageExpander
	providers       []Provider
	providerTimeout time.Duration
	embedTimeout    time.Duration
	// allowance reads the search allowance (embedding.SearchAllowance over
	// embedder when nil); a test supplies its own.
	allowance func(context.Context) time.Duration
	connScope ConnectionScope
	// attributes answers a search's attribute filter; nil has none.
	attributes AttributeFinder
	// recall keeps the vectors of the last queries (#3716).
	recall recall
}

// NewRouter builds a router over an embedder, an optional lineage expander, and
// a set of providers. The embedder may be nil or the noop placeholder; the
// router then ranks lexically. lineage may be nil, leaving entity-keyed lookups
// unexpanded. Provider order does not affect ranking (scores are fused), only
// the deterministic tie-break. The per-provider fan-out timeout defaults to
// defaultProviderSearchTimeout and the search-embedding timeout to
// defaultSearchEmbedTimeout; override with SetProviderTimeout and
// SetEmbedTimeout respectively.
func NewRouter(embedder embedding.Provider, lineage LineageExpander, providers ...Provider) *Router {
	return &Router{
		embedder:        embedder,
		lineage:         lineage,
		providers:       providers,
		providerTimeout: defaultProviderSearchTimeout,
		embedTimeout:    defaultSearchEmbedTimeout,
	}
}

// SetProviderTimeout overrides the per-provider fan-out deadline. A zero
// duration leaves the default in place (so callers can pass an unset config
// value unconditionally); a negative duration disables the bound (each provider
// then runs under the request context only), matching the pre-timeout behavior.
// Not safe for concurrent use with Search; call once at wiring time.
func (r *Router) SetProviderTimeout(d time.Duration) {
	if d != 0 {
		r.providerTimeout = d
	}
}

// SetEmbedTimeout overrides the deadline on the serial search-embedding step. It
// mirrors SetProviderTimeout's semantics: a zero duration leaves the default in
// place (so callers can pass an unset config value unconditionally); a negative
// duration disables the bound (the embed then runs under the request context
// only). It is a separate knob from SetProviderTimeout so an operator can give a
// slow embedder headroom without loosening the fan-out bound. Not safe for
// concurrent use with Search; call once at wiring time.
func (r *Router) SetEmbedTimeout(d time.Duration) {
	if d != 0 {
		r.embedTimeout = d
	}
}

// SetConnectionScope binds the persona connection boundary that the topology
// sources (catalog, connections, endpoints) apply to discovery, so a caller
// never sees material belonging to a connection their persona could not reach
// (#1108). Nil (the default) leaves discovery unfiltered, which is what a
// deployment with no persona registry gets. Not safe for concurrent use with
// Search; call once at wiring time.
func (r *Router) SetConnectionScope(s ConnectionScope) {
	r.connScope = s
}

// scoped returns caller with this router's connection boundary attached and a
// fresh withheld counter, plus the gate to read the count back from. Every arm
// (each search provider, each fetch attempt) gets its own gate, so counting
// needs no synchronization even though the search fan-out is concurrent.
func (r *Router) scoped(caller Caller) (Caller, *connGate) {
	gate := &connGate{scope: r.connScope}
	caller.conn = gate
	return caller, gate
}

// embedContext derives the context for the intent-embedding call: the request
// context bounded by embedTimeout plus the embedder's search allowance, or the
// request context unchanged (with a no-op cancel) when the bound is disabled.
// The allowance is the time the background input already at a shared
// embedding server is expected to take, which the search waits for however it
// is ordered (#2846); it is zero when no background work is at the server,
// and it is read again when the bound runs out (waitForEmbed, #2857).
func (r *Router) embedContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if r.embedTimeout <= 0 {
		return ctx, func() {}
	}
	allowance := r.allowance
	if allowance == nil {
		allowance = func(ctx context.Context) time.Duration { return embedding.SearchAllowance(ctx, r.embedder) }
	}
	return waitForEmbed(ctx, r.embedTimeout, allowance)
}

// Providers returns the registered providers, for introspection and wiring
// checks.
func (r *Router) Providers() []Provider { return r.providers }

// sourceSet builds a lookup of the requested source names, trimming and
// lower-casing each, or returns nil when no narrowing was requested (the
// default: query every accessible provider). A set with only blank entries
// also collapses to nil so an all-empty Sources does not silently match
// nothing.
func sourceSet(sources []string) map[string]bool {
	set := make(map[string]bool, len(sources))
	for _, s := range sources {
		s = strings.ToLower(strings.TrimSpace(s))
		if s != "" {
			set[s] = true
		}
	}
	if len(set) == 0 {
		return nil
	}
	return set
}

// knownSourceNames is every valid search-source label (the Source* provenance
// constants), the single authority for validating a caller's Sources filter. A
// requested name absent from this set is a typo or an unsupported source; it is
// surfaced to the caller rather than silently narrowing the search to nothing.
// (A name present here but unavailable on a given deployment, e.g. memory without a
// database, is still "known": it is scope-filtered, not a typo.)
var knownSourceNames = map[string]bool{
	SourceCatalog:        true,
	SourceGovernance:     true,
	SourceKnowledgePages: true,
	SourceMemory:         true,
	SourceInsights:       true,
	SourceFeedback:       true,
	SourceAssets:         true,
	SourceResources:      true,
	SourcePrompts:        true,
	SourceScripts:        true,
	SourceCalls:          true,
	SourceSessions:       true,
	SourceEndpoints:      true,
	SourceConnections:    true,
	SourceTools:          true,
	SourceAttributes:     true,
	SourceWork:           true,
	sourceProjects:       true,
	sourceSites:          true,
	sourceApplications:   true,
	sourceCollections:    true,
}

// KnownSources returns the valid search-source names (the Source* provenance
// constants) sorted, so other packages and their drift guards validate against one
// authority instead of a hand-maintained copy.
func KnownSources() []string {
	out := make([]string, 0, len(knownSourceNames))
	for s := range knownSourceNames {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// unknownSources returns the requested source names that match no known source,
// de-duplicated and in request order, so a caller learns a Sources entry was a typo
// or unsupported instead of silently getting an empty result. Blank entries are
// ignored (they mean "no narrowing").
func unknownSources(sources []string) []string {
	if len(sources) == 0 {
		return nil
	}
	var unknown []string
	seen := make(map[string]bool)
	for _, s := range sources {
		s = strings.ToLower(strings.TrimSpace(s))
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		if !knownSourceNames[s] {
			unknown = append(unknown, s)
		}
	}
	return unknown
}

// clampInt constrains limit to [1, max], substituting def for a non-positive
// (unset) value. It is the one clamp rule shared by the search display budget and
// the browse page size, so the two cannot drift.
func clampInt(limit, def, upper int) int {
	if limit <= 0 {
		return def
	}
	if limit > upper {
		return upper
	}
	return limit
}

// clampLimit constrains the per-provider result limit to valid bounds.
func clampLimit(limit int) int { return clampInt(limit, defaultLimit, maxLimit) }

// candidateDepth is how many candidates each provider is asked to rank for a
// search with the given display budget: the standing per-source floor, or the
// budget itself when the caller asked for more than that. Before #1585 the
// depth was the floor unconditionally, so a search narrowed to one source could
// never display more than 25 however large a limit it passed, and the tool
// documented a maximum of 50 it could not honor.
//
// The raise is keyed on the budget rather than on whether the query narrowed to
// one source, which does mean a wide search with a large limit fetches more
// than it can display. That is the deliberate side to err on: the allocator
// redistributes unspent budget, so a wide search where only one source has
// depth spends it there, and a rule that raised the depth only for a
// single-source query would leave a two-source search unable to honor its own
// documented limit. The cost is bounded and is paid only by a caller who asked
// for more than the floor -- the default budget of 10 leaves the depth at 25,
// which is every search that does not ask for more.
func candidateDepth(displayBudget int) int {
	if displayBudget > candidateLimitPerSource {
		return displayBudget
	}
	return candidateLimitPerSource
}

// Search runs one knowledge search from a caller-built Query. It embeds the
// intent once (when present) and shares the vector across providers, queries
// every shared provider plus every per-user provider for which the caller
// carries an identity, fuses the results, and trims to limit. The query may be
// text-based (Intent), entity-keyed (EntityURNs), or both; each provider uses
// the parts it supports.
//
// Provider failures are tolerated: a single provider erroring is logged and its
// results omitted, so one unhealthy store does not blank the whole search. An
// error is returned only when every queried provider failed, so an all-stores-
// down condition is not reported as an empty-but-successful result.
//
// It ends within timeLimit whatever a source does, and as soon as ctx does. A
// query ByWords embeds nothing and gives each source less time.
func (r *Router) Search(ctx context.Context, q Query) (Result, error) {
	asker := ctx
	ctx, cancel := limited(ctx, r.timeLimit(q))
	defer cancel()
	q.Intent = strings.TrimSpace(q.Intent)
	if !q.Attributes.Empty() {
		nctx, done := limited(ctx, r.sourceTimeout(q))
		found, err := within(nctx, "attribute filter", func(ctx context.Context) (*narrowed, error) { return r.narrow(ctx, q) })
		done()
		if err != nil {
			return Result{}, err
		}
		q.narrowed = found
	}
	// The caller's limit is the display budget for the balanced set; each
	// provider returns a deeper candidate list so the allocator can balance
	// and so coverage counts mean something beyond what is shown. One past the
	// depth is asked for deliberately: a provider that fills the probe slot is
	// a provider with more to give, which is how coverage tells "matched
	// exactly this many" apart from "matched at least this many" (#1585)
	// without asking fifteen providers for a corpus total they cannot all
	// produce. The extra candidate is trimmed in fanOut and never displayed.
	displayBudget := clampLimit(q.Limit)
	depth := candidateDepth(displayBudget)
	if q.narrowed != nil {
		// What the other sources rank is cut to the filter's items after, so
		// each ranks as deep as it may.
		depth = maxLimit
	}
	q.Limit = depth + 1

	ranking := rankingEntity
	if q.Intent != "" {
		ranking = rankingLexical
		if q.Embedding = r.embedIntent(ctx, q); len(q.Embedding) > 0 {
			ranking = rankingHybrid
		}
	}

	// Widen the entity-keyed lookup along lineage once, so every entity-keyed
	// provider fans out over the same upstream/downstream neighbors rather than
	// each re-expanding (which would re-hit the catalog lineage API per source).
	if len(q.EntityURNs) > 0 && r.lineage != nil {
		q.EntityURNs = r.expand(ctx, q)
	}

	found := r.fanOut(ctx, q, depth)
	if err := asker.Err(); err != nil {
		return Result{Ranking: ranking}, fmt.Errorf("search given up: %w", err)
	}

	// Every queried provider failed: surface the failure rather than an empty
	// success.
	if found.attempted > 0 && len(found.errs) == found.attempted {
		return Result{Ranking: ranking}, fmt.Errorf("all knowledge providers failed: %w", errors.Join(found.errs...))
	}

	groups, coverage := allocate(found.results, matcherFor(&q, ranking), displayBudget)
	return Result{
		Groups:         groups,
		Coverage:       coverage,
		Ranking:        ranking,
		RankingNote:    r.rankingNote(ranking, q),
		NoMeaning:      ranking == rankingLexical && !q.ByWords && embedding.IsConfigured(r.embedder),
		UnknownSources: unknownSources(q.Sources),
		Failed:         r.missing(found.failed, q.Caller),
	}, nil
}

// embedIntent is the query's vector, nil when the search ranks by words: it was
// asked to, there is no embedder, or none answered in time. The embed has its own
// time limit, since cutting it short costs the matches by meaning while a slow
// source costs only its own results.
func (r *Router) embedIntent(ctx context.Context, q Query) []float32 {
	if q.ByWords || !embedding.IsConfigured(r.embedder) {
		return nil
	}
	ectx, cancel := r.embedContext(ctx)
	defer cancel()
	vec, err := within(ectx, "embedding provider", func(ctx context.Context) ([]float32, error) {
		return r.recall.vector(ctx, embedding.ModelName(r.embedder), q.Intent, func(ctx context.Context) []float32 {
			return embedding.EmbedForSearch(ctx, r.embedder, q.Intent)
		}), nil
	})
	if err != nil {
		return nil
	}
	return vec
}

// expand is the query's entities with those along their lineage, or as they
// were when the lineage does not answer in time.
func (r *Router) expand(ctx context.Context, q Query) []string {
	lctx, cancel := limited(ctx, r.sourceTimeout(q))
	defer cancel()
	urns := slices.Clone(q.EntityURNs)
	wide, err := within(lctx, "lineage", func(ctx context.Context) ([]string, error) { return r.lineage.Expand(ctx, urns), nil })
	if err != nil {
		slog.WarnContext(ctx, "search: lineage not read; searching for the named entities alone", "error", err)
		return q.EntityURNs
	}
	return wide
}

// rankingNote is Result.RankingNote: for a lexical ranking, whether it is
// because no embedder is configured or because the one configured did not
// answer, and that the results match any of the intent's words.
func (r *Router) rankingNote(ranking string, q Query) string {
	if ranking != rankingLexical || q.ByWords {
		return ""
	}
	words := len(strings.Fields(q.Intent))
	if !embedding.IsConfigured(r.embedder) {
		return fmt.Sprintf("lexical: no embedding provider is configured, so results are ranked by words alone "+
			"and each matches at least one of the intent's %d words, more matches ranking higher.", words)
	}
	return fmt.Sprintf("lexical: the embedding provider did not answer in time, so results are ranked by words alone "+
		"and each matches at least one of the intent's %d words, more matches ranking higher. A thin or empty answer "+
		"does not mean nothing exists: search again in a minute for semantic ranking, or use the specific names "+
		"you are looking for.", words)
}

// missing is the sources that did not answer, without those that hold only what
// belongs to connections when the caller reaches none: their results would have
// been withheld (#3699).
func (r *Router) missing(failed []string, caller Caller) []string {
	if r.connScope == nil || len(failed) == 0 || r.Reachable(caller) > 0 {
		return failed
	}
	return slices.DeleteFunc(failed, func(source string) bool {
		return source == SourceConnections || source == SourceEndpoints || source == SourceCatalog
	})
}

// selectProviders returns the providers a query actually runs, in registration
// order: Sources narrows the federation (a name absent from a non-empty Sources set
// is skipped) but never widens it, and a per-user provider is skipped for an
// anonymous caller, so narrowing can never opt a caller into a provider their
// identity does not grant.
func (r *Router) selectProviders(q Query) []Provider {
	allowed := sourceSet(q.Sources)
	selected := make([]Provider, 0, len(r.providers))
	for _, p := range r.providers {
		filter := q.narrowed != nil && p.Name() == SourceAttributes
		if (allowed != nil && !allowed[p.Name()] && !filter) || !q.narrowed.runs(p.Name(), q) {
			continue
		}
		if p.Scope() == ScopePerUser && q.Caller.Anonymous() || !admits(p, q.Caller) {
			continue
		}
		if q.Person && p.Name() == SourceTools && !allowed[SourceTools] {
			continue
		}
		selected = append(selected, p)
	}
	return selected
}

// fanned is what a fan-out came back with: each provider's hits, how many
// providers were queried, and the names and the errors of those that failed.
type fanned struct {
	results   []sourceResult
	attempted int
	failed    []string
	errs      []error
}

// fanOut queries every applicable provider with the prepared query, returning each
// provider's hits (plus the count its connection boundary withheld and whether it
// had more than depth to give), the number of providers actually queried, the names
// of those that failed, and their errors. A provider error is logged and collected so a single unhealthy store does
// not blank the search.
//
// The query carries depth+1 as its limit, so an arm that comes back with more than
// depth candidates is one the depth bound, not the corpus, decided the length of.
// That arm is marked capped and trimmed back to depth; coverage then reports its
// matched count as a floor rather than a total (#1585). The test is on the
// candidates the caller may see, not on those plus the ones the connection boundary
// removed: a provider that filters its whole corpus rather than a fetched window
// reports every withheld record, and counting those would flag a source whose
// visible matches fit inside the depth with room to spare.
//
// The applicable providers are independent (each Search shares no state with the
// others, and several issue their own DB or network call), so the fan-out runs them
// concurrently: a deployment otherwise pays one serial round trip per
// source. Results land in index-keyed slots so the assembled output keeps
// provider-registration order regardless of completion order, keeping the downstream
// allocation deterministic. Every provider is waited for until its own time limit
// even when another errors, so one unhealthy store still cannot blank the search,
// and none is waited for longer (within).
//
// Each arm gets its own copy of the query carrying its own connection gate, so the
// concurrent arms record their withheld counts without sharing state.
func (r *Router) fanOut(ctx context.Context, q Query, depth int) fanned {
	selected := r.selectProviders(q)
	if len(selected) == 0 {
		return fanned{}
	}

	results := make([]arm, len(selected))
	errs := make([]error, len(selected))
	var wg sync.WaitGroup
	for i, p := range selected {
		wg.Go(func() {
			pctx, cancel := limited(ctx, r.sourceTimeout(q))
			defer cancel()
			results[i], errs[i] = within(pctx, "provider "+p.Name(), func(ctx context.Context) (arm, error) { return r.ask(ctx, p, q) })
		})
	}
	wg.Wait()

	out := fanned{attempted: len(selected)}
	for i := range selected {
		if errs[i] != nil {
			// What somebody typed on from failed nobody, and a source that needs
			// longer than a search by words gives it is asked again after it.
			level := slog.LevelWarn
			if ctx.Err() != nil || q.ByWords && errors.Is(errs[i], context.DeadlineExceeded) {
				level = slog.LevelDebug
			}
			slog.Log(ctx, level, "knowledge provider search failed", "provider", selected[i].Name(), "error", errs[i])
			out.failed, out.errs = append(out.failed, selected[i].Name()), append(out.errs, errs[i])
			continue
		}
		if len(results[i].hits) > 0 || results[i].withheld > 0 {
			hits, capped := trimToDepth(results[i].hits, depth)
			out.results = append(out.results, sourceResult{
				source:   selected[i].Name(),
				hits:     hits,
				withheld: results[i].withheld,
				capped:   capped,
			})
		}
	}
	return out
}

// arm is what one provider answered, and how many results the caller's
// connection boundary left out of it.
type arm struct {
	hits     []Hit
	withheld int
}

// ask is p's answer to q for a caller of its own.
func (r *Router) ask(ctx context.Context, p Provider, q Query) (arm, error) {
	var gate *connGate
	q.Caller, gate = r.scoped(q.Caller)
	hits, err := p.Search(ctx, q)
	return arm{hits: q.narrowed.keep(p.Name(), hits), withheld: gate.withheld}, err
}

// trimToDepth cuts a provider's candidate list back to the depth the router
// ranks over and reports whether there was more behind it. The router asks for
// depth+1, so a list longer than depth is one the bound truncated: the extra
// candidate is the probe and is dropped, since it was never part of the display
// set the depth defines. Providers return their candidates ranked, so the
// dropped one is the least relevant of the fetched window.
func trimToDepth(hits []Hit, depth int) ([]Hit, bool) {
	if depth <= 0 || len(hits) <= depth {
		return hits, false
	}
	return hits[:depth], true
}
