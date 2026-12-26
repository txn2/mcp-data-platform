package graph

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

const (
	resolvePath = "/api/v1/portal/knowledge-pages/refs/resolve"
	// resolvedAtOnce keeps an answer of the resolve route within what
	// bulkroute reads of it.
	resolvedAtOnce = 50
	// foundPerKind is how many items of each kind a name finds.
	foundPerKind = 8
)

// NamedBy resolves references by the route the pages do it with, which has the
// rule for every kind.
func NamedBy(routes http.Handler) Named {
	return func(r *http.Request, refs []string) (map[string]Node, error) {
		calls := []bulkroute.Call{}
		for some := range slices.Chunk(refs, resolvedAtOnce) {
			calls = append(calls, bulkroute.Call{
				Method: http.MethodPost, Path: resolvePath,
				Body: map[string][]string{"urns": some},
			})
		}
		out := map[string]Node{}
		for _, a := range bulkroute.Ask(r, routes, calls) {
			var got struct {
				Refs []struct {
					URN, Type, Label   string
					Exists, Accessible bool
				} `json:"refs"`
			}
			if a.Status != http.StatusOK || json.Unmarshal(a.Body, &got) != nil {
				return nil, errors.New("the names of the items of the graph could not be read")
			}
			for _, ref := range got.Refs {
				switch {
				case ref.Accessible && ref.Exists:
					out[ref.URN] = Node{Kind: ref.Type, Name: ref.Label}
				case ref.Accessible:
					// What is gone has no name but its reference.
					out[ref.URN] = Node{Kind: ref.Type, Name: strings.TrimPrefix(ref.Label, ref.URN), State: Deleted}
				}
			}
		}
		return out, nil
	}
}

// Match is an item found by its name.
type Match struct {
	Ref  string `json:"ref" example:"mcp:dataset:(trino,warehouse,hive.sales.orders)"`
	Kind string `json:"kind" example:"dataset"`
	Name string `json:"name" example:"orders"`
	// Where tells items of one name apart: a table's connection and path.
	Where string `json:"where,omitempty" example:"warehouse, hive.sales.orders"`
}

// listed is an item as one of the lists answers it, with the fields that some
// of them have.
type listed struct {
	ID          string `json:"id"`
	Reference   string `json:"reference"`
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	Title       string `json:"title"`
	DisplayName string `json:"display_name"`
	Connection  string `json:"connection"`
	Path        string `json:"path"`
}

// dataset is the kind of a table.
const dataset = string(catalog.KindDataset)

// definitions are the kinds of the one list that holds several.
var definitions = []catalog.Kind{catalog.KindGlossaryTerm, catalog.KindTag, catalog.KindDomain, catalog.KindDataProduct}

type source struct{ kind, prefix, path string }

// sources are the lists a name is looked for in. Each holds what the caller may
// open, by its own rule, so there is no second one here.
var sources = []source{
	{knowledgepage.RefTargetKnowledgePage, refscheme.KnowledgePage, "/api/v1/portal/knowledge-pages/list?per_page=8&q="},
	{"", "", "/api/v1/portal/catalog/definitions/list?per_page=8&q="},
	{dataset, "", "/api/v1/portal/catalog/tables/list?per_page=8&q="},
	{knowledgepage.RefTargetResource, refscheme.Resource, "/api/v1/resources?limit=8&q="},
	{knowledgepage.RefTargetAsset, refscheme.Asset, "/api/v1/portal/assets/list?per_page=8&q="},
	{knowledgepage.RefTargetCollection, refscheme.Collection, "/api/v1/portal/collections/list?per_page=8&q="},
	{knowledgepage.RefTargetScript, refscheme.Script, "/api/v1/portal/scripts/list?per_page=8&q="},
	{knowledgepage.RefTargetPrompt, refscheme.Prompt, "/api/v1/portal/prompts/list?show=mine&per_page=8&q="},
	{knowledgepage.RefTargetPrompt, refscheme.Prompt, "/api/v1/portal/prompts/list?show=library&per_page=8&q="},
}

// find looks a name up in every list at once. A list the caller does not reach
// at all, or that is not there on this deployment, finds nothing.
func find(r *http.Request, routes http.Handler, text string, kinds []string) []Match {
	asked := []source{}
	calls := []bulkroute.Call{}
	for _, s := range sources {
		if len(kinds) == 0 || contains(kinds, s.kind) {
			asked = append(asked, s)
			calls = append(calls, bulkroute.Call{Method: http.MethodGet, Path: s.path + url.QueryEscape(text)})
		}
	}
	out, seen := []Match{}, map[string]bool{}
	for i, a := range bulkroute.Ask(r, routes, calls) {
		var got struct {
			Items     []listed `json:"items"`
			Resources []listed `json:"resources"`
		}
		if a.Status != http.StatusOK || json.Unmarshal(a.Body, &got) != nil {
			continue
		}
		items := slices.Concat(got.Items, got.Resources)
		for _, it := range items[:min(len(items), foundPerKind)] {
			if m := asked[i].match(it); !seen[m.Ref] {
				seen[m.Ref], out = true, append(out, m)
			}
		}
	}
	return out
}

func contains(kinds []string, kind string) bool {
	return slices.ContainsFunc(kinds, func(k string) bool {
		return k == kind || (kind == "" && slices.Contains(definitions, catalog.Kind(k)))
	})
}

func (s source) match(it listed) Match {
	m := Match{Ref: it.Reference, Kind: s.kind, Name: first(it.Title, it.DisplayName, it.Name)}
	if s.prefix != "" {
		m.Ref = s.prefix + it.ID
	}
	if m.Kind == "" {
		m.Kind = it.Kind
	}
	if s.kind == dataset {
		m.Where = it.Connection + ", " + it.Path
	}
	return m
}

func first(names ...string) string {
	for _, n := range names {
		if n != "" {
			return n
		}
	}
	return ""
}
