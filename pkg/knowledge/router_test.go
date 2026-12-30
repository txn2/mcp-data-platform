package knowledge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeProvider is a Provider stub recording the caller it was queried with.
type fakeProvider struct {
	name      string
	scope     Scope
	hits      []Hit
	err       error
	called    bool
	gotCaller Caller
}

func (f *fakeProvider) Name() string { return f.name }
func (f *fakeProvider) Scope() Scope { return f.scope }
func (f *fakeProvider) Search(_ context.Context, q Query) ([]Hit, error) {
	f.called = true
	f.gotCaller = q.Caller
	return f.hits, f.err
}

// fakeEmbedder is an embedding.Provider that returns a fixed non-zero vector,
// so the router takes the hybrid path. Kind reports a non-noop value so
// EmbedForSearch treats it as configured.
type fakeEmbedder struct{}

func (fakeEmbedder) Embed(context.Context, string) ([]float32, error) {
	return []float32{0.1, 0.2, 0.3}, nil
}

func (fakeEmbedder) EmbedBatch(_ context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i := range texts {
		out[i] = []float32{0.1, 0.2, 0.3}
	}
	return out, nil
}
func (fakeEmbedder) Dimension() int { return 3 }
func (fakeEmbedder) Kind() string   { return "fake" }

// flatHits flattens a router result's grouped display set into one slice, for
// tests that only care about which hits surfaced rather than their grouping.
func flatHits(res Result) []Hit {
	var hits []Hit
	for _, g := range res.Groups {
		hits = append(hits, g.Hits...)
	}
	return hits
}

func TestRouter_PerUserSkippedForAnonymousCaller(t *testing.T) {
	shared := &fakeProvider{name: "shared", scope: ScopeShared, hits: []Hit{{Source: "shared", Ref: "s1", Score: 1}}}
	perUser := &fakeProvider{name: "peruser", scope: ScopePerUser, hits: []Hit{{Source: "peruser", Ref: "p1", Score: 1}}}
	r := NewRouter(nil, nil, shared, perUser)

	res, err := r.Search(context.Background(), Query{Intent: "anything"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !shared.called {
		t.Error("shared provider should be queried for an anonymous caller")
	}
	if perUser.called {
		t.Error("per-user provider must NOT be queried for an anonymous caller")
	}
	if hits := flatHits(res); len(hits) != 1 || hits[0].Source != "shared" {
		t.Errorf("expected only the shared hit, got %+v", hits)
	}
}

func TestRouter_SourcesNarrowsButNeverWidens(t *testing.T) {
	catalog := &fakeProvider{name: "catalog", scope: ScopeShared, hits: []Hit{{Source: "catalog", Ref: "d1", Score: 1}}}
	memory := &fakeProvider{name: "memory", scope: ScopePerUser, hits: []Hit{{Source: "memory", Ref: "m1", Score: 1}}}
	r := NewRouter(nil, nil, catalog, memory)

	// Narrow to catalog only: memory is skipped even though the caller has identity.
	caller := Caller{Email: "a@example.com"}
	res, err := r.Search(context.Background(), Query{Intent: "q", Caller: caller, Sources: []string{"catalog"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !catalog.called {
		t.Error("catalog should be queried when named in sources")
	}
	if memory.called {
		t.Error("memory must NOT be queried when sources narrows to catalog")
	}
	if hits := flatHits(res); len(hits) != 1 || hits[0].Source != "catalog" {
		t.Errorf("expected only catalog, got %+v", hits)
	}
}

func TestRouter_SourcesCannotWidenPastScope(t *testing.T) {
	// An anonymous caller naming a per-user source must still get nothing from
	// it: sources narrows, it never opts past the scope gate.
	memory := &fakeProvider{name: "memory", scope: ScopePerUser, hits: []Hit{{Source: "memory", Ref: "m1", Score: 1}}}
	r := NewRouter(nil, nil, memory)
	res, err := r.Search(context.Background(), Query{Intent: "q", Sources: []string{"memory"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if memory.called {
		t.Error("per-user provider must not be queried for an anonymous caller even when named in sources")
	}
	if hits := flatHits(res); len(hits) != 0 {
		t.Errorf("expected no hits, got %+v", hits)
	}
}

func TestRouter_BlankSourcesQueriesEverything(t *testing.T) {
	a := &fakeProvider{name: "a", scope: ScopeShared, hits: []Hit{{Source: "a", Ref: "a1", Score: 1}}}
	b := &fakeProvider{name: "b", scope: ScopeShared, hits: []Hit{{Source: "b", Ref: "b1", Score: 1}}}
	r := NewRouter(nil, nil, a, b)
	// A sources slice of only blanks collapses to "no narrowing".
	_, err := r.Search(context.Background(), Query{Intent: "q", Sources: []string{"  ", ""}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !a.called || !b.called {
		t.Error("blank-only sources should query every provider")
	}
}

func TestRouter_PerUserQueriedWithIdentity(t *testing.T) {
	perUser := &fakeProvider{name: "peruser", scope: ScopePerUser, hits: []Hit{{Source: "peruser", Ref: "p1", Score: 1}}}
	r := NewRouter(nil, nil, perUser)

	caller := Caller{UserID: "uuid-1", Email: "a@example.com"}
	_, err := r.Search(context.Background(), Query{Intent: "anything", Caller: caller})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !perUser.called {
		t.Fatal("per-user provider should be queried when the caller has identity")
	}
	// The Router attaches its own connection gate to the caller it passes down, so
	// compare the identity the provider scopes on rather than the whole struct.
	got := perUser.gotCaller
	got.conn = nil
	if !reflect.DeepEqual(got, caller) {
		t.Errorf("provider got caller %+v, want %+v", got, caller)
	}
	if perUser.gotCaller.conn == nil {
		t.Error("Router should attach a connection gate to every provider arm")
	}
}

func TestRouter_LexicalWhenNoEmbedder(t *testing.T) {
	p := &fakeProvider{name: "p", scope: ScopeShared}
	r := NewRouter(nil, nil, p)
	res, err := r.Search(context.Background(), Query{Intent: "q"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Ranking != rankingLexical {
		t.Errorf("ranking = %q, want %q", res.Ranking, rankingLexical)
	}
	if !strings.Contains(res.RankingNote, "no embedding provider is configured") ||
		!strings.Contains(res.RankingNote, "at least one of the intent's 1 words") {
		t.Errorf("ranking note = %q, want it to say no embedder is configured and any word matches", res.RankingNote)
	}
}

// TestRouter_LexicalFallbackSaysSo is #2838's second criterion: when the
// embedder is configured but fails, the response says the ranking fell back,
// that each result matches any of the intent's words, and that an empty answer
// is not "nothing exists".
func TestRouter_LexicalFallbackSaysSo(t *testing.T) {
	r := NewRouter(downEmbedder{}, nil, &fakeProvider{name: "p", scope: ScopeShared})
	res, err := r.Search(context.Background(), Query{Intent: "outbound orders count"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Ranking != rankingLexical {
		t.Fatalf("ranking = %q, want %q", res.Ranking, rankingLexical)
	}
	for _, want := range []string{"did not answer in time", "at least one of the intent's 3 words", "does not mean nothing exists"} {
		if !strings.Contains(res.RankingNote, want) {
			t.Errorf("ranking note %q lacks %q", res.RankingNote, want)
		}
	}
	hybrid, err := NewRouter(fakeEmbedder{}, nil, &fakeProvider{name: "p", scope: ScopeShared}).
		Search(context.Background(), Query{Intent: "q"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if hybrid.RankingNote != "" {
		t.Errorf("a hybrid ranking carries no note, got %q", hybrid.RankingNote)
	}
}

// downEmbedder is a configured embedder that never answers.
type downEmbedder struct{ fakeEmbedder }

func (downEmbedder) Embed(context.Context, string) ([]float32, error) {
	return nil, errors.New("embedder busy")
}

// countingEmbedder counts what it is asked, and answers while up.
type countingEmbedder struct {
	fakeEmbedder
	asked int
	up    bool
}

func (e *countingEmbedder) Embed(ctx context.Context, text string) ([]float32, error) {
	e.asked++
	if !e.up {
		return nil, errors.New("embedder busy")
	}
	return e.fakeEmbedder.Embed(ctx, text)
}

// The search of one type after that of all types asks the embedder nothing and
// ranks by meaning too, though the embedder has stopped answering. One that had
// no answer says that results by meaning are missing, and asks again (#3716).
func TestRouter_SameWordsAgain(t *testing.T) {
	e := &countingEmbedder{}
	r := NewRouter(e, nil, &fakeProvider{name: SourceAssets, scope: ScopeShared})
	search := func(q Query) Result {
		t.Helper()
		res, err := r.Search(context.Background(), q)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	if res := search(Query{Intent: "attrition"}); !res.NoMeaning || res.Ranking != rankingLexical {
		t.Fatalf("with the embedder down: no meaning %v, ranking %s", res.NoMeaning, res.Ranking)
	}
	if search(Query{Intent: "attrition", ByWords: true}).NoMeaning {
		t.Error("a search that asked for words alone misses nothing")
	}
	e.up = true
	if res := search(Query{Intent: "attrition"}); res.NoMeaning || res.Ranking != rankingHybrid {
		t.Fatalf("once it answers: no meaning %v, ranking %s", res.NoMeaning, res.Ranking)
	}
	e.up = false
	asked := e.asked
	if res := search(Query{Intent: " attrition ", Sources: []string{SourceAssets}}); res.Ranking != rankingHybrid || e.asked != asked {
		t.Errorf("the same words again: ranking %s, %d more asked", res.Ranking, e.asked-asked)
	}
	without, err := NewRouter(nil, nil, &fakeProvider{name: "p", scope: ScopeShared}).Search(context.Background(), Query{Intent: "attrition"})
	if err != nil || without.NoMeaning {
		t.Errorf("without a provider nothing is missing: %v, %v", without.NoMeaning, err)
	}
}

func TestRouter_HybridWithEmbedder(t *testing.T) {
	var got Query
	p := &captureProvider{scope: ScopeShared, sink: &got}
	r := NewRouter(fakeEmbedder{}, nil, p)
	res, err := r.Search(context.Background(), Query{Intent: "q"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Ranking != rankingHybrid {
		t.Errorf("ranking = %q, want %q", res.Ranking, rankingHybrid)
	}
	if len(got.Embedding) == 0 {
		t.Error("provider should receive the precomputed embedding")
	}
}

// captureProvider records the Query it received.
type captureProvider struct {
	scope Scope
	sink  *Query
}

func (captureProvider) Name() string   { return "capture" }
func (c captureProvider) Scope() Scope { return c.scope }
func (c captureProvider) Search(_ context.Context, q Query) ([]Hit, error) {
	*c.sink = q
	return nil, nil
}

// fakeLineage expands every input urn to itself plus a fixed neighbor.
type fakeLineage struct{ neighbor string }

func (l fakeLineage) Expand(_ context.Context, urns []string) []string {
	return append(append([]string{}, urns...), l.neighbor)
}

func TestRouter_LineageExpandsEntityURNsForAllProviders(t *testing.T) {
	var got1, got2 Query
	p1 := &captureProvider{scope: ScopeShared, sink: &got1}
	p2 := &captureProvider{scope: ScopeShared, sink: &got2}
	r := NewRouter(nil, fakeLineage{neighbor: "urn:b"}, p1, p2)

	if _, err := r.Search(context.Background(), Query{EntityURNs: []string{"urn:a"}}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Expansion runs once on the router and every provider sees the widened set,
	// so providers never each re-hit the lineage API.
	for i, got := range []Query{got1, got2} {
		if len(got.EntityURNs) != 2 {
			t.Fatalf("provider %d got %d urns, want 2 (expanded): %+v", i, len(got.EntityURNs), got.EntityURNs)
		}
	}
}

func TestRouter_NoLineageLeavesEntityURNsUnchanged(t *testing.T) {
	var got Query
	p := &captureProvider{scope: ScopeShared, sink: &got}
	r := NewRouter(nil, nil, p)
	if _, err := r.Search(context.Background(), Query{EntityURNs: []string{"urn:a"}}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got.EntityURNs) != 1 || got.EntityURNs[0] != "urn:a" {
		t.Errorf("entity urns = %+v, want unchanged [urn:a]", got.EntityURNs)
	}
}

func TestRouter_AllProvidersErrorReturnsError(t *testing.T) {
	boom := errors.New("boom")
	p1 := &fakeProvider{name: "p1", scope: ScopeShared, err: boom}
	p2 := &fakeProvider{name: "p2", scope: ScopeShared, err: boom}
	r := NewRouter(nil, nil, p1, p2)

	_, err := r.Search(context.Background(), Query{Intent: "q"})
	if err == nil {
		t.Fatal("expected error when every queried provider fails")
	}
}

func TestRouter_PartialErrorTolerated(t *testing.T) {
	good := &fakeProvider{name: "good", scope: ScopeShared, hits: []Hit{{Source: "good", Ref: "g1", Score: 1}}}
	bad := &fakeProvider{name: "bad", scope: ScopeShared, err: errors.New("down")}
	r := NewRouter(nil, nil, good, bad)

	res, err := r.Search(context.Background(), Query{Intent: "q"})
	if err != nil {
		t.Fatalf("a single provider failure must not fail the search: %v", err)
	}
	if hits := flatHits(res); len(hits) != 1 || hits[0].Source != "good" {
		t.Errorf("expected the healthy provider's hit, got %+v", hits)
	}
}

func TestRouter_LimitCapsResults(t *testing.T) {
	hits := make([]Hit, 5)
	for i := range hits {
		hits[i] = Hit{Source: "p", Ref: string(rune('a' + i)), Score: float64(i)}
	}
	p := &fakeProvider{name: "p", scope: ScopeShared, hits: hits}
	r := NewRouter(nil, nil, p)

	res, err := r.Search(context.Background(), Query{Intent: "q", Limit: 3})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if hits := flatHits(res); len(hits) != 3 {
		t.Errorf("len = %d, want 3 (limit)", len(hits))
	}
}

func TestClampLimit(t *testing.T) {
	tests := []struct {
		in, want int
	}{
		{0, defaultLimit},
		{-5, defaultLimit},
		{3, 3},
		{maxLimit, maxLimit},
		{maxLimit + 1, maxLimit},
	}
	for _, tt := range tests {
		if got := clampLimit(tt.in); got != tt.want {
			t.Errorf("clampLimit(%d) = %d, want %d", tt.in, got, tt.want)
		}
	}
}

func TestRouter_Providers(t *testing.T) {
	p := &fakeProvider{name: "p", scope: ScopeShared}
	r := NewRouter(nil, nil, p)
	if got := r.Providers(); len(got) != 1 || got[0] != p {
		t.Errorf("Providers() = %+v, want [p]", got)
	}
}

func TestScope_String(t *testing.T) {
	if ScopeShared.String() != "shared" || ScopePerUser.String() != "per_user" {
		t.Errorf("unexpected Scope strings: %q %q", ScopeShared, ScopePerUser)
	}
	if Scope(99).String() != "unknown" {
		t.Errorf("unexpected unknown scope: %q", Scope(99))
	}
}

func TestCaller_Anonymous(t *testing.T) {
	if !(Caller{}).Anonymous() {
		t.Error("empty caller should be anonymous")
	}
	if (Caller{Email: "a@example.com"}).Anonymous() {
		t.Error("caller with email is not anonymous")
	}
	if (Caller{UserID: "u"}).Anonymous() {
		t.Error("caller with user id is not anonymous")
	}
}

// barrierProvider blocks in Search until every sibling provider has also entered
// Search, then returns its preset hit. The barrier can only release if fanOut runs
// the providers concurrently; a sequential fanOut would block on the first provider
// forever (caught by the test timeout).
type barrierProvider struct {
	name    string
	barrier *sync.WaitGroup
	ret     []Hit
}

func (barrierProvider) Scope() Scope   { return ScopeShared }
func (p barrierProvider) Name() string { return p.name }
func (p barrierProvider) Search(_ context.Context, _ Query) ([]Hit, error) {
	p.barrier.Done() // signal this provider has entered Search
	p.barrier.Wait() // unblock only once all providers have entered, proving concurrency
	return p.ret, nil
}

func TestFanOut_RunsProvidersConcurrentlyInRegistrationOrder(t *testing.T) {
	const n = 4
	var barrier sync.WaitGroup
	barrier.Add(n)
	providers := make([]Provider, n)
	for i := range n {
		providers[i] = barrierProvider{
			name:    fmt.Sprintf("p%d", i),
			barrier: &barrier,
			ret:     []Hit{{Source: fmt.Sprintf("p%d", i), Ref: fmt.Sprintf("r%d", i)}},
		}
	}
	r := NewRouter(nil, nil, providers...)

	done := make(chan []sourceResult, 1)
	go func() {
		pp := r.fanOut(context.Background(), Query{Intent: "x"}, candidateLimitPerSource).results
		done <- pp
	}()

	select {
	case pp := <-done:
		if len(pp) != n {
			t.Fatalf("len(perProvider) = %d, want %d", len(pp), n)
		}
		// Despite concurrent, nondeterministic completion, output keeps registration order.
		for i := range n {
			if got := pp[i].hits[0].Ref; got != fmt.Sprintf("r%d", i) {
				t.Errorf("perProvider[%d] ref = %q, want r%d (registration order not preserved)", i, got, i)
			}
		}
	case <-time.After(2 * time.Second):
		t.Fatal("fanOut did not finish: providers did not run concurrently (barrier never released)")
	}
}

// panicProvider panics in Search, modeling a provider that hits a nil-pointer or
// driver panic mid-request.
type panicProvider struct{ name string }

func (panicProvider) Scope() Scope                                 { return ScopeShared }
func (p panicProvider) Name() string                               { return p.name }
func (panicProvider) Search(context.Context, Query) ([]Hit, error) { panic("boom") }

func TestFanOut_RecoversProviderPanicWithoutBlankingSearch(t *testing.T) {
	good := &fakeProvider{name: "good", scope: ScopeShared, hits: []Hit{{Source: "good", Ref: "g1", Score: 1}}}
	bad := panicProvider{name: "bad"}
	r := NewRouter(nil, nil, bad, good)

	got := r.fanOut(context.Background(), Query{Intent: "x"}, candidateLimitPerSource)
	pp, attempted, failed, errs := got.results, got.attempted, got.failed, got.errs
	if attempted != 2 {
		t.Errorf("attempted = %d, want 2", attempted)
	}
	// The panic is recovered into a collected error, not a process crash.
	if len(errs) != 1 {
		t.Fatalf("errs = %d, want 1 (panic collected as an error)", len(errs))
	}
	if len(failed) != 1 || failed[0] != "bad" {
		t.Errorf("failed = %v, want the source that did not answer named", failed)
	}
	// The healthy provider's hits still surface: one panicking provider blanks neither
	// the search nor the server.
	if len(pp) != 1 || len(pp[0].hits) != 1 || pp[0].hits[0].Ref != "g1" {
		t.Errorf("perProvider = %+v, want only the good hit g1", pp)
	}
}

func TestRouter_UnknownSourcesReported(t *testing.T) {
	catalog := &fakeProvider{name: SourceCatalog, scope: ScopeShared, hits: []Hit{{Source: SourceCatalog, Ref: "d1", Score: 1}}}
	r := NewRouter(nil, nil, catalog)

	// A typo'd source alongside a valid one (plus a dup and a blank): the valid
	// source runs and only the unrecognized name is reported, case-folded and deduped.
	res, err := r.Search(context.Background(), Query{Intent: "q", Sources: []string{"catalog", "documnets", "CATALOG", "  "}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(res.UnknownSources) != 1 || res.UnknownSources[0] != "documnets" {
		t.Errorf("UnknownSources = %v, want [documnets]", res.UnknownSources)
	}
}

func TestRouter_KnownButUnregisteredSourcesAreNotUnknown(t *testing.T) {
	// Only a memory provider is registered, but naming other KNOWN sources (insights,
	// documents) is not a typo: they are scope/availability-filtered, not unknown.
	p := &fakeProvider{name: SourceMemory, scope: ScopeShared}
	r := NewRouter(nil, nil, p)
	res, err := r.Search(context.Background(), Query{Intent: "q", Sources: []string{"memory", "insights", "governance"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(res.UnknownSources) != 0 {
		t.Errorf("UnknownSources = %v, want empty (all are known source names)", res.UnknownSources)
	}
}

// TestKnownSourceNames_MatchesSourceConstants is the drift guard: it derives the
// source constants from the package source itself (every `Source<Name> = "<value>"`
// declaration, exported or not) so a new or renamed source is caught WITHOUT a hand-maintained
// parallel list. knownSourceNames must hold exactly those values: a constant missing
// from the map would mis-report a valid source as unknown, and an extra map entry
// would be a dead or typo'd name.
func TestKnownSourceNames_MatchesSourceConstants(t *testing.T) {
	re := regexp.MustCompile(`\b[Ss]ource[A-Za-z]+\s*=\s*"([a-zA-Z0-9_-]+)"`)
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f) //nolint:gosec // test scans its own package's source files
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			found[m[1]] = true
		}
	}
	if len(found) == 0 {
		t.Fatal("scan found no Source* constants; the regex or source layout changed")
	}
	for s := range found {
		if !knownSourceNames[s] {
			t.Errorf("Source constant %q is not in knownSourceNames (a source was added without updating the map)", s)
		}
	}
	for s := range knownSourceNames {
		if !found[s] {
			t.Errorf("knownSourceNames has %q with no matching Source* constant", s)
		}
	}
}
