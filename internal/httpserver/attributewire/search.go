package attributewire

import (
	"context"
	"errors"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/work"
	"github.com/txn2/mcp-data-platform/pkg/knowledge"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// Search finds items by their attributes for the platform's search (#3156).
type Search struct {
	finder *work.Finder
	actor  func(ctx context.Context) (project.Actor, bool)
	// base is the deployment's portal address, which an agent's result opens
	// an item under; the portal's own search links within itself.
	base string
}

// NewSearch is the search of finder's items for the caller on a context.
func NewSearch(finder *work.Finder, actor func(ctx context.Context) (project.Actor, bool), base string) *Search {
	return &Search{finder: finder, actor: actor, base: base}
}

// maxWords bounds the values a search's words are matched to; what they reach
// is bounded by the search's own limit.
const maxWords = 25

// ByWords is the items holding a value the words match and what is linked to
// the projects among them.
func (s *Search) ByWords(ctx context.Context, words string, _ int) ([]knowledge.AttributeItem, error) {
	who, ok := s.actor(ctx)
	if !ok {
		return nil, nil
	}
	held, err := s.finder.Attributes.Found(ctx, attribute.Who(who), words, maxWords)
	if err != nil || len(held) == 0 {
		return nil, searchError(err)
	}
	found, err := s.finder.ForValue(ctx, who, held)
	if middleware.GetPlatformContext(ctx) != nil {
		// An assistant's plain search leaves work out, as the work source does.
		delete(found, attribute.KindEpic)
		delete(found, attribute.KindWorkItem)
	}
	return s.items(ctx, found), searchError(err)
}

// ByFilter is every item a filter finds.
func (s *Search) ByFilter(ctx context.Context, f knowledge.AttributeFilter) ([]knowledge.AttributeItem, error) {
	who, ok := s.actor(ctx)
	if !ok {
		who = project.Actor{External: true}
	}
	var terms []attribute.Term
	var err error
	if len(f.Address) > 0 {
		terms, err = s.finder.Attributes.Address(ctx, attribute.Who(who), f.Address)
	} else {
		terms, err = s.finder.Attributes.Filter(ctx, attribute.Who(who), f.Filter)
	}
	if err != nil {
		return nil, searchError(err)
	}
	found, err := s.finder.Work(ctx, who, work.Query{Terms: terms, Sub: true})
	return s.items(ctx, found), searchError(err)
}

// searchError is err as the search reports it: a refusal in its own words, and
// anything else without its detail.
func searchError(err error) error {
	if refused, ok := errors.AsType[*attribute.RefusedError](err); ok {
		return &knowledge.RefusedError{Msg: refused.Msg}
	}
	return worded(err)
}

// items is found as search results, projects first and then each kind in a
// project's own order.
func (s *Search) items(ctx context.Context, found map[string][]work.Item) []knowledge.AttributeItem {
	out := []knowledge.AttributeItem{}
	base := ""
	if middleware.GetPlatformContext(ctx) != nil {
		base = s.base
	}
	for _, kind := range work.Kinds {
		for _, it := range found[kind] {
			one := knowledge.AttributeItem{Kind: kind, ID: it.ID, Name: it.Name, Reference: reference(it.Item)}
			if it.Path != "" {
				one.URL = base + it.Path
			}
			for _, r := range it.Reasons {
				one.Matched = append(one.Matched, r.Says())
			}
			out = append(out, one)
		}
	}
	return out
}

// reference is the citation of an item fetch reads, "" for a kind it does not.
func reference(it project.Item) string {
	switch it.Kind {
	case project.KindAsset:
		return knowledgepage.AssetRef(it.ID)
	case project.KindCollection:
		return knowledgepage.CollectionRef(it.ID)
	case project.KindResource:
		return knowledgepage.ResourceRef(it.ID)
	case project.KindPrompt:
		return knowledgepage.PromptRef(it.ID)
	case project.KindAutomation:
		return knowledgepage.ScriptRef(it.ID)
	case project.KindKnowledgePage:
		return knowledgepage.PageReference(it.ID)
	case project.KindConnection:
		kind, _ := it.Facts["kind"].(string)
		return knowledgepage.ConnectionRef(kind, it.Name)
	}
	return ""
}
