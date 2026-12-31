package attribute

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/secretscan"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
)

// Changed is what a write changed, by name: what the audit log and an item's
// history keep. It never holds a value.
type Changed struct {
	Kind, ItemID string
	GroupAdded   *Named
	GroupRemoved *Named
	Cleared      bool
	// For is the kind of the project's own items a group was turned on or off
	// for, "" for a change of the item itself.
	For        string
	Attributes []Named
}

// Named names a group or an attribute.
type Named struct {
	ID    string `json:"id"`
	Key   string `json:"key"`
	Label string `json:"label"`
	// ManagersOnly is an attribute only the people who manage the item read.
	ManagersOnly bool `json:"managers_only,omitempty"`
	// Before and After are what an attribute held, in words, "" for a connection,
	// which not everyone who reads the attribute sees. The history keeps those of
	// one a log is compared with (#3713); automations are told any (#3740).
	Before, After string `json:"-"`
}

// Edit is what a caller changes on one item.
type Edit struct {
	// Attributes is the new values by group key and attribute key, as an
	// object or a string of JSON holding one.
	Attributes json.RawMessage
	// AddGroup and RemoveGroup name a group by its key.
	AddGroup    string
	RemoveGroup string
	// Clear deletes the values the item holds for the removed group.
	Clear bool
}

// Nothing reports whether the edit asks for nothing.
func (in Edit) Nothing() bool {
	return in.AddGroup == "" && in.RemoveGroup == "" && wirejson.Blank(in.Attributes)
}

const writeForm = `attributes is an object of values by group and attribute, such as {"client-project": {"billing-code": "ACME-2041"}}`

// Set applies an edit to an item. Values need the level their attribute is
// read at and set by; adding and removing a group needs its manager.
func (s *Service) Set(ctx context.Context, who Who, kind, id string, in Edit) error {
	p, err := s.Plan(ctx, who, kind, id, in)
	if err != nil {
		return err
	}
	return p.Write(ctx)
}

// Plan checks an edit of an item and writes nothing, so a caller changing more
// than attributes refuses the whole change before any of it is made.
func (s *Service) Plan(ctx context.Context, who Who, kind, id string, in Edit) (*Planned, error) {
	level, err := s.level(ctx, who, kind, id)
	if err != nil {
		return nil, err
	}
	if in.Nothing() {
		return &Planned{}, nil
	}
	if level < Write {
		return nil, notAllowed("only someone who can change this item sets its attributes")
	}
	return s.checked(ctx, who, target{kind: kind, id: id, level: level}, in)
}

// PlanNew is Plan for an item who is about to make and will manage.
func (s *Service) PlanNew(ctx context.Context, who Who, kind, id string, in Edit) (*Planned, error) {
	if in.Nothing() {
		return &Planned{}, nil
	}
	if who.External && !who.Admin {
		return nil, notAllowed("attributes are not available to you")
	}
	return s.checked(ctx, who, target{kind: kind, id: id, level: Manage}, in)
}

// NewWork is an epic or a work item who is about to make in a project.
type NewWork struct{ Kind, ID, Project string }

// PlanWork is Plan for an epic or a work item that is not there yet: it carries
// the groups its project has on, and who may set on it what they may on the
// project's others.
func (s *Service) PlanWork(ctx context.Context, who Who, of NewWork, in Edit) (*Planned, error) {
	if in.Nothing() {
		return &Planned{}, nil
	}
	level, err := s.level(ctx, who, KindProject, of.Project)
	if err != nil {
		return nil, err
	}
	if level < Write {
		return nil, notAllowed("only someone who can change this project's work sets its attributes")
	}
	return s.checked(ctx, who, target{kind: of.Kind, id: of.ID, level: level, project: of.Project}, in)
}

// Planned is a checked edit, ready to write.
type Planned struct {
	who Who
	w   *writing
}

// nothing reports whether the plan changes nothing.
func (p *Planned) nothing() bool {
	return p == nil || p.w == nil || (p.w.change.AddGroup == "" && p.w.change.RemoveGroup == "" && len(p.w.change.Set) == 0)
}

// Sets is the attributes the plan changes.
func (p *Planned) Sets() []Named {
	if p.nothing() {
		return nil
	}
	return p.w.changed.Attributes
}

// WriteIn makes the planned change inside tx, a change of the item itself whose
// history and version its author keeps. Written follows once tx is committed.
func (p *Planned) WriteIn(ctx context.Context, tx *sql.Tx) error {
	if p.nothing() {
		return nil
	}
	in := p.w.change
	in.Current = nil // the version a caller began from is the item's own
	return p.w.service.Repo.WriteIn(ctx, tx, in)
}

// Written keeps a change WriteIn made in the audit log.
func (p *Planned) Written(ctx context.Context) {
	if !p.nothing() {
		p.w.service.record(ctx, p.who, "set_attributes", p.w.changed.detail())
	}
}

// Write makes the planned change; one that changes nothing writes nothing.
func (p *Planned) Write(ctx context.Context) error {
	if p.nothing() {
		return nil
	}
	s := p.w.service
	p.w.change.Then = s.history(p.who, p.w.changed)
	p.w.change.Current = func(held []Entry, added []string) (version, by string, at time.Time) {
		return sight{p.who, p.w.level}.version(p.w.groups, added, held)
	}
	if err := s.Repo.Write(ctx, p.w.change); err != nil {
		return err
	}
	p.Written(ctx)
	return nil
}

// target is the item an edit is of, and what its editor may do with it.
type target struct {
	kind, id string
	level    Level
	// project is where an epic or a work item that is not there yet goes.
	project string
}

func (s *Service) checked(ctx context.Context, who Who, of target, in Edit) (*Planned, error) {
	w, err := s.writing(ctx, who, of)
	if err != nil {
		return nil, err
	}
	if err := w.group(in); err != nil {
		return nil, err
	}
	if err := w.values(ctx, in.Attributes); err != nil {
		return nil, err
	}
	return &Planned{who: who, w: w}, nil
}

// writing is an edit of one item, with what the item carries and holds read.
func (s *Service) writing(ctx context.Context, who Who, of target) (*writing, error) {
	groups, err := s.Repo.Groups(ctx)
	if err != nil {
		return nil, err
	}
	added, held, err := s.holdings(ctx, of.kind, []string{of.id})
	if err != nil {
		return nil, err
	}
	if of.project != "" {
		if added[of.id], err = s.turnedOn(ctx, of.project, of.kind); err != nil {
			return nil, err
		}
	}
	return &writing{
		service: s, level: of.level, kind: of.kind, groups: groups, added: added[of.id], held: held[of.id],
		change:  Change{Kind: of.kind, ItemID: of.id, By: who.Email, Set: map[string][]Entry{}},
		changed: Changed{Kind: of.kind, ItemID: of.id, Attributes: []Named{}},
	}, nil
}

// detail is the change by names, never a value: the audit log empties "attributes".
func (c Changed) detail() map[string]any {
	out := map[string]any{"kind": c.Kind, "item": c.ItemID}
	if c.For != "" {
		out["for"] = c.For
	}
	if c.GroupAdded != nil {
		out["group_added"] = c.GroupAdded.Key
	}
	if c.GroupRemoved != nil {
		out["group_removed"], out["cleared"] = c.GroupRemoved.Key, c.Cleared
	}
	if len(c.Attributes) > 0 {
		names := make([]string, 0, len(c.Attributes))
		for _, a := range c.Attributes {
			names = append(names, a.Key)
		}
		out["attributes_set"] = names
	}
	return out
}

// Change is one write to an item's attributes, made in one transaction.
type Change struct {
	Kind, ItemID string
	By           string
	AddGroup     string
	RemoveGroup  string
	// Clear deletes the values the item holds for the removed group.
	Clear bool
	// Set is the new entries of each attribute, none to clear it.
	Set map[string][]Entry
	// Current names what the change's author sees the item hold, and who set
	// the last of it: what the version they began from is compared with.
	Current func(held []Entry, added []string) (version, by string, at time.Time)
	// Then runs in the transaction after the change, nil for nothing.
	Then func(ctx context.Context, tx *sql.Tx) error
}

// writing is one edit being checked.
type writing struct {
	service *Service
	level   Level
	kind    string
	groups  []Group
	added   []string
	held    []Entry
	change  Change
	changed Changed
}

// group checks the groups the edit adds and removes.
func (w *writing) group(in Edit) error {
	if ofProject(w.kind) && (in.AddGroup != "" || in.RemoveGroup != "") {
		return refused("the attributes of " + KindWord(w.kind) + " are turned on and off for the whole project, in its Settings")
	}
	if (in.AddGroup != "" || in.RemoveGroup != "") && w.level < Manage {
		return notAllowed("only someone who manages this item adds or removes an attribute group")
	}
	if in.AddGroup != "" {
		g, err := w.addable(in.AddGroup)
		if err != nil {
			return err
		}
		w.change.AddGroup, w.changed.GroupAdded = g.ID, &Named{ID: g.ID, Key: g.Key, Label: g.Label}
		w.added = append(slices.Clone(w.added), g.ID)
	}
	if in.RemoveGroup == "" {
		return nil
	}
	return w.remove(in)
}

// remove checks the group the edit takes off.
func (w *writing) remove(in Edit) error {
	g := group(w.groups, in.RemoveGroup)
	if err := setThroughWork(g); err != nil {
		return err
	}
	if g != nil && g.everywhere(w.kind) {
		return refused(g.Label + " is on every project")
	}
	if g == nil || !slices.Contains(w.added, g.ID) {
		return refused(fmt.Sprintf("the item does not have the attribute group %s", sent(in.RemoveGroup)))
	}
	w.change.RemoveGroup, w.change.Clear = g.ID, in.Clear
	w.changed.GroupRemoved, w.changed.Cleared = &Named{ID: g.ID, Key: g.Key, Label: g.Label}, in.Clear
	w.added = slices.DeleteFunc(slices.Clone(w.added), func(id string) bool { return id == g.ID })
	return nil
}

// setThroughWork refuses a write to a built-in group's values or a change of
// which items carry it (#3259): an epic's and a work item's state, assignee and
// dates change through the epic or the work item, which keeps their history and
// their rules (a reason for Blocked, an outcome for Closed).
func setThroughWork(g *Group) error {
	if g != nil && g.Builtin {
		return refused(g.Label + " is set on the epic or work item itself, with manage_project or on the project's Work tab")
	}
	return nil
}

func (w *writing) addable(key string) (*Group, error) {
	g := group(w.groups, key)
	if g == nil {
		return nil, noGroup(key)
	}
	if err := setThroughWork(g); err != nil {
		return nil, err
	}
	if !g.appliesTo(w.kind) {
		return nil, refused(fmt.Sprintf("%s can't be added to %s; it applies to %s", g.Label, KindWord(w.kind), kindWords(g.Kinds)))
	}
	if carries(g, w.kind, w.added) {
		return nil, refused("the item already has " + g.Label)
	}
	return g, nil
}

// values checks every value the edit sets.
func (w *writing) values(ctx context.Context, raw json.RawMessage) error {
	byGroup, err := object(raw, writeForm)
	if err != nil {
		return err
	}
	scan := []secretscan.Field{}
	for _, gk := range sortedKeys(byGroup) {
		byKey, ok := byGroup[gk].(map[string]any)
		if !ok {
			return refused(writeForm)
		}
		for _, ak := range sortedKeys(byKey) {
			fields, err := w.value(ctx, gk, ak, byKey[ak])
			if err != nil {
				return err
			}
			scan = append(scan, fields...)
		}
	}
	return w.noSecrets(ctx, scan)
}

// value checks what the edit sets one attribute to, and answers what to look
// for credentials in.
func (w *writing) value(ctx context.Context, groupKey, key string, v any) ([]secretscan.Field, error) {
	a, err := w.settable(groupKey, key)
	if err != nil {
		return nil, err
	}
	set, err := w.entries(ctx, a, v)
	if err != nil {
		// A credential is named as one whatever else is wrong with the value.
		if held := w.noSecrets(ctx, []secretscan.Field{{Name: a.Label, Value: fmt.Sprint(v)}}); held != nil {
			return nil, held
		}
		return nil, err
	}
	if !slices.EqualFunc(set, entriesOf(w.held, a.ID), sameEntry) {
		w.change.Set[a.ID] = set
		w.changed.Attributes = append(w.changed.Attributes, Named{ID: a.ID, Key: groupKey + "." + a.Key, Label: a.Label, ManagersOnly: a.managersOnly(), Before: saidOf(a, entriesOf(w.held, a.ID)), After: saidOf(a, set)})
	}
	scan := make([]secretscan.Field, 0, len(set))
	for _, e := range set {
		scan = append(scan, secretscan.Field{Name: a.Label, Value: strings.Join([]string{e.Text, e.Display, e.Label}, " ")})
	}
	return scan, nil
}

// saidOf is what an attribute holds in words, a comma between values, and "" for
// a connection's.
func saidOf(a *Attribute, held []Entry) string {
	if a.Type == TypeConnection {
		return ""
	}
	words := make([]string, len(held))
	for i := range held {
		words[i] = held[i].shown(a)
	}
	return strings.Join(words, ", ")
}

// sameEntry reports whether an entry sent is the one held: setting it again
// changes nothing.
func sameEntry(sent, held Entry) bool {
	return sameValue(sent, held) && sent.Label == held.Label && sent.Display == held.Display
}

// settable is the attribute a caller may set, refused alike when there is none
// and when it is one they may not read.
func (w *writing) settable(groupKey, key string) (*Attribute, error) {
	missing := refused(fmt.Sprintf("the item has no attribute %s that you can set", sent(groupKey+"."+key)))
	g := group(w.groups, groupKey)
	if err := setThroughWork(g); err != nil {
		return nil, err
	}
	if g == nil || !carries(g, w.kind, w.added) {
		return nil, missing
	}
	a := g.attribute(key)
	if a == nil || (a.managersOnly() && w.level < Manage) {
		return nil, missing
	}
	if a.Retired {
		return nil, refused(a.Label + " is no longer in use")
	}
	return a, nil
}

func (w *writing) entries(ctx context.Context, a *Attribute, v any) ([]Entry, error) {
	set, err := entries(a, v, entriesOf(w.held, a.ID))
	if err != nil {
		return nil, err
	}
	if a.Type != TypePerson || w.service.Person == nil {
		return set, nil
	}
	for _, e := range set {
		if slices.ContainsFunc(w.held, func(h Entry) bool { return h.AttributeID == a.ID && h.Text == e.Text }) {
			continue
		}
		known, err := w.service.Person(ctx, e.Text)
		if err != nil {
			return nil, fmt.Errorf("looking for a person: %w", err)
		}
		if !known {
			return nil, refused(a.Label + " is someone in People; an email attribute holds anyone else's address")
		}
	}
	return set, nil
}

// Read checks what a caller sends for one field of an entry as a value of an
// item is checked. held is what the entry holds for it.
func (s *Service) Read(ctx context.Context, a *Attribute, raw json.RawMessage, held []Entry) ([]Entry, error) {
	v, err := decoded(raw)
	if err != nil {
		return nil, refused(a.Label + " is one value")
	}
	w := &writing{service: s, held: held}
	if err := w.noSecrets(ctx, []secretscan.Field{{Name: a.Label, Value: fmt.Sprint(v)}}); err != nil {
		return nil, err
	}
	return w.entries(ctx, a, v)
}

func (w *writing) noSecrets(ctx context.Context, fields []secretscan.Field) error {
	found, err := w.service.Secrets.Scan(ctx, fields)
	if err != nil {
		return fmt.Errorf("checking the values for credentials: %w", err)
	}
	if len(found) > 0 {
		return refused(fmt.Sprintf("%s holds %s; an attribute is not a place for a credential", found[0].Field, found[0].Kind))
	}
	return nil
}

func sortedKeys(m map[string]any) []string {
	return slices.Sorted(maps.Keys(m))
}

// KindWord is a kind as a sentence names several of it: sites, applications.
func KindWord(kind string) string {
	return strings.ReplaceAll(kind, "_", " ") + "s"
}

// kindWords lists kinds in a sentence: projects, sites and assets.
func kindWords(kinds []string) string {
	out := make([]string, 0, len(kinds))
	for _, k := range kinds {
		out = append(out, KindWord(k))
	}
	if len(out) < 2 {
		return strings.Join(out, "")
	}
	return strings.Join(out[:len(out)-1], ", ") + " and " + out[len(out)-1]
}
