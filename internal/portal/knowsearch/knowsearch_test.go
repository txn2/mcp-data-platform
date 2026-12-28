package knowsearch

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/pkg/knowledge"
)

const orders = "mcp:dataset:(trino,warehouse,hive.sales.orders)"

// source answers what a real source does, and notes who asked.
type source struct {
	name string
	hits []knowledge.Hit
	err  error
}

func (s source) Name() string         { return s.name }
func (source) Scope() knowledge.Scope { return knowledge.ScopeShared }
func (s source) Search(context.Context, knowledge.Query) ([]knowledge.Hit, error) {
	return s.hits, s.err
}

func hit(src, ref, text string, score float64) knowledge.Hit {
	return knowledge.Hit{Source: src, Ref: ref, Reference: "mcp:x:" + ref, Text: text, Score: score}
}

func router() *knowledge.Router {
	term := hit(knowledge.SourceGovernance, "t1", "Glossary term: Return\nGoods a customer brings back.", 2)
	term.Reference, term.Names = "mcp:glossary_term:return", []string{"Return"}
	tag := hit(knowledge.SourceGovernance, "g1", "Tag: returns", 1)
	tag.Reference, tag.Names = "mcp:tag:returns", []string{"returns"}
	insight := hit(knowledge.SourceInsights, "i1", "Returns double after a holiday. Seen in three years.", 1)
	insight.EntityURNs, insight.CapturedBy, insight.Status = []string{orders}, "sam@example.com", "approved"
	rules := hit(knowledge.SourceKnowledgePages, "p1", "Shop rules\nWhat we take back.", 5)
	named := hit(knowledge.SourceKnowledgePages, "p2", "A return without a receipt", 1)
	rules.Names, named.Names = []string{"Shop rules"}, []string{"A return without a receipt"}
	return knowledge.NewRouter(nil, nil,
		source{name: knowledge.SourceKnowledgePages, hits: []knowledge.Hit{rules, named}},
		source{name: knowledge.SourceGovernance, hits: []knowledge.Hit{term, tag}},
		source{name: knowledge.SourceInsights, hits: []knowledge.Hit{insight}},
		source{name: knowledge.SourceCatalog, err: errors.New("down")},
	)
}

func ask(t *testing.T, s *Service, path string, into any) int {
	t.Helper()
	mux := http.NewServeMux()
	Mount(s, http.NotFoundHandler())(mux, access.New(access.Config{}))
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody)
	r = r.WithContext(access.ContextWithUser(r.Context(), &access.User{UserID: "ann", Email: "ann@example.com"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if into != nil {
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), into), w.Body.String())
	}
	return w.Code
}

func TestSearchAnswersOneOrderForEveryKind(t *testing.T) {
	var out Answer
	require.Equal(t, http.StatusOK, ask(t, &Service{Router: router()}, searchPath+"?q=return", &out))
	names := make([]string, 0, len(out.Items))
	for _, it := range out.Items {
		names = append(names, it.Kind+": "+it.Name)
	}
	assert.Equal(t, []string{
		"term: Return", "page: A return without a receipt", "tag: returns", "page: Shop rules", "insight: Returns double after a holiday",
	}, names, "the router's order: what is named for the word first, pages before tags, then what only says it (#3589)")
	assert.Equal(t, "Goods a customer brings back.", out.Items[0].Text)
	insight := out.Items[4]
	assert.Equal(t, "Seen in three years.", insight.Text)
	assert.Equal(t, []Table{{Reference: orders, Name: "orders"}}, insight.Tables)
	assert.Equal(t, "sam@example.com", insight.By)
	assert.True(t, out.WordsOnly)

	at := map[string]KindCount{}
	for _, k := range out.Kinds {
		at[k.Kind] = k
	}
	assert.Len(t, at, len(kinds))
	assert.Equal(t, KindCount{Kind: KindPage, Matched: 2}, at[KindPage])
	assert.Equal(t, 1, at[KindTerm].Matched)
	assert.Equal(t, 1, at[KindTag].Matched)
	assert.True(t, at[KindTable].Failed, "the kind that did not answer is named")
	assert.False(t, at[KindPage].Failed)
}

func TestSearchNarrowedToKindsKeepsTheOtherNumbers(t *testing.T) {
	var out Answer
	require.Equal(t, http.StatusOK, ask(t, &Service{Router: router()}, searchPath+"?q=return&kind=tag&kind=insight", &out))
	require.Len(t, out.Items, 2)
	for _, k := range out.Kinds {
		if k.Kind == KindPage {
			assert.Equal(t, 2, k.Matched)
		}
	}
}

func TestSearchRefusesInWords(t *testing.T) {
	s := &Service{Router: router()}
	for query, code := range map[string]int{
		"": http.StatusBadRequest, "?q=a": http.StatusBadRequest, "?q=" + strings.Repeat("a", 201): http.StatusBadRequest,
		"?q=return&kind=thing": http.StatusBadRequest, "?attr=group.region:is:North": http.StatusBadRequest,
	} {
		assert.Equal(t, code, ask(t, s, searchPath+query, nil), query)
	}
	down := &Service{Router: knowledge.NewRouter(nil, nil, source{name: "catalog", err: errors.New("down")})}
	assert.Equal(t, http.StatusInternalServerError, ask(t, down, searchPath+"?q=return", nil))
}

func TestKindsReadsTheNumbersOfTheLists(t *testing.T) {
	var mu sync.Mutex
	asked := []string{}
	lists := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/api/v1/portal/catalog/definitions/list":
			_, _ = w.Write([]byte(`{"total":5,"filters":{"kind":[{"value":"glossary_term","count":3},{"value":"glossary_node","count":1},{"value":"tag","count":1}]}}`))
		case "/api/v1/apis/list":
			_, _ = w.Write([]byte(`{"items":[{"operations":17},{"operations":4}]}`))
		case "/api/v1/portal/attribute-groups":
			_, _ = w.Write([]byte(`{"groups":[{"attributes":[{},{}]}]}`))
		case "/api/v1/portal/prompts/list":
			_, _ = w.Write([]byte(`{"total":1,"shows":{"all":9}}`))
		case "/api/v1/portal/sessions/list":
			w.WriteHeader(http.StatusForbidden)
		default:
			_, _ = w.Write([]byte(`{"total":7}`))
		}
	})
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, kindsPath, http.NoBody)
	got := map[string]*int{}
	for _, k := range held(r, lists, 2) {
		got[k.Kind] = k.Count
	}
	assert.Len(t, asked, len(counted))
	for kind, want := range map[string]int{
		KindPage: 7, KindTerm: 4, KindTag: 1, KindOperation: 21, KindAttribute: 2, KindPrompt: 9, KindConnection: 2,
	} {
		require.NotNil(t, got[kind], kind)
		assert.Equal(t, want, *got[kind], kind)
	}
	assert.Nil(t, got[KindSession], "a kind outside the caller's portal has no number")
}

// Every list a number is read from is a route the server has: one that is not
// there answers 404, and its kind is then without a number.
func TestTheListsWithNumbersAreRoutes(t *testing.T) {
	raw, err := os.ReadFile("../../apidocs/swagger.json")
	require.NoError(t, err)
	var api struct {
		Paths map[string]map[string]any `json:"paths"`
	}
	require.NoError(t, json.Unmarshal(raw, &api))
	for _, c := range counted {
		path, _, _ := strings.Cut(strings.TrimPrefix(c.path, "/api/v1"), "?")
		assert.Contains(t, api.Paths[path], "get", path)
	}
}
