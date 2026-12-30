package attribute

import (
	"context"
	"slices"
	"strings"
)

// Match is an item that holds a value a filter or a search looks for.
type Match struct {
	Kind      string `json:"kind" example:"project"`
	ItemID    string `json:"id"`
	Attribute string `json:"attribute" example:"client-project.billing-code"`
	Label     string `json:"label" example:"Billing code"`
	// Text is the value as it is shown, and ValueID the stored value's id.
	Text    string `json:"text,omitempty" example:"ACME-2041"`
	ValueID string `json:"-"`
	// Value is the value in the JSON form its type has, and ByID that a portal
	// address names it by its id.
	Value any  `json:"-"`
	ByID  bool `json:"-"`
	// Beside is the short word beside the value: Mobile, Office.
	Beside string `json:"-"`
}

// Holding is the items that match t themselves and that who sees the matched
// value on. With no kinds it looks at every kind the group applies to.
func (s *Service) Holding(ctx context.Context, who Who, t Term, kinds ...string) ([]Match, error) {
	if t.op == OpNotSet {
		return s.lacking(ctx, who, t, kinds)
	}
	held, err := s.Repo.Holders(ctx, t.test)
	if err != nil {
		return nil, err
	}
	return s.seen(ctx, who, []Group{t.group}, held, kinds)
}

// lacking is the items that carry the group and, as who sees them, hold no
// value for the attribute.
func (s *Service) lacking(ctx context.Context, who Who, t Term, kinds []string) ([]Match, error) {
	carriers, err := s.Repo.Carriers(ctx, t.group.ID)
	if err != nil {
		return nil, err
	}
	out := []Match{}
	for _, kind := range t.group.Kinds {
		if len(kinds) > 0 && !slices.Contains(kinds, kind) {
			continue
		}
		ids := carriers[kind]
		switch {
		case ofProject(kind) && t.group.everywhere(kind):
			ids, err = s.Repo.Work(ctx, kind, "")
		case ofProject(kind):
			ids, err = s.Repo.Work(ctx, kind, t.group.ID)
		case t.group.everywhere(kind):
			ids, err = s.every(ctx, kind)
		}
		if err != nil {
			return nil, err
		}
		lacks, err := s.lackingOf(ctx, who, t, kind, ids)
		if err != nil {
			return nil, err
		}
		out = append(out, lacks...)
	}
	return out, nil
}

func (s *Service) lackingOf(ctx context.Context, who Who, t Term, kind string, ids []string) ([]Match, error) {
	levels, err := s.levels(ctx, who, kind, ids)
	if err != nil {
		return nil, err
	}
	held, err := s.Repo.Entries(ctx, kind, ids)
	if err != nil {
		return nil, err
	}
	out := []Match{}
	for _, id := range ids {
		if (sight{who, levels[id]}).reads(&t.attr) && len(entriesOf(held[id], t.attr.ID)) == 0 {
			out = append(out, Match{Kind: kind, ItemID: id, Attribute: t.Name(), Label: t.attr.Label})
		}
	}
	return out, nil
}

// Found is the items holding a readers-level value the words of a search
// match, that who reads, at most limit of them, newest first: ACME-2041 finds
// what holds that billing code. Only readers-level values are kept where a
// search looks.
func (s *Service) Found(ctx context.Context, who Who, query string, limit int) ([]Match, error) {
	if strings.TrimSpace(query) == "" || (who.External && !who.Admin) {
		return []Match{}, nil
	}
	groups, err := s.Repo.Groups(ctx)
	if err != nil || len(groups) == 0 {
		return []Match{}, err
	}
	held, err := s.Repo.Found(ctx, query, optionsNamed(groups, query), max(limit, candidates))
	if err != nil {
		return nil, err
	}
	held = slices.DeleteFunc(held, func(e Entry) bool {
		_, a := byAttribute(groups, e.AttributeID)
		return a == nil || a.managersOnly()
	})
	found, err := s.seen(ctx, who, groups, held, nil)
	if err != nil {
		return nil, err
	}
	return found[:min(len(found), limit)], nil
}

// candidates is how many of the values a search's words match are judged: more
// than it answers, since values on items the searcher does not read are among
// them and must not crowd out the ones they do.
const candidates = 500

// optionsNamed is the ids of the options a query names, by label or alias.
func optionsNamed(groups []Group, query string) []string {
	said := " " + plain(query) + " "
	out := []string{}
	for _, g := range groups {
		for _, a := range g.Attributes {
			if a.managersOnly() {
				continue
			}
			for _, o := range a.Options {
				if o.namedIn(said) {
					out = append(out, o.ID)
				}
			}
		}
	}
	return out
}

// namedIn reports whether said, a query's plain words between spaces, holds the
// option's label or an alias.
func (o *Option) namedIn(said string) bool {
	return slices.ContainsFunc(append([]string{o.Label}, o.Aliases...), func(n string) bool {
		return plain(n) != "" && strings.Contains(said, " "+plain(n)+" ")
	})
}

// access is what who may do with the items held entries are of, and the
// groups added to each, by kind and item.
type access struct {
	levels map[string]map[string]Level
	added  map[string]map[string][]string
}

// readable reads it for the entries of kinds, or of every kind.
func (s *Service) readable(ctx context.Context, who Who, held []Entry, kinds []string) (*access, error) {
	byKind := map[string][]string{}
	for _, e := range held {
		if (len(kinds) == 0 || slices.Contains(kinds, e.Kind)) && !slices.Contains(byKind[e.Kind], e.ItemID) {
			byKind[e.Kind] = append(byKind[e.Kind], e.ItemID)
		}
	}
	out := &access{levels: map[string]map[string]Level{}, added: map[string]map[string][]string{}}
	for kind, ids := range byKind {
		var err error
		if out.levels[kind], err = s.levels(ctx, who, kind, ids); err != nil {
			return nil, err
		}
		if out.added[kind], err = s.Repo.Carried(ctx, kind, ids); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// seen is the held entries who sees, as matches: on an item they read, at the
// level the attribute needs, whose group the item carries.
func (s *Service) seen(ctx context.Context, who Who, groups []Group, held []Entry, kinds []string) ([]Match, error) {
	may, err := s.readable(ctx, who, held, kinds)
	if err != nil {
		return nil, err
	}
	out := []Match{}
	for _, e := range held {
		g, a := byAttribute(groups, e.AttributeID)
		if a == nil || !carries(g, e.Kind, may.added[e.Kind][e.ItemID]) ||
			!(sight{who, may.levels[e.Kind][e.ItemID]}).reads(a) || s.hidden(ctx, who, a, e) {
			continue
		}
		out = append(out, Match{Kind: e.Kind, ItemID: e.ItemID, Attribute: name(g, a), Label: a.Label, Text: e.shown(a), ValueID: e.ID, Value: e.typed(a), ByID: a.byID(), Beside: e.Label})
	}
	return out, nil
}

// ValueID is the id an address names a value by: the stored value equal to
// what was typed, on an item who sees it on, "" when there is none.
func (s *Service) ValueID(ctx context.Context, who Who, named string, value any) (string, error) {
	terms, err := s.terms(ctx, who, []namedCondition{{named, condition{Op: OpIs, Value: value}}})
	if err != nil {
		return "", err
	}
	found, err := s.Holding(ctx, who, terms[0])
	if err != nil || len(found) == 0 {
		return "", err
	}
	return found[0].ValueID, nil
}
