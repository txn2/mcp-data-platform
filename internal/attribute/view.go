package attribute

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Card is an item's attributes as its reader sees them.
type Card struct {
	Groups []GroupView `json:"groups"`
	// CanWrite is a reader who sets the values they read, CanManage one who
	// also adds and removes groups.
	CanWrite  bool `json:"can_write"`
	CanManage bool `json:"can_manage"`
	// Addable is the groups the reader may add to the item.
	Addable []GroupRef `json:"addable"`
	// Version names what the reader sees now. A change that sends it in
	// If-Match is refused when the item holds something else by then (#3328).
	Version string `json:"version" example:"9f86d081884c7d65"`
}

// GroupRef names a group a person can add.
type GroupRef struct {
	Key         string `json:"key" example:"equipment-review"`
	Label       string `json:"label" example:"Equipment review"`
	Description string `json:"description"`
}

// GroupView is a group an item carries with the values its reader sees.
type GroupView struct {
	Key          string `json:"key" example:"client-project"`
	Label        string `json:"label" example:"Client project"`
	Description  string `json:"description,omitempty"`
	EveryProject bool   `json:"on_every_project,omitempty"`
	// Held is how many values of the group the reader sees.
	Held       int    `json:"held"`
	Attributes []View `json:"attributes"`
}

// View is one attribute with what the item holds for it.
type View struct {
	Key         string   `json:"key" example:"billing-code"`
	Label       string   `json:"label" example:"Billing code"`
	Help        string   `json:"help,omitempty"`
	Type        string   `json:"type" example:"text"`
	Visibility  string   `json:"visibility" example:"readers"`
	Multiple    bool     `json:"multiple,omitempty"`
	Required    bool     `json:"required,omitempty"`
	Unit        string   `json:"unit,omitempty"`
	Currency    string   `json:"currency,omitempty"`
	ShowInLists bool     `json:"show_in_lists,omitempty"`
	Options     []Choice `json:"options,omitempty"`
	// Missing is a required attribute that holds no value.
	Missing bool        `json:"missing,omitempty"`
	Values  []ValueView `json:"values"`
	SetBy   string      `json:"set_by,omitempty" example:"dana@example.com"`
	SetAt   *time.Time  `json:"set_at,omitempty"`
}

// sight is how much of an item one reader sees.
type sight struct {
	who   Who
	level Level
}

func (v sight) reads(a *Attribute) bool {
	return v.level >= Manage || (v.level >= Read && !a.managersOnly())
}

// offered is the attributes of g that v reads and that take values.
func (v sight) offered(g *Group) []Choice {
	out := []Choice{}
	for i := range g.Attributes {
		if a := &g.Attributes[i]; !a.Retired && v.reads(a) {
			out = append(out, Choice{Key: a.Key, Label: a.Label})
		}
	}
	return out
}

// Of is an item's attributes as who sees them, ErrNotFound when they do not
// read the item.
func (s *Service) Of(ctx context.Context, who Who, kind, id string) (*Card, error) {
	level, err := s.level(ctx, who, kind, id)
	if err != nil {
		return nil, err
	}
	groups, err := s.Repo.Groups(ctx)
	if err != nil {
		return nil, err
	}
	added, held, err := s.holdings(ctx, kind, []string{id})
	if err != nil {
		return nil, err
	}
	out := &Card{
		Groups:   s.groupViews(ctx, sight{who, level}, carriedOf(groups, kind, added[id]), held[id]),
		CanWrite: level >= Write, CanManage: level >= Manage, Addable: []GroupRef{},
	}
	out.Version, _, _ = sight{who, level}.version(groups, added[id], held[id])
	if out.CanManage && !ofProject(kind) {
		out.Addable = addable(groups, kind, added[id])
	}
	return out, nil
}

// Views is the groups of several items as who sees them, by id: an item they
// do not read is left out.
func (s *Service) Views(ctx context.Context, who Who, kind string, ids []string) (map[string][]GroupView, error) {
	levels, err := s.levels(ctx, who, kind, ids)
	if err != nil {
		return nil, err
	}
	groups, err := s.Repo.Groups(ctx)
	if err != nil {
		return nil, err
	}
	added, held, err := s.holdings(ctx, kind, ids)
	if err != nil {
		return nil, err
	}
	out := map[string][]GroupView{}
	for id, level := range levels {
		if level >= Read {
			out[id] = s.groupViews(ctx, sight{who, level}, carriedOf(groups, kind, added[id]), held[id])
		}
	}
	return out, nil
}

// holdings is the groups added to items and what the items hold.
func (s *Service) holdings(ctx context.Context, kind string, ids []string) (added map[string][]string, held map[string][]Entry, err error) {
	if added, err = s.Repo.Carried(ctx, kind, ids); err != nil {
		return nil, nil, err
	}
	if held, err = s.Repo.Entries(ctx, kind, ids); err != nil {
		return nil, nil, err
	}
	return added, held, nil
}

// carriedOf is the groups an item carries, in order.
func carriedOf(groups []Group, kind string, added []string) []Group {
	out := []Group{}
	for i := range groups {
		if carries(&groups[i], kind, added) {
			out = append(out, groups[i])
		}
	}
	return out
}

func addable(groups []Group, kind string, added []string) []GroupRef {
	out := []GroupRef{}
	for i := range groups {
		g := &groups[i]
		if g.appliesTo(kind) && !g.Builtin && !carries(g, kind, added) {
			out = append(out, GroupRef{Key: g.Key, Label: g.Label, Description: g.Description})
		}
	}
	return out
}

// groupViews is the groups with the attributes v reads. An attribute v does not
// read is left out, not shown as empty, and a retired one is shown while the
// item holds it.
func (s *Service) groupViews(ctx context.Context, v sight, groups []Group, held []Entry) []GroupView {
	out := make([]GroupView, 0, len(groups))
	for i := range groups {
		g := &groups[i]
		gv := GroupView{Key: g.Key, Label: g.Label, Description: g.Description, EveryProject: g.EveryProject, Attributes: []View{}}
		for j := range g.Attributes {
			a := &g.Attributes[j]
			of := entriesOf(held, a.ID)
			if !v.reads(a) || (a.Retired && len(of) == 0) {
				continue
			}
			gv.Held += len(of)
			gv.Attributes = append(gv.Attributes, s.viewOf(ctx, v, a, of))
		}
		out = append(out, gv)
	}
	return out
}

func entriesOf(held []Entry, attributeID string) []Entry {
	out := []Entry{}
	for _, e := range held {
		if e.AttributeID == attributeID {
			out = append(out, e)
		}
	}
	slices.SortStableFunc(out, func(a, b Entry) int { return a.Position - b.Position })
	return out
}

func (s *Service) viewOf(ctx context.Context, v sight, a *Attribute, held []Entry) View {
	out := View{
		Key: a.Key, Label: a.Label, Help: a.Help, Type: a.Type, Visibility: a.Visibility, Multiple: a.Multiple, Required: a.Required,
		Unit: a.Unit, Currency: a.Currency, ShowInLists: a.ShowInLists, Missing: a.Required && !a.Retired && len(held) == 0,
		Values: []ValueView{},
	}
	for _, o := range a.Options {
		if !o.Retired {
			out.Options = append(out.Options, Choice{Key: o.Key, Label: o.Label})
		}
	}
	for _, e := range held {
		if out.SetAt == nil || e.SetAt.After(*out.SetAt) {
			at := e.SetAt
			out.SetBy, out.SetAt = e.SetBy, &at
		}
		out.Values = append(out.Values, s.valueView(ctx, v.who, a, e))
	}
	return out
}

// Show is a value as who reads it.
func (s *Service) Show(ctx context.Context, who Who, a *Attribute, e Entry) ValueView {
	return s.valueView(ctx, who, a, e)
}

func (s *Service) valueView(ctx context.Context, who Who, a *Attribute, e Entry) ValueView {
	if s.hidden(ctx, who, a, e) {
		return ValueView{Hidden: true}
	}
	out := ValueView{ID: e.ID, Value: e.typed(a), Text: e.shown(a), Label: e.Label, ByID: a.byID()}
	if a.Type == TypeChoice {
		o := a.optionByID(e.Text)
		out.Retired = o != nil && o.Retired
	}
	out.Left = a.Type == TypePerson && s.Left != nil && s.Left(e.Text)
	return out
}

// hidden reports whether an entry names a connection who does not see.
func (s *Service) hidden(ctx context.Context, who Who, a *Attribute, e Entry) bool {
	if a.Type != TypeConnection || who.Admin {
		return false
	}
	return s.ConnectionVisible == nil || !s.ConnectionVisible(ctx, who, e.Text)
}

// Definitions is the groups as who may use them: an administrator reads all of
// it, with how many items hold a value; anyone else the groups for kind ("" for
// every kind) without their retired attributes, and without the managers-only
// ones of a group they manage no item of.
func (s *Service) Definitions(ctx context.Context, who Who, kind string) ([]Group, error) {
	groups, err := s.Repo.Groups(ctx)
	if err != nil {
		return nil, err
	}
	if who.External && !who.Admin {
		return []Group{}, nil
	}
	out := []Group{}
	for i := range groups {
		g := groups[i]
		if kind != "" && !g.appliesTo(kind) {
			continue
		}
		manages := false
		if slices.ContainsFunc(g.Attributes, func(a Attribute) bool { return a.managersOnly() && !a.Retired }) {
			if manages, err = s.managesOne(ctx, who, &g); err != nil {
				return nil, err
			}
		}
		g.Attributes = slices.DeleteFunc(slices.Clone(g.Attributes), func(a Attribute) bool {
			return a.Retired || (a.managersOnly() && !manages)
		})
		out = append(out, g)
	}
	return out, nil
}

// Catalog is every group with its counts, for an administrator.
func (s *Service) Catalog(ctx context.Context, who Who) ([]Group, error) {
	if !who.Admin {
		return nil, errAdmin
	}
	groups, err := s.Repo.Groups(ctx)
	if err != nil {
		return nil, err
	}
	n, err := s.Repo.Counts(ctx)
	if err != nil {
		return nil, err
	}
	for i := range groups {
		g := &groups[i]
		g.Uses = map[string]int{}
		for _, k := range g.Kinds {
			g.Uses[k] = n.Groups[g.ID][k]
		}
		for j := range g.Attributes {
			a := &g.Attributes[j]
			held := n.Attributes[a.ID]
			a.Uses = &held
			for k := range a.Options {
				of := n.Options[a.Options[k].ID]
				a.Options[k].Uses = &of
			}
		}
	}
	return groups, nil
}

// plain is a spelling without its case, spaces, hyphens and underscores.
func plain(s string) string {
	return strings.Join(words(s), " ")
}

// words is a spelling's words, lowercased.
func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return r == ' ' || r == '-' || r == '_' || r == '\t' || r == '/' || r == '.'
	})
}

// InLists is the attributes of an item's groups that lists show.
func InLists(groups []GroupView) []View {
	out := []View{}
	for _, g := range groups {
		for _, a := range g.Attributes {
			if a.ShowInLists {
				out = append(out, a)
			}
		}
	}
	return out
}

// Held is the groups with only the attributes that hold a value, and without
// what only an editor needs.
func Held(groups []GroupView) []GroupView {
	out := []GroupView{}
	for _, g := range groups {
		if g.Held == 0 {
			continue
		}
		held := []View{}
		for _, a := range g.Attributes {
			if len(a.Values) > 0 {
				a.Options, a.Help = nil, ""
				held = append(held, a)
			}
		}
		g.Attributes, g.Description = held, ""
		out = append(out, g)
	}
	return out
}

// versionBytes is how much of the digest names a version.
const versionBytes = 8

// version names what one reader sees an item hold (#3328): the groups added to
// it and the values, by their ids, which stay the same for a value that is
// saved again unchanged. A value the reader does not read is left out, so the
// version tells them nothing of it and a change to it is none of theirs. by and
// at are the last of the values they read.
func (v sight) version(groups []Group, added []string, held []Entry) (name, by string, at time.Time) {
	sum := sha256.New()
	for _, id := range slices.Sorted(slices.Values(added)) {
		_, _ = fmt.Fprintf(sum, "%s\x00", id)
	}
	for i := range groups {
		for j := range groups[i].Attributes {
			a := &groups[i].Attributes[j]
			if !v.reads(a) {
				continue
			}
			for _, e := range entriesOf(held, a.ID) {
				_, _ = fmt.Fprintf(sum, "%s\x01%s\x00", a.ID, e.ID)
				if e.SetAt.After(at) {
					by, at = e.SetBy, e.SetAt
				}
			}
		}
	}
	return hex.EncodeToString(sum.Sum(nil)[:versionBytes]), by, at
}
