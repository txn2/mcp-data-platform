// Package knowsearch is the search of the portal's Knowledge pages (#3333): the
// router that assistants search with, answered in one order for every kind,
// each result with its name, its place, who changed it and when, the numbers
// for each kind, and the kinds that did not answer. It ranks nothing itself and
// changes nothing of what an assistant gets.
package knowsearch

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/sentence"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/knowledge"
)

// The kinds the page names.
const (
	KindPage       = "page"
	KindTable      = "table"
	KindTerm       = "term"
	KindTag        = "tag"
	KindInsight    = "insight"
	KindMemory     = "memory"
	KindAsset      = "asset"
	KindFile       = "file"
	KindPrompt     = "prompt"
	KindAutomation = "automation"
	KindCall       = "call"
	KindSession    = "session"
	KindOperation  = "operation"
	KindConnection = "connection"
	KindAttribute  = "attribute"
	KindFeedback   = "feedback"
	KindWork       = "work"
)

type kind struct{ name, source string }

// kinds are the kinds in the order the page lists them. Terms and tags come
// from one source.
var kinds = []kind{
	{KindPage, knowledge.SourceKnowledgePages},
	{KindTable, knowledge.SourceCatalog},
	{KindTerm, knowledge.SourceGovernance},
	{KindTag, knowledge.SourceGovernance},
	{KindInsight, knowledge.SourceInsights},
	{KindMemory, knowledge.SourceMemory},
	{KindAsset, knowledge.SourceAssets},
	{KindFile, knowledge.SourceResources},
	{KindPrompt, knowledge.SourcePrompts},
	{KindAutomation, knowledge.SourceScripts},
	{KindCall, knowledge.SourceCalls},
	{KindSession, knowledge.SourceSessions},
	{KindOperation, knowledge.SourceEndpoints},
	{KindConnection, knowledge.SourceConnections},
	{KindAttribute, knowledge.SourceAttributes},
	{KindFeedback, knowledge.SourceFeedback},
	{KindWork, knowledge.SourceWork},
}

// mostResults is what one search shows: one more word helps more than another
// page.
const mostResults = 50

// Result is one thing found.
type Result struct {
	Kind string `json:"kind" example:"page"`
	// ID is the thing's own id, and Reference what an assistant fetches it by.
	ID        string `json:"id" example:"kp_1"`
	Reference string `json:"reference,omitempty" example:"mcp:knowledge_page:kp_1"`
	Name      string `json:"name" example:"Returns without a receipt"`
	// Text is what it says: of a page the passage around the words, when its
	// text holds them.
	Text string `json:"text" example:"Take it back when the label is still on it, and give a gift card."`
	// Place is where it stands: a page's project, a table's connection and
	// schema, a term's group.
	Place string `json:"place,omitempty" example:"Warehouse, hive.sales"`
	// By is who made or found it, and ChangedAt when it was last changed.
	By        string     `json:"by,omitempty" example:"sam@example.com"`
	ChangedAt *time.Time `json:"changed_at,omitempty"`
	// Status is that of an insight, a prompt, an automation or feedback.
	Status string `json:"status,omitempty" example:"approved"`
	// Tables are the tables it is about.
	Tables []Table `json:"tables"`
	// Words are the words to mark in name and text: those the search is in, as
	// they stand there. Empty when it was found by its meaning.
	Words []string `json:"words" example:"Returned"`
	// Matched says how it was found by an attribute: the label and value, and
	// what it was found through. They are not words of its text.
	Matched []string `json:"matched" example:"Region North, through Stores"`
	// Path is where the portal opens it, for a kind whose page is not at its id.
	Path string `json:"path,omitempty" example:"/portal/sites/acme-web"`
}

// Table is a table a result is about.
type Table struct {
	Reference string `json:"reference" example:"mcp:dataset:(trino,warehouse,hive.sales.orders)"`
	Name      string `json:"name" example:"orders"`
}

// KindCount is how many things of a kind were found.
type KindCount struct {
	Kind    string `json:"kind" example:"page"`
	Matched int    `json:"matched" example:"14"`
	// More is true when there are more than matched says.
	More bool `json:"more"`
	// Hidden is how many belong to a connection the caller does not reach.
	Hidden int `json:"hidden" example:"0"`
	// Failed is true when this kind did not answer: its results are missing.
	Failed bool `json:"failed"`
}

// Answer is a search's answer.
type Answer struct {
	Items []Result `json:"items"`
	// Kinds are all kinds of this deployment that were looked through, whatever
	// kinds the search is narrowed to.
	Kinds  []KindCount `json:"kinds"`
	Hidden int         `json:"hidden" example:"0"`
	// WordsOnly is true when only the words were compared and not what they
	// mean, since nothing here can compare meanings, or it did not answer.
	WordsOnly bool `json:"words_only"`
}

// Asked is one search.
type Asked struct {
	Text       string
	Kinds      []string
	Attributes []string
	Caller     knowledge.Caller
	// Opens is the libraries of files the caller opens.
	Opens Opens
}

// Router is the search assistants use.
type Router interface {
	Search(ctx context.Context, q knowledge.Query) (knowledge.Result, error)
	Reachable(caller knowledge.Caller) int
}

// Service answers searches.
type Service struct {
	Router Router
	Details
	// OpensOf is the libraries of files whoever sent a request opens, nil when
	// that cannot be read.
	OpensOf func(*http.Request) Opens
}

// Search looks through every kind. Narrowed to some, it looks a second time
// beside the first, through those alone and deeper, so that the numbers of the
// other kinds stay.
func (s *Service) Search(ctx context.Context, in Asked) (*Answer, error) {
	var all, only knowledge.Result
	sources := sourcesOf(in.Kinds)
	g, gctx := errgroup.WithContext(ctx)
	look := func(into *knowledge.Result, of []string) {
		g.Go(func() (err error) {
			*into, err = s.Router.Search(gctx, knowledge.Query{
				Intent: in.Text, Sources: of, Caller: in.Caller, Limit: mostResults,
				Attributes: knowledge.AttributeFilter{Address: in.Attributes},
			})
			return err
		})
	}
	look(&all, sourcesOf(nil))
	if len(in.Kinds) > 0 {
		look(&only, sources)
	}
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("searching: %w", err)
	}
	out := &Answer{Kinds: tally(all), Items: []Result{}, WordsOnly: all.Ranking == "lexical"}
	for _, k := range out.Kinds {
		out.Hidden += k.Hidden
	}
	shown := all
	if len(in.Kinds) > 0 {
		shown = only
	}
	for _, h := range ranked(shown, in.Text) {
		r := resultOf(h)
		if len(in.Kinds) == 0 || slices.Contains(in.Kinds, r.Kind) {
			out.Items = append(out.Items, r)
		}
	}
	if err := s.fill(ctx, out.Items, in.Text, in.Opens); err != nil {
		return nil, err
	}
	return out, s.markWords(ctx, out.Items, in.Text)
}

// sourcesOf is the sources of kinds, of all without one.
func sourcesOf(names []string) []string {
	out := []string{}
	for _, k := range kinds {
		if (len(names) == 0 || slices.Contains(names, k.name)) && !slices.Contains(out, k.source) {
			out = append(out, k.source)
		}
	}
	return out
}

// tally is the numbers for each kind. Terms and tags share a source, whose
// number is told apart by what was found.
func tally(res knowledge.Result) []KindCount {
	found := map[string]int{}
	for _, g := range res.Groups {
		for i := range g.Hits {
			found[kindOf(&g.Hits[i])]++
		}
	}
	covered := map[string]knowledge.SourceCoverage{}
	for _, c := range res.Coverage {
		covered[c.Source] = c
	}
	out := make([]KindCount, 0, len(kinds))
	for _, k := range kinds {
		c := covered[k.source]
		n := KindCount{Kind: k.name, Matched: c.Matched, More: c.MatchedCapped, Hidden: c.Withheld, Failed: slices.Contains(res.Failed, k.source)}
		if k.source == knowledge.SourceGovernance {
			n.Matched, n.More, n.Hidden = found[k.name], c.Matched > c.Shown || c.MatchedCapped, 0
		}
		out = append(out, n)
	}
	return out
}

// ranked is the results of all kinds in one order: those whose name holds
// every word first, then by how well each matched within its kind.
func ranked(res knowledge.Result, text string) []knowledge.Hit {
	words := strings.Fields(strings.ToLower(text))
	named := func(h *knowledge.Hit) bool {
		name, _ := nameOf(h)
		name = strings.ToLower(name)
		return len(words) > 0 && !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(name, w) })
	}
	type placed struct {
		hit   knowledge.Hit
		named bool
	}
	all := []placed{}
	for _, g := range res.Groups {
		for i := range g.Hits {
			all = append(all, placed{g.Hits[i], named(&g.Hits[i])})
		}
	}
	slices.SortStableFunc(all, func(a, b placed) int {
		switch {
		case a.named != b.named:
			if a.named {
				return -1
			}
			return 1
		case a.hit.Score > b.hit.Score:
			return -1
		case a.hit.Score < b.hit.Score:
			return 1
		}
		return 0
	})
	out := make([]knowledge.Hit, 0, len(all))
	for i := range all {
		out = append(out, all[i].hit)
	}
	return out
}

func kindOf(h *knowledge.Hit) string {
	if h.Source == knowledge.SourceGovernance {
		if ref, err := catalog.ParseRef(h.Reference); err == nil && ref.Kind != catalog.KindGlossaryTerm && ref.Kind != catalog.KindGlossaryNode {
			return KindTag
		}
		return KindTerm
	}
	for _, k := range kinds {
		if k.source == h.Source {
			return k.name
		}
	}
	return h.Source
}

// nameOf splits what a source answers into a name and the rest: the first line,
// and for something only written down its first sentence.
func nameOf(h *knowledge.Hit) (name, rest string) {
	text := strings.TrimSpace(h.Text)
	switch h.Source {
	case knowledge.SourceInsights, knowledge.SourceMemory:
		return sentence.First(text)
	case knowledge.SourceGovernance:
		if _, after, ok := strings.Cut(text, ": "); ok {
			text = after
		}
	}
	name, rest, _ = strings.Cut(text, "\n")
	return strings.TrimSpace(name), strings.TrimSpace(rest)
}

func resultOf(h knowledge.Hit) Result {
	r := Result{
		Kind: kindOf(&h), ID: h.Ref, Reference: h.Reference, By: h.CapturedBy, Status: h.Status, Path: h.PortalURL,
		Matched: h.Matched, Tables: []Table{}, Words: []string{},
	}
	if r.Matched == nil {
		r.Matched = []string{}
	}
	r.Name, r.Text = nameOf(&h)
	for _, urn := range h.EntityURNs {
		ref, err := catalog.ParseRef(urn)
		if err != nil || ref.Kind != catalog.KindDataset || len(ref.Path) == 0 || urn == h.Reference {
			continue
		}
		r.Tables = append(r.Tables, Table{Reference: urn, Name: ref.Path[len(ref.Path)-1]})
	}
	if ref, err := catalog.ParseRef(h.Reference); err == nil && ref.Kind == catalog.KindDataset && len(ref.Path) > 1 {
		r.Place = ref.Connection + ", " + strings.Join(ref.Path[:len(ref.Path)-1], ".")
	}
	return r
}
