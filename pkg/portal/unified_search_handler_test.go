package portal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
)

// fakeSearchRouter records the query it received and returns a canned result.
type fakeSearchRouter struct {
	got    SearchQuery
	result SearchResult
	err    error
}

func (f *fakeSearchRouter) Search(_ context.Context, q SearchQuery) (SearchResult, error) {
	f.got = q
	return f.result, f.err
}

func newSearchHandler(router SearchRouter, user *User, resolver PersonaResolver) *Handler {
	deps := Deps{
		SearchRouter:    router,
		AdminRoles:      []string{"admin"},
		PersonaResolver: resolver,
		RateLimit:       RateLimitConfig{RequestsPerMinute: 600, BurstSize: 100},
	}
	return NewHandler(deps, testAuthMiddleware(user))
}

func TestSearch_Unauthenticated(t *testing.T) {
	router := &fakeSearchRouter{}
	h := newSearchHandler(router, nil, nil)
	rec := doKP(h, "GET", "/api/v1/portal/search?q=churn", "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestSearch_RequiresQueryOrEntityURNs(t *testing.T) {
	router := &fakeSearchRouter{}
	h := newSearchHandler(router, kpViewer, nil)
	rec := doKP(h, "GET", "/api/v1/portal/search", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestSearch_ForwardsAndGroups(t *testing.T) {
	router := &fakeSearchRouter{result: SearchResult{
		Ranking: "hybrid",
		Groups: []SearchGroup{
			{Source: "catalog", Hits: []SearchHit{{Text: "daily_sales", Source: "catalog", Ref: "urn:1", Score: 0.9}}},
			{Source: "knowledge_pages", Hits: []SearchHit{{Text: "Fiscal Calendar", Source: "knowledge_pages", Ref: "kp1", Score: 0.8}}},
		},
		Coverage: []SearchCoverage{{Source: "catalog", Matched: 14, Shown: 1}},
	}}
	resolver := func([]string) *PersonaInfo { return &PersonaInfo{Name: "analyst", Tools: []string{"search"}} }
	h := newSearchHandler(router, kpViewer, resolver)

	rec := doKP(h, "GET", "/api/v1/portal/search?q=churn&sources=catalog,memory&entity_urns=urn:a&status=pending&limit=5", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}

	// Query forwarded with parsed params and resolved caller.
	if router.got.Intent != "churn" {
		t.Errorf("intent = %q, want churn", router.got.Intent)
	}
	if len(router.got.Sources) != 2 || router.got.Sources[0] != "catalog" || router.got.Sources[1] != "memory" {
		t.Errorf("sources = %v, want [catalog memory]", router.got.Sources)
	}
	if len(router.got.EntityURNs) != 1 || router.got.EntityURNs[0] != "urn:a" {
		t.Errorf("entity_urns = %v, want [urn:a]", router.got.EntityURNs)
	}
	if router.got.Status != "pending" || router.got.Limit != 5 {
		t.Errorf("status/limit = %q/%d, want pending/5", router.got.Status, router.got.Limit)
	}
	if router.got.Caller.Email != kpViewer.Email || router.got.Caller.Persona != "analyst" {
		t.Errorf("caller = %+v, want email=%s persona=analyst", router.got.Caller, kpViewer.Email)
	}

	var resp searchResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Count != 2 {
		t.Errorf("count = %d, want 2", resp.Count)
	}
	if resp.Ranking != "hybrid" || len(resp.Groups) != 2 || len(resp.Coverage) != 1 {
		t.Errorf("unexpected response: %+v", resp)
	}
}

func TestSearch_EntityURNsOnly(t *testing.T) {
	router := &fakeSearchRouter{}
	h := newSearchHandler(router, kpViewer, nil)
	rec := doKP(h, "GET", "/api/v1/portal/search?entity_urns=mcp:dataset:(trino,warehouse,c.s.x),mcp:tag:pii", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	want := []string{"mcp:dataset:(trino,warehouse,c.s.x)", "mcp:tag:pii"}
	if !slices.Equal(router.got.EntityURNs, want) {
		t.Errorf("entity_urns = %v, want %v: a comma inside a reference's tuple does not split it", router.got.EntityURNs, want)
	}
}

func TestSearch_RouterErrorReturns500(t *testing.T) {
	router := &fakeSearchRouter{err: errors.New("all providers down")}
	h := newSearchHandler(router, kpViewer, nil)
	rec := doKP(h, "GET", "/api/v1/portal/search?q=x", "")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
}

func TestSearch_NotRegisteredWithoutRouter(t *testing.T) {
	deps := Deps{
		AdminRoles: []string{"admin"},
		RateLimit:  RateLimitConfig{RequestsPerMinute: 600, BurstSize: 100},
	}
	h := NewHandler(deps, testAuthMiddleware(kpViewer))
	rec := doKP(h, "GET", "/api/v1/portal/search?q=x", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 (route should be absent)", rec.Code)
	}
}

func TestUserHasToolAccess(t *testing.T) {
	grants := func(tools ...string) PersonaResolver {
		return func([]string) *PersonaInfo { return &PersonaInfo{Name: "p", Tools: tools} }
	}
	tests := []struct {
		name     string
		user     *User
		resolver PersonaResolver
		want     bool
	}{
		{"nil user", nil, grants(access.ApplyKnowledgeTool), false},
		{"persona grants capability, no admin role", kpViewer, grants(access.ApplyKnowledgeTool, "search"), true},
		{"non-admin without capability denied", kpViewer, grants("search"), false},
		{"admin without capability still allowed (tool may be unregistered)", kpAdmin, grants("search"), true},
		{"no resolver falls back to admin role", kpAdmin, nil, true},
		{"no resolver, non-admin denied", kpViewer, nil, false},
		{"resolver returns nil falls back to admin", kpAdmin, func([]string) *PersonaInfo { return nil }, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newSearchHandler(nil, tt.user, tt.resolver)
			if got := h.userHasApplyKnowledge(tt.user); got != tt.want {
				t.Errorf("userHasApplyKnowledge = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestKnowledgePage_CreateByCapabilityNotRole proves the REST write gate grants
// on the apply_knowledge capability, not solely on admin role: a non-admin
// persona that is granted apply_knowledge may write, while a non-admin persona
// without it may not. (Admins are additionally allowed, since the tool may be
// unregistered on a deployment; see userHasApplyKnowledge.)
func TestKnowledgePage_CreateByCapabilityNotRole(t *testing.T) {
	t.Run("capability grants non-admin", func(t *testing.T) {
		store := &mockKnowledgePageStore{page: &knowledgepage.Page{ID: "kp1", Title: "X"}}
		deps := Deps{
			KnowledgePageStore: store,
			AdminRoles:         []string{"admin"},
			PersonaResolver: func([]string) *PersonaInfo {
				return &PersonaInfo{Name: "curator", Tools: []string{access.ApplyKnowledgeTool}}
			},
			RateLimit: RateLimitConfig{RequestsPerMinute: 600, BurstSize: 100},
		}
		h := NewHandler(deps, testAuthMiddleware(kpViewer))
		rec := doKP(h, "POST", "/api/v1/portal/knowledge-pages", `{"title":"X","body":"y"}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("capability create = %d, want 201 (body %s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("non-admin without capability is denied", func(t *testing.T) {
		store := &mockKnowledgePageStore{}
		deps := Deps{
			KnowledgePageStore: store,
			AdminRoles:         []string{"admin"},
			PersonaResolver:    func([]string) *PersonaInfo { return &PersonaInfo{Name: "readonly", Tools: []string{"search"}} },
			RateLimit:          RateLimitConfig{RequestsPerMinute: 600, BurstSize: 100},
		}
		h := NewHandler(deps, testAuthMiddleware(kpViewer))
		rec := doKP(h, "POST", "/api/v1/portal/knowledge-pages", `{"title":"X","body":"y"}`)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("non-admin-without-capability create = %d, want 403", rec.Code)
		}
		if store.inserted != nil {
			t.Error("store must not be written without apply_knowledge capability")
		}
	})
}

// TestSearch_CarriesWithheldCountsAndNotice proves the REST surface renders the
// persona boundary the router applied: per-source withheld counts plus the
// one-line explanation the UI shows, so a filtered result set never reads as an
// empty one.
func TestSearch_CarriesWithheldCountsAndNotice(t *testing.T) {
	router := &fakeSearchRouter{result: SearchResult{
		Ranking:  "lexical",
		Groups:   []SearchGroup{{Source: "catalog", Hits: []SearchHit{{Text: "orders", Source: "catalog", Ref: "urn:1"}}}},
		Coverage: []SearchCoverage{{Source: "catalog", Matched: 1, Shown: 1, Withheld: 2}},
		WithheldNotice: "2 results are hidden because your persona (analyst) is not granted the connections " +
			"they belong to in catalog. Ask an administrator to grant your persona access to the connections you need.",
	}}
	h := newSearchHandler(router, kpViewer, func([]string) *PersonaInfo { return &PersonaInfo{Name: "analyst"} })

	rec := doKP(h, "GET", "/api/v1/portal/search?q=orders", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}

	var resp searchResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Coverage) != 1 || resp.Coverage[0].Withheld != 2 {
		t.Errorf("coverage = %+v, want catalog withheld=2", resp.Coverage)
	}
	if resp.WithheldNotice == "" {
		t.Error("the response must carry the notice explaining the withheld count")
	}

	// The field is omitted entirely when nothing was withheld, so its presence is
	// a signal rather than boilerplate.
	router.result.WithheldNotice = ""
	router.result.Coverage = []SearchCoverage{{Source: "catalog", Matched: 1, Shown: 1}}
	rec = doKP(h, "GET", "/api/v1/portal/search?q=orders", "")
	if body := rec.Body.String(); strings.Contains(body, "withheld") {
		t.Errorf("nothing withheld should emit no withheld fields, got %s", body)
	}
}

// refusedSearchError is a search refused for what it asked.
type refusedSearchError struct{}

func (refusedSearchError) Error() string   { return "wrapped detail" }
func (refusedSearchError) Refusal() string { return "there is no attribute client-project.no-such" }

// TestSearch_ByAttributes: an attribute filter is enough to search by, every
// one is handed on as the address has it, and a refused one is a 400 in the
// words of the refusal.
func TestSearch_ByAttributes(t *testing.T) {
	router := &fakeSearchRouter{}
	h := newSearchHandler(router, kpViewer, nil)
	const at = "/api/v1/portal/search?attr=client-project.billing-code:is:A,B&attr=client-project.start:after:2026-01-01"
	if rec := doKP(h, "GET", at, ""); rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if want := []string{"client-project.billing-code:is:A,B", "client-project.start:after:2026-01-01"}; !slices.Equal(router.got.Attributes, want) {
		t.Errorf("attributes = %v, want %v", router.got.Attributes, want)
	}
	router.err = fmt.Errorf("searching: %w", refusedSearchError{})
	rec := doKP(h, "GET", at, "")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "there is no attribute") || strings.Contains(rec.Body.String(), "wrapped detail") {
		t.Errorf("a refused filter answered %d %s", rec.Code, rec.Body.String())
	}
}

// The words alone are asked for by name, and the caller goes along with their
// roles, which decide what of a kind they open (#3698, #3588).
func TestSearch_ByWordsAndWhoAsks(t *testing.T) {
	router := &fakeSearchRouter{}
	h := newSearchHandler(router, &User{UserID: "u9", Email: "boss@example.com", Roles: []string{"admin"}}, nil)
	for query, want := range map[string]bool{"q=churn": false, "q=churn&by=words": true, "q=churn&by=": false} {
		if rec := doKP(h, "GET", "/api/v1/portal/search?"+query, ""); rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d", query, rec.Code)
		}
		if router.got.ByWords != want {
			t.Errorf("%s: by words = %v", query, router.got.ByWords)
		}
		if c := router.got.Caller; !c.Admin || !slices.Equal(c.Roles, []string{"admin"}) {
			t.Errorf("%s: caller = %+v", query, c)
		}
	}
}

// The sources that did not answer are in the answer (#3699).
func TestSearch_NamesWhatDidNotAnswer(t *testing.T) {
	router := &fakeSearchRouter{result: SearchResult{Failed: []string{"assets", "memory"}}}
	h := newSearchHandler(router, kpViewer, nil)
	rec := doKP(h, "GET", "/api/v1/portal/search?q=churn", "")
	var resp searchResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !slices.Equal(resp.FailedSources, []string{"assets", "memory"}) || !strings.Contains(rec.Body.String(), `"failed_sources"`) {
		t.Errorf("answer = %s", rec.Body.String())
	}
	router.result = SearchResult{}
	if rec = doKP(h, "GET", "/api/v1/portal/search?q=churn", ""); strings.Contains(rec.Body.String(), "failed_sources") {
		t.Errorf("a full answer names %s", rec.Body.String())
	}
}
