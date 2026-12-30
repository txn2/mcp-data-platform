package attribute

import (
	"context"
	"database/sql"
	"fmt"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/attribute/usecount"
	"github.com/txn2/mcp-data-platform/internal/secretscan"
)

// Who is who is asking.
type Who struct {
	Email    string
	Personas []string
	Admin    bool
	// External is a person of an external persona, who reads no attributes.
	External bool
	// Agent is a call an agent made.
	Agent bool
	// Subject and Roles are the caller's identity as authenticated.
	Subject string
	Roles   []string
}

// Level is what someone may do with an item's attributes.
type Level int

// The levels, weakest first. Write sets the values its holder reads; Manage
// also reads and sets the managers-only ones, and adds and removes groups.
const (
	None Level = iota
	Read
	Write
	Manage
)

// Access answers each kind's own rule.
type Access interface {
	// Levels is what who may do with each of the named items of kind. An item
	// it leaves out is one they do not read.
	Levels(ctx context.Context, who Who, kind string, ids []string) (map[string]Level, error)
	// Every is every item of kind, for the groups that appear on all of them.
	Every(ctx context.Context, kind string) ([]string, error)
}

// Repo is what the service keeps attributes in.
//
// Each write of a definition is in the Change Log under the author the
// context names, and is refused when it is based on an older version.
type Repo interface {
	// Groups is every group with its attributes and their options, in order,
	// retired ones included.
	Groups(ctx context.Context) ([]Group, error)
	InsertGroup(ctx context.Context, g *Group, by string) error
	UpdateGroup(ctx context.Context, g *Group) error
	// DeleteGroup deletes a group nothing uses with its attributes, and
	// deletes nothing when something does, answering what. The count and the
	// delete are one step no write to the group's items comes between.
	DeleteGroup(ctx context.Context, id string) (usecount.Usage, error)
	InsertAttribute(ctx context.Context, a *Attribute, by string) error
	// UpdateAttribute writes a and its options: one with an id is changed, one
	// without is added, and none is removed but those moved, whose values
	// become another's in the same step.
	UpdateAttribute(ctx context.Context, a *Attribute, moved []Moved) error
	// Merge moves every value of option from to into, whose new aliases are
	// given, and removes from.
	Merge(ctx context.Context, attributeID, from string, into Option) error
	// Order places the named groups, or a group's attributes, in this order.
	OrderGroups(ctx context.Context, ids []string) error
	OrderAttributes(ctx context.Context, groupID string, ids []string) error
	// Counts is how many items hold a value.
	Counts(ctx context.Context) (Counts, error)
	// Carried is the ids of the groups added to each item.
	Carried(ctx context.Context, kind string, ids []string) (map[string][]string, error)
	// Carriers is the items a group was added to, by kind.
	Carriers(ctx context.Context, groupID string) (map[string][]string, error)
	// Switches is what applies to a project's epics and work items of what its
	// Leads and those of the projects above it chose: for each group and kind
	// the nearest choice.
	Switches(ctx context.Context, project string) ([]Switch, error)
	// Turn records a choice, or takes it back when the project then has what
	// the ones above it have, and runs then in the same transaction.
	Turn(ctx context.Context, to Switch, by string, then func(ctx context.Context, tx *sql.Tx) error) error
	// OnIn is the projects a group is turned on in, by kind.
	OnIn(ctx context.Context, groupID string) (map[string][]string, error)
	// Work is the epics or the work items of every project a group is turned on
	// in, or of every project when it names none.
	Work(ctx context.Context, kind, groupID string) ([]string, error)
	// Entries is what each item holds, whether or not it carries the group.
	Entries(ctx context.Context, kind string, ids []string) (map[string][]Entry, error)
	// Entry is one stored value, ErrNotFound when none has the id.
	Entry(ctx context.Context, id string) (*Entry, error)
	// Holders is the entries a test matches.
	Holders(ctx context.Context, t Test) ([]Entry, error)
	// Found is the readers-level entries the words of a search match.
	Found(ctx context.Context, words string, options []string, limit int) ([]Entry, error)
	Write(ctx context.Context, w Change) error
	// WriteIn is Write inside a transaction of the caller's.
	WriteIn(ctx context.Context, tx *sql.Tx, w Change) error
}

// Service applies the rules.
type Service struct {
	Repo   Repo
	Access Access
	// Logs is a service whose groups are logs, over the store of them.
	Logs bool
	// Secrets refuses a value holding a credential.
	Secrets secretscan.Detector
	// Person reports whether an address is someone in the people directory;
	// nil checks the address's form alone.
	Person func(ctx context.Context, email string) (bool, error)
	// Left reports whether an address is a person whose access was taken away;
	// nil says it of nobody.
	Left func(email string) bool
	// ConnectionVisible reports whether who sees a connection by name; nil
	// shows none, so a connection reads as set without its name.
	ConnectionVisible func(ctx context.Context, who Who, name string) bool
	// Record keeps a change in the audit log; nil keeps none.
	Record func(ctx context.Context, who Who, action string, detail map[string]any)
	// History answers what a change to an item writes to the item's own
	// history, inside the change's transaction; nil, or nil from it, writes
	// nothing.
	History func(who Who, c Changed) func(ctx context.Context, tx *sql.Tx) error
}

// level is what who may do with one item, ErrNotFound when they do not read it.
func (s *Service) level(ctx context.Context, who Who, kind, id string) (Level, error) {
	levels, err := s.levels(ctx, who, kind, []string{id})
	if err != nil {
		return None, err
	}
	if levels[id] == None {
		return None, ErrNotFound
	}
	return levels[id], nil
}

// levels is what who may do with each item. A person of an external persona
// reads no attributes on anything.
func (s *Service) levels(ctx context.Context, who Who, kind string, ids []string) (map[string]Level, error) {
	if who.External && !who.Admin {
		return map[string]Level{}, nil
	}
	if len(ids) == 0 {
		return map[string]Level{}, nil
	}
	out, err := s.Access.Levels(ctx, who, kind, ids)
	if err != nil {
		return nil, fmt.Errorf("reading who may open the %s items: %w", kind, err)
	}
	return out, nil
}

// carries reports whether an item that had the groups in added carries g.
func carries(g *Group, kind string, added []string) bool {
	return g.appliesTo(kind) && (g.everywhere(kind) || slices.Contains(added, g.ID))
}

// managesOne reports whether who manages an item that carries g: the people
// told the group has managers-only attributes and offered a filter on them. It
// reads who they are and never what any item holds.
func (s *Service) managesOne(ctx context.Context, who Who, g *Group) (bool, error) {
	if who.Admin {
		return true, nil
	}
	if who.External {
		return false, nil
	}
	carriers, err := s.Repo.Carriers(ctx, g.ID)
	if err != nil {
		return false, err
	}
	for _, kind := range g.Kinds {
		of, ids, err := s.managedBy(ctx, g, kind, carriers[kind])
		if err != nil {
			return false, err
		}
		if ok, err := s.managesAny(ctx, who, of, ids); err != nil || ok {
			return ok, err
		}
	}
	return false, nil
}

// managedBy is the items to judge for whoever manages one of kind that carries
// g, added being the ones it was added to. Whoever manages a project manages
// its epics and work items.
func (s *Service) managedBy(ctx context.Context, g *Group, kind string, added []string) (of string, ids []string, err error) {
	switch {
	case ofProject(kind) && !g.everywhere(kind):
		on, err := s.Repo.OnIn(ctx, g.ID)
		return KindProject, on[kind], err
	case ofProject(kind):
		ids, err = s.every(ctx, KindProject)
		return KindProject, ids, err
	case g.everywhere(kind):
		ids, err = s.every(ctx, kind)
		return kind, ids, err
	}
	return kind, added, nil
}

// every is every item of kind.
func (s *Service) every(ctx context.Context, kind string) ([]string, error) {
	ids, err := s.Access.Every(ctx, kind)
	if err != nil {
		return nil, fmt.Errorf("reading every %s: %w", kind, err)
	}
	return ids, nil
}

// batch is how many items are judged at once while looking for one.
const batch = 200

func (s *Service) managesAny(ctx context.Context, who Who, kind string, ids []string) (bool, error) {
	for chunk := range slices.Chunk(ids, batch) {
		levels, err := s.levels(ctx, who, kind, chunk)
		if err != nil {
			return false, err
		}
		for _, l := range levels {
			if l >= Manage {
				return true, nil
			}
		}
	}
	return false, nil
}

// group is the group with a key or an id among groups.
func group(groups []Group, named string) *Group {
	for i := range groups {
		if groups[i].Key == named || groups[i].ID == named {
			return &groups[i]
		}
	}
	return nil
}

// attribute is the group's attribute with a key or an id.
func (g *Group) attribute(named string) *Attribute {
	for i := range g.Attributes {
		if g.Attributes[i].Key == named || g.Attributes[i].ID == named {
			return &g.Attributes[i]
		}
	}
	return nil
}

// byAttribute finds an attribute and its group by the attribute's id.
func byAttribute(groups []Group, id string) (*Group, *Attribute) {
	for i := range groups {
		for j := range groups[i].Attributes {
			if groups[i].Attributes[j].ID == id {
				return &groups[i], &groups[i].Attributes[j]
			}
		}
	}
	return nil, nil
}

func (s *Service) record(ctx context.Context, who Who, action string, detail map[string]any) {
	if s.Record != nil {
		s.Record(ctx, who, action, detail)
	}
}

// Switch is a group turned on or off for the epics or the work items of a
// project, and of the projects below it that do not say otherwise (#3711).
type Switch struct {
	Project string
	GroupID string
	Kind    string
	On      bool
}

// SwitchView is a group a project's epics or work items can carry, as its
// settings show it.
type SwitchView struct {
	Group       string `json:"group" example:"planning"`
	Label       string `json:"label" example:"Planning"`
	Description string `json:"description"`
	// Kind is epic or work_item.
	Kind string `json:"kind" example:"work_item"`
	// Attributes are the ones the reader sees.
	Attributes []Choice `json:"attributes"`
	On         bool     `json:"on"`
	// Everywhere is a group on the epics or work items of every project, which
	// no project turns off.
	Everywhere bool `json:"everywhere"`
}

// Switches is the groups the epics and the work items of a project can carry,
// as who sees them: without the attributes they do not read, and without a
// group that has none they do.
func (s *Service) Switches(ctx context.Context, who Who, project string) ([]SwitchView, error) {
	level, err := s.level(ctx, who, KindProject, project)
	if err != nil {
		return nil, err
	}
	groups, err := s.Repo.Groups(ctx)
	if err != nil {
		return nil, err
	}
	out := []SwitchView{}
	for _, kind := range []string{KindWorkItem, KindEpic} {
		on, err := s.turnedOn(ctx, project, kind)
		if err != nil {
			return nil, err
		}
		for i := range groups {
			g := &groups[i]
			seen := sight{who, level}.offered(g)
			if !g.appliesTo(kind) || (len(seen) == 0 && level < Manage) {
				continue
			}
			out = append(out, SwitchView{
				Group: g.Key, Label: g.Label, Description: g.Description, Kind: kind, Attributes: seen,
				On: carries(g, kind, on), Everywhere: g.everywhere(kind),
			})
		}
	}
	return out, nil
}

// turnedOn is the ids of the groups turned on for the items of kind of a
// project.
func (s *Service) turnedOn(ctx context.Context, project, kind string) ([]string, error) {
	chosen, err := s.Repo.Switches(ctx, project)
	out := []string{}
	for _, c := range chosen {
		if c.Kind == kind && c.On {
			out = append(out, c.GroupID)
		}
	}
	return out, err
}

// Turn turns a group on or off for the epics or the work items of a project and
// of the projects below it that do not say otherwise. Its Lead does. Turning
// off hides the values and keeps them. GroupID may be the group's key.
func (s *Service) Turn(ctx context.Context, who Who, to Switch) error {
	level, err := s.level(ctx, who, KindProject, to.Project)
	if err != nil {
		return err
	}
	if level < Manage {
		return notAllowed("only a Lead of this project turns its attributes on or off")
	}
	groups, err := s.Repo.Groups(ctx)
	if err != nil {
		return err
	}
	g, err := switchable(groups, to.GroupID, to.Kind)
	if err != nil {
		return err
	}
	now, err := s.turnedOn(ctx, to.Project, to.Kind)
	if err != nil || slices.Contains(now, g.ID) == to.On {
		return err
	}
	to.GroupID = g.ID
	did := Changed{Kind: KindProject, ItemID: to.Project, For: to.Kind, Attributes: []Named{}}
	named := &Named{ID: g.ID, Key: g.Key, Label: g.Label}
	if to.On {
		did.GroupAdded = named
	} else {
		did.GroupRemoved = named
	}
	if err := s.Repo.Turn(ctx, to, who.Email, s.history(who, did)); err != nil {
		return err
	}
	s.record(ctx, who, "turn_attribute_group", did.detail())
	return nil
}

// switchable is the group a project turns on or off for its items of kind.
func switchable(groups []Group, key, kind string) (*Group, error) {
	if !ofProject(kind) {
		return nil, refused("a project turns attributes on for its epics (epic) or its work items (work_item)")
	}
	g := group(groups, key)
	if g == nil {
		return nil, noGroup(key)
	}
	if !g.appliesTo(kind) {
		return nil, refused(fmt.Sprintf("%s can't be on %s; it applies to %s", g.Label, KindWord(kind), kindWords(g.Kinds)))
	}
	if g.everywhere(kind) {
		return nil, refused(g.Label + " is on the " + KindWord(kind) + " of every project")
	}
	return g, nil
}

// history is what History writes of a change, nil for nothing.
func (s *Service) history(who Who, c Changed) func(ctx context.Context, tx *sql.Tx) error {
	if s.History == nil {
		return nil
	}
	return s.History(who, c)
}
