package attribute

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/editdist"
)

const (
	maxName        = 80
	maxDescription = 500
	maxOptions     = 200
	// nearNames is how many letters apart two names still look alike.
	nearNames = 2
)

// fieldLabel is a group's, an attribute's or an option's name as people read it.
const fieldLabel = "label"

// errAdmin refuses a definition change by anyone but an administrator.
var errAdmin = notAllowed("attribute groups are defined by administrators")

// Alike is a name already in use that looks like a new one.
type Alike struct {
	Group     string `json:"group" example:"Client project"`
	Attribute string `json:"attribute,omitempty" example:"Client contact"`
	Option    string `json:"option,omitempty"`
	Type      string `json:"type,omitempty" example:"person"`
	Uses      int    `json:"uses"`
}

// AlikeError refuses a new name that looks like ones in use, naming them. The
// same request with New set is accepted.
type AlikeError struct {
	Names []Alike
}

func (*AlikeError) Error() string {
	return "a name that looks like this one is already in use; choose it, or say this one is new"
}

// newID is a fresh id.
func newID(prefix string) string {
	var b [10]byte
	_, _ = rand.Read(b[:])
	return prefix + hex.EncodeToString(b[:])
}

// NewValueID is a fresh id for a stored value.
func NewValueID() string { return newID("atv_") }

// InUseError refuses the delete of a group items use, saying how many.
type InUseError struct{ Msg string }

func (e *InUseError) Error() string { return e.Msg }

// Counts is how many items hold a value: by group and kind, by attribute, and
// by option.
type Counts struct {
	Groups     map[string]map[string]int
	Attributes map[string]int
	Options    map[string]int
}

// SaveGroup adds a group, or changes one named by its key. isNew says the
// administrator has seen the names that look alike.
func (s *Service) SaveGroup(ctx context.Context, who Who, g Group, isNew bool) (*Group, error) {
	if !who.Admin {
		return nil, errAdmin
	}
	if err := s.normalizeGroup(&g); err != nil {
		return nil, err
	}
	groups, err := s.Repo.Groups(ctx)
	if err != nil {
		return nil, err
	}
	if g.Key == "" {
		return s.newGroup(ctx, who, groups, g, isNew)
	}
	old := group(groups, g.Key)
	if old == nil {
		return nil, noGroup(g.Key)
	}
	if err := locked(old); err != nil {
		return nil, err
	}
	if !isNew && plain(old.Label) != plain(g.Label) {
		if err := s.alikeGroups(ctx, slices.DeleteFunc(slices.Clone(groups), func(o Group) bool { return o.ID == old.ID }), g.Label); err != nil {
			return nil, err
		}
	}
	g.ID, g.Position, g.Attributes = old.ID, old.Position, old.Attributes
	if err := s.Repo.UpdateGroup(ctx, &g); err != nil {
		return nil, err
	}
	s.record(ctx, who, "save_attribute_group", groupDetail(&g))
	return &g, nil
}

// DeleteGroup deletes a group nothing uses, with its attributes and their
// options. An item that has the group, or holds a value of one of its
// attributes, refuses it; a group on every project, epic or work item is used
// only by the ones that hold a value.
func (s *Service) DeleteGroup(ctx context.Context, who Who, key string) error {
	if !who.Admin {
		return errAdmin
	}
	groups, err := s.Repo.Groups(ctx)
	if err != nil {
		return err
	}
	g := group(groups, key)
	if g == nil {
		return ErrNotFound
	}
	if err := locked(g); err != nil {
		return err
	}
	used, err := s.Repo.DeleteGroup(ctx, g.ID)
	if err != nil {
		return err
	}
	if words := used.Words(g.everywhere, Kinds); words != "" {
		return &InUseError{Msg: words}
	}
	s.record(ctx, who, "delete_attribute_group", map[string]any{"group": g.Key, fieldLabel: g.Label})
	return nil
}

func (s *Service) newGroup(ctx context.Context, who Who, groups []Group, g Group, isNew bool) (*Group, error) {
	if !isNew {
		if err := s.alikeGroups(ctx, groups, g.Label); err != nil {
			return nil, err
		}
	}
	taken := make([]string, 0, len(groups))
	for _, o := range groups {
		taken = append(taken, o.Key)
	}
	g.ID, g.Key, g.Position, g.Attributes = newID("agr_"), keyFor(g.Label, taken), len(groups), []Attribute{}
	if err := s.Repo.InsertGroup(ctx, &g, who.Email); err != nil {
		return nil, err
	}
	s.record(ctx, who, "save_attribute_group", groupDetail(&g))
	return &g, nil
}

func groupDetail(g *Group) map[string]any {
	return map[string]any{
		"group": g.Key, fieldLabel: g.Label, "kinds": g.Kinds, "visibility": g.Visibility,
		"on_every_project": g.EveryProject, "on_every_epic": g.EveryEpic, "on_every_work_item": g.EveryWorkItem,
	}
}

func (s *Service) normalizeGroup(g *Group) error {
	g.Label, g.Description, g.Uses = strings.TrimSpace(g.Label), strings.TrimSpace(g.Description), nil
	if err := named("a group's name", g.Label); err != nil {
		return err
	}
	if len([]rune(g.Description)) > maxDescription {
		return refused(fmt.Sprintf("a group's description is at most %d characters", maxDescription))
	}
	if len(g.Kinds) == 0 {
		return refused("a group applies to at least one kind of item")
	}
	if at := slices.IndexFunc(g.Kinds, func(k string) bool { return !s.takes(k) }); at >= 0 {
		return refused(fmt.Sprintf("there is no kind %q; a group applies to %s", g.Kinds[at], strings.Join(Kinds, ", ")))
	}
	for _, k := range Kinds {
		if g.everywhere(k) && !g.appliesTo(k) {
			return refused("a group on every " + strings.ReplaceAll(k, "_", " ") + " applies to " + KindWord(k))
		}
	}
	return visibility(&g.Visibility, Readers)
}

// takes reports whether a group applies to a kind: entries alone for a log.
func (s *Service) takes(k string) bool {
	return s.Logs == (k == KindLogEntry) && (s.Logs || slices.Contains(Kinds, k))
}

// Kinds are the kinds of item that can carry a group, in the order offered.
var Kinds = []string{
	KindProject, KindEpic, KindWorkItem, "site", "application", "automation", "asset", "collection", "resource",
	"resource_folder", "knowledge_page", "prompt", "connection", "webhook_source",
}

func named(what, label string) error {
	if label == "" || len([]rune(label)) > maxName {
		return refused(fmt.Sprintf("%s is 1 to %d characters", what, maxName))
	}
	if len(words(label)) == 0 {
		return refused(what + " has a letter or a digit in it")
	}
	return nil
}

func visibility(v *string, unset string) error {
	if *v == "" {
		*v = unset
	}
	if *v != Readers && *v != Managers {
		return refused("visibility is readers or managers")
	}
	return nil
}

// keyFor is a key made from a label and not among taken: "Billing code" is
// billing-code, and the next one billing-code-2.
func keyFor(label string, taken []string) string {
	base := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			return r
		}
		return -1
	}, strings.Join(words(label), "-"))
	base = strings.Trim(base, "-")
	if base == "" {
		base = "item"
	}
	key := base
	for n := 2; slices.Contains(taken, key); n++ {
		key = fmt.Sprintf("%s-%d", base, n)
	}
	return key
}

// SaveAttribute adds an attribute to a group, or changes the one its key names.
// Its key and, while an item holds a value, its type stay. An option left out
// of a change stays too: options are retired or merged, never deleted. merging
// is the options that become others in the same step.
func (s *Service) SaveAttribute(ctx context.Context, who Who, groupKey string, a Attribute, merging []Merging) (*Attribute, error) {
	return s.saveInto(ctx, who, attributeSave{group: groupKey, attribute: a, merging: merging})
}

// SaveConfirmed is SaveAttribute for a name that is meant to be new although it
// looks like one in use.
func (s *Service) SaveConfirmed(ctx context.Context, who Who, groupKey string, a Attribute, merging []Merging) (*Attribute, error) {
	return s.saveInto(ctx, who, attributeSave{group: groupKey, attribute: a, merging: merging, isNew: true})
}

type attributeSave struct {
	group     string
	attribute Attribute
	merging   []Merging
	isNew     bool
}

func (s *Service) saveInto(ctx context.Context, who Who, save attributeSave) (*Attribute, error) {
	a, merging, isNew := save.attribute, save.merging, save.isNew
	if !who.Admin {
		return nil, errAdmin
	}
	g, err := s.checkedAttribute(ctx, save.group, &a, isNew)
	if err != nil {
		return nil, err
	}
	if a.Key == "" {
		err = s.newAttribute(ctx, who, g, &a)
	} else {
		err = s.changeAttribute(ctx, g, &a, merging, isNew)
	}
	if err != nil {
		return nil, err
	}
	s.record(ctx, who, "save_attribute", map[string]any{
		"attribute": name(g, &a), fieldLabel: a.Label, "type": a.Type, "visibility": a.Visibility, "retired": a.Retired,
	})
	for _, m := range merging {
		s.record(ctx, who, "merge_attribute_option", merged(name(g, &a), m.From, m.Into))
	}
	return &a, nil
}

// checkedAttribute is the group a goes into, once a is written the one way,
// its values are allowed and no other attribute is called alike.
func (s *Service) checkedAttribute(ctx context.Context, groupKey string, a *Attribute, isNew bool) (*Group, error) {
	groups, err := s.Repo.Groups(ctx)
	if err != nil {
		return nil, err
	}
	g, err := changeable(groups, groupKey)
	if err != nil {
		return nil, err
	}
	if err := normalizeAttribute(a, g.Visibility); err != nil {
		return nil, err
	}
	if old := g.attribute(a.Key); !isNew && (old == nil || plain(old.Label) != plain(a.Label)) {
		if err := s.alikeAttributes(ctx, groups, old, a.Label); err != nil {
			return nil, err
		}
	}
	return g, nil
}

// merged is what the record of a merged option says.
func merged(attribute, from, into string) map[string]any {
	return map[string]any{"attribute": attribute, "from": from, "into": into}
}

func (s *Service) newAttribute(ctx context.Context, who Who, g *Group, a *Attribute) error {
	taken := make([]string, 0, len(g.Attributes))
	for _, o := range g.Attributes {
		taken = append(taken, o.Key)
	}
	a.ID, a.GroupID, a.Key, a.Position, a.Retired = newID("atr_"), g.ID, keyFor(a.Label, taken), len(g.Attributes), false
	if err := textFits(a, nil); err != nil {
		return err
	}
	if _, err := placeOptions(a, nil, nil); err != nil {
		return err
	}
	return s.Repo.InsertAttribute(ctx, a, who.Email)
}

func (s *Service) changeAttribute(ctx context.Context, g *Group, a *Attribute, merging []Merging, isNew bool) error {
	old := g.attribute(a.Key)
	if old == nil {
		return refused(fmt.Sprintf("%s has no attribute %q", g.Label, a.Key))
	}
	a.ID, a.GroupID, a.Key, a.Position = old.ID, g.ID, old.Key, old.Position
	if err := s.fits(ctx, old, a); err != nil {
		return err
	}
	if err := textFits(a, old); err != nil {
		return err
	}
	moved, err := placeOptions(a, old.Options, merging)
	if err != nil {
		return err
	}
	if !isNew {
		if err := alikeOptions(g, a, old.Options); err != nil {
			return err
		}
	}
	return s.Repo.UpdateAttribute(ctx, a, moved)
}

// fits refuses a change the values already held do not fit.
func (s *Service) fits(ctx context.Context, old, a *Attribute) error {
	if old.Type == a.Type && (a.Multiple || !old.Multiple) {
		return nil
	}
	held, err := s.Repo.Holders(ctx, Test{AttributeID: old.ID, Type: old.Type})
	if err != nil {
		return err
	}
	if old.Type != a.Type && len(held) > 0 {
		return refused(fmt.Sprintf("%s holds values, so its type stays", old.Label))
	}
	if slices.ContainsFunc(held, func(e Entry) bool { return e.Position > 0 }) {
		return refused(fmt.Sprintf("an item holds several values for %s, so it keeps several", old.Label))
	}
	return nil
}

func normalizeAttribute(a *Attribute, unset string) error {
	a.Label, a.Help, a.Unit, a.Uses = strings.TrimSpace(a.Label), strings.TrimSpace(a.Help), strings.TrimSpace(a.Unit), nil
	if err := named("an attribute's name", a.Label); err != nil {
		return err
	}
	if !slices.Contains(Types, a.Type) {
		return refused("an attribute's type is one of " + strings.Join(Types, ", "))
	}
	if a.Multiple && !slices.Contains(severalTypes, a.Type) {
		return refused(fmt.Sprintf("only %s attributes hold several values", strings.Join(severalTypes, ", ")))
	}
	if a.Type != TypeWhole && a.Type != TypeNumber {
		a.Unit = ""
	}
	if err := startsIn(a); err != nil {
		return err
	}
	if a.Options == nil || a.Type != TypeChoice {
		a.Options = []Option{}
	}
	return visibility(&a.Visibility, unset)
}

// startsIn checks the currency an amount starts in.
func startsIn(a *Attribute) error {
	a.Currency = strings.ToUpper(strings.TrimSpace(a.Currency))
	if a.Type != TypeMoney {
		a.Currency = ""
	}
	if a.Currency == "" {
		return nil
	}
	if _, known := minorDigits(a.Currency); !known {
		return refused("a currency is its three-letter code, such as USD")
	}
	return nil
}

// placeOptions gives a choice's options their ids, keys and order, keeps the
// ones a change leaves out, merges those that become others, and refuses two
// that mean the same.
func placeOptions(a *Attribute, old []Option, merging []Merging) ([]Moved, error) {
	if a.Type != TypeChoice {
		return nil, nil
	}
	if err := keyOptions(a.Options, old); err != nil {
		return nil, err
	}
	for _, o := range old {
		if a.optionByID(o.ID) == nil {
			a.Options = append(a.Options, o)
		}
	}
	moved, err := mergeOptions(a, merging)
	if err != nil {
		return nil, err
	}
	for i := range a.Options {
		a.Options[i].Position = i
	}
	return moved, distinct(a)
}

// keyOptions gives each option the id and key it had, or new ones.
func keyOptions(options, old []Option) error {
	taken := []string{}
	for _, o := range old {
		taken = append(taken, o.Key)
	}
	for i := range options {
		o := &options[i]
		if err := normalizeOption(o); err != nil {
			return err
		}
		at := slices.IndexFunc(old, func(p Option) bool { return p.Key == o.Key && o.Key != "" })
		if at >= 0 {
			o.ID = old[at].ID
			continue
		}
		o.ID, o.Key = newID("ato_"), keyFor(o.Label, taken)
		taken = append(taken, o.Key)
	}
	return nil
}

func normalizeOption(o *Option) error {
	o.Label, o.Uses = strings.TrimSpace(o.Label), nil
	if err := named("an option's name", o.Label); err != nil {
		return err
	}
	aliases := []string{}
	for _, s := range o.Aliases {
		s = strings.TrimSpace(s)
		if s != "" && !slices.Contains(aliases, s) {
			aliases = append(aliases, s)
		}
	}
	o.Aliases = aliases
	return nil
}

// distinct refuses a choice with no option offered, with too many, or with two
// a spelling would mean.
func distinct(a *Attribute) error {
	if len(a.Options) == 0 {
		return refused(a.Label + " is a choice and lists its options")
	}
	if len(a.Options) > maxOptions {
		return refused(fmt.Sprintf("%s lists at most %d options", a.Label, maxOptions))
	}
	means := map[string]string{}
	for _, o := range a.Options {
		for _, s := range append([]string{o.Label}, o.Aliases...) {
			if other, used := means[plain(s)]; used && other != o.ID {
				return refused(fmt.Sprintf("%s: two options are spelled %q", a.Label, s))
			}
			means[plain(s)] = o.ID
		}
	}
	return nil
}

// Merge moves every value of one option to another, which then also means
// everything the first was spelled.
func (s *Service) Merge(ctx context.Context, who Who, of, from, into string) (*Attribute, error) {
	if !who.Admin {
		return nil, errAdmin
	}
	groups, err := s.Repo.Groups(ctx)
	if err != nil {
		return nil, err
	}
	g, a := byName(groups, of)
	if a == nil {
		return nil, refused(fmt.Sprintf("there is no attribute %q", of))
	}
	if err := locked(g); err != nil {
		return nil, err
	}
	src, dst := a.option(from), a.option(into)
	if src == nil || dst == nil || src.ID == dst.ID {
		return nil, refused("name two different options of " + a.Label)
	}
	gone, to := *src, withSpellings(*dst, *src)
	if err := s.Repo.Merge(ctx, a.ID, gone.ID, to); err != nil {
		return nil, err
	}
	s.record(ctx, who, "merge_attribute_option", merged(name(g, a), gone.Key, to.Key))
	out := *a
	out.Options = slices.DeleteFunc(slices.Clone(a.Options), func(o Option) bool { return o.ID == gone.ID })
	*out.optionByID(to.ID) = to
	return &out, nil
}

// withSpellings is an option that also means everything gone was spelled.
func withSpellings(to, gone Option) Option {
	aliases := slices.Clone(to.Aliases)
	for _, spelled := range append([]string{gone.Label, gone.Key}, gone.Aliases...) {
		if plain(spelled) != plain(to.Label) && !slices.ContainsFunc(aliases, func(x string) bool { return plain(x) == plain(spelled) }) {
			aliases = append(aliases, spelled)
		}
	}
	to.Aliases = aliases
	return to
}

// byName finds an attribute and its group by client-project.billing-code.
func byName(groups []Group, named string) (*Group, *Attribute) {
	groupKey, key, _ := strings.Cut(named, ".")
	g := group(groups, groupKey)
	if g == nil {
		return nil, nil
	}
	a := g.attribute(key)
	return g, a
}

// changeable is the group key names, refused when there is none or it is
// built in.
func changeable(groups []Group, key string) (*Group, error) {
	g := group(groups, key)
	if g == nil {
		return nil, noGroup(key)
	}
	return g, locked(g)
}

// locked refuses a change to a group the platform keeps (#3259): what an epic
// or a work item holds is the same in every deployment, and a project's board
// reads it by its fixed keys.
func locked(g *Group) error {
	if g != nil && g.Builtin {
		return refused(fmt.Sprintf("%s is built in: its name, attributes, options and order cannot be changed, and it cannot be deleted", g.Label))
	}
	return nil
}

// noGroup refuses a key no group has.
func noGroup(key string) error {
	return refused(fmt.Sprintf("there is no attribute group %s", sent(key)))
}

// OrderGroups places the groups in the order of keys.
func (s *Service) OrderGroups(ctx context.Context, who Who, keys []string) error {
	if !who.Admin {
		return errAdmin
	}
	groups, err := s.Repo.Groups(ctx)
	if err != nil {
		return err
	}
	ids := make([]string, 0, len(groups))
	for i, k := range keys {
		g := group(groups, k)
		if g == nil {
			return noGroup(k)
		}
		if err := lockedAt(groups, g, i); err != nil {
			return err
		}
		ids = append(ids, g.ID)
	}
	return s.Repo.OrderGroups(ctx, ids)
}

// lockedAt refuses an order that moves a built-in group from where it is:
// the portal sends every group's key, a built-in one's included, so one left
// in its place is no change to it.
func lockedAt(groups []Group, g *Group, at int) error {
	if at < len(groups) && groups[at].ID == g.ID {
		return nil
	}
	return locked(g)
}

// OrderAttributes places a group's attributes in the order of keys.
func (s *Service) OrderAttributes(ctx context.Context, who Who, groupKey string, keys []string) error {
	if !who.Admin {
		return errAdmin
	}
	groups, err := s.Repo.Groups(ctx)
	if err != nil {
		return err
	}
	g := group(groups, groupKey)
	if g == nil {
		return noGroup(groupKey)
	}
	if err := locked(g); err != nil {
		return err
	}
	ids := make([]string, 0, len(keys))
	for _, k := range keys {
		a := g.attribute(k)
		if a == nil {
			return refused(fmt.Sprintf("%s has no attribute %q", g.Label, k))
		}
		ids = append(ids, a.ID)
	}
	return s.Repo.OrderAttributes(ctx, g.ID, ids)
}

// alikeGroups refuses a group name that looks like one in use.
func (s *Service) alikeGroups(ctx context.Context, groups []Group, label string) error {
	n, err := s.Repo.Counts(ctx)
	if err != nil {
		return err
	}
	out := []Alike{}
	for _, g := range groups {
		if looksLike(label, g.Label, g.Key) {
			held := 0
			for _, c := range n.Groups[g.ID] {
				held += c
			}
			out = append(out, Alike{Group: g.Label, Uses: held})
		}
	}
	return alikeOr(out)
}

// alikeAttributes refuses an attribute name that looks like one in use, in any
// group. old is the attribute that gets the name, when there is one.
func (s *Service) alikeAttributes(ctx context.Context, groups []Group, old *Attribute, label string) error {
	n, err := s.Repo.Counts(ctx)
	if err != nil {
		return err
	}
	out := []Alike{}
	for _, g := range groups {
		for _, a := range g.Attributes {
			if !a.Retired && (old == nil || a.ID != old.ID) && looksLike(label, a.Label, a.Key) {
				out = append(out, Alike{Group: g.Label, Attribute: a.Label, Type: a.Type, Uses: n.Attributes[a.ID]})
			}
		}
	}
	return alikeOr(out)
}

// alikeOptions refuses an option added to a choice whose name looks like one
// the choice has.
func alikeOptions(g *Group, a *Attribute, old []Option) error {
	out := []Alike{}
	for _, added := range a.Options {
		if slices.ContainsFunc(old, func(o Option) bool { return o.ID == added.ID }) {
			continue
		}
		for _, o := range old {
			if looksLike(added.Label, append([]string{o.Label, o.Key}, o.Aliases...)...) {
				out = append(out, Alike{Group: g.Label, Attribute: a.Label, Option: o.Label})
			}
		}
	}
	return alikeOr(out)
}

func alikeOr(out []Alike) error {
	if len(out) == 0 {
		return nil
	}
	return &AlikeError{Names: out}
}

// looksLike reports whether a new name looks like one in use: the same words
// in any order, or one or two letters apart.
func looksLike(label string, inUse ...string) bool {
	for _, other := range inUse {
		a, b := words(label), words(other)
		slices.Sort(a)
		slices.Sort(b)
		if slices.Equal(a, b) {
			return true
		}
		x, y := plain(label), plain(other)
		// Two short names are two letters apart without looking alike.
		if editdist.Between(x, y) <= min(nearNames, min(len(x), len(y))/3) {
			return true
		}
	}
	return false
}
