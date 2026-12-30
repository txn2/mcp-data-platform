// Package attribute is the groups of attributes an administrator defines for
// the platform's items (#3156, #3157): a group named Client project holding a
// billing code, a contact and a start date, carried by the items it fits, each
// value checked by its attribute's type and found again by it.
//
// Values are kept by the item's kind and id and nothing here knows what a kind
// is: whether someone reads or manages an item is asked of Access, which each
// kind's own rule answers. Carrying a group grants nothing on an item.
package attribute

import (
	"errors"
	"regexp"
	"slices"
	"strconv"
	"time"
)

// The kinds a group can be set to appear on everywhere. An epic and a work item
// are known by their page's id, and carry the groups turned on for their
// project (#3711); what the platform itself keeps of them is held by the page,
// as a knowledge page's.
const (
	KindProject  = "project"
	KindEpic     = "epic"
	KindWorkItem = "work_item"
	// KindLogEntry is an entry of a log, whose fields are a group's (#3712).
	KindLogEntry = "log_entry"
)

// ofProject reports whether an item of kind carries the groups its project has
// on, and none of its own.
func ofProject(kind string) bool { return kind == KindEpic || kind == KindWorkItem }

// Who reads an attribute: everyone who reads the item, or the people who
// manage it.
const (
	Readers  = "readers"
	Managers = "managers"
)

// The types an attribute has.
const (
	TypeText       = "text"
	TypeLongText   = "long_text"
	TypeWhole      = "whole_number"
	TypeNumber     = "number"
	TypeMoney      = "money"
	TypeYesNo      = "yes_no"
	TypeDate       = "date"
	TypeChoice     = "choice"
	TypeEmail      = "email"
	TypePhone      = "phone"
	TypeLink       = "link"
	TypePerson     = "person"
	TypeConnection = "connection"
	// TypeDuration is a length of time in whole minutes (#3711).
	TypeDuration = "duration"
)

// Types is every type, in the order an administrator is offered them.
var Types = []string{
	TypeText, TypeLongText, TypeWhole, TypeNumber, TypeMoney, TypeDuration, TypeYesNo, TypeDate,
	TypeChoice, TypeEmail, TypePhone, TypeLink, TypePerson, TypeConnection,
}

// severalTypes are the types one item may hold several values of.
var severalTypes = []string{TypeText, TypeChoice, TypeEmail, TypePhone, TypeLink, TypePerson}

// labeledTypes are the types whose entries carry a short label: Mobile,
// Office, Billing.
var labeledTypes = []string{TypeEmail, TypePhone, TypeLink, TypePerson}

// Errors read by identity.
var (
	// ErrNotFound is an item that does not exist or that the caller does not
	// read: the two answer alike.
	ErrNotFound = errors.New("no such item")
	// ErrNotAllowed is a change the caller may not make.
	ErrNotAllowed = errors.New("not allowed")
)

// RefusedError is a request the rules refuse, with the reason a person reads.
// The reason names an attribute and never repeats a value: it is kept in the
// audit log and traced.
type RefusedError struct{ Msg string }

func (e *RefusedError) Error() string { return e.Msg }

func refused(msg string) error { return &RefusedError{Msg: msg} }

// nameForm is the form of a group's key, an attribute's, and the two joined.
var nameForm = regexp.MustCompile(`^[a-z0-9-]{1,90}(\.[a-z0-9-]{1,90})?$`)

// sent is a name as a refusal repeats it. Anything not in a name's form may be
// a value sent in a name's place, and is not repeated.
func sent(named string) string {
	if nameForm.MatchString(named) {
		return strconv.Quote(named)
	}
	return "(not a name)"
}

type notAllowedError struct{ why string }

func (e *notAllowedError) Error() string { return e.why + ": " + ErrNotAllowed.Error() }
func (*notAllowedError) Unwrap() error   { return ErrNotAllowed }

func notAllowed(why string) error { return &notAllowedError{why: why} }

// Group is a named, ordered set of attributes.
type Group struct {
	ID          string `json:"id" example:"agr_client_project"`
	Key         string `json:"key" example:"client-project"`
	Label       string `json:"label" example:"Client project"`
	Description string `json:"description" example:"Work done for a client"`
	// Visibility is who reads an attribute added to the group, unless the
	// attribute says otherwise.
	Visibility string `json:"visibility" example:"readers"`
	// Kinds are the kinds of item that can carry the group.
	Kinds []string `json:"kinds"`
	// EveryProject makes the group appear on every project; otherwise it is
	// added to the items it fits.
	EveryProject bool `json:"on_every_project"`
	// EveryEpic and EveryWorkItem do the same for epics and work items; one that
	// is not on all of them is turned on for a project by its Lead (#3711).
	EveryEpic     bool        `json:"on_every_epic"`
	EveryWorkItem bool        `json:"on_every_work_item"`
	Position      int         `json:"position"`
	Attributes    []Attribute `json:"attributes"`
	UpdatedAt     time.Time   `json:"updated_at"`
	// Uses is how many items of each kind hold a value for one of the group's
	// attributes, listed to administrators only.
	Uses map[string]int `json:"uses,omitempty"`
	// Builtin is a group the platform defines and keeps (#3259): what an epic
	// or a work item holds. Nobody renames, retires, reorders or deletes it or
	// its options, and its values are set through the epic or work item alone.
	Builtin bool `json:"builtin"`
}

// Attribute is one definition inside a group.
type Attribute struct {
	ID      string `json:"id" example:"atr_billing_code"`
	GroupID string `json:"group_id"`
	// Key names the attribute in its group and never changes.
	Key        string `json:"key" example:"billing-code"`
	Label      string `json:"label" example:"Billing code"`
	Help       string `json:"help,omitempty"`
	Type       string `json:"type" example:"text"`
	Visibility string `json:"visibility" example:"readers"`
	// Multiple lets an item hold several values, kept in the order given.
	Multiple bool `json:"multiple"`
	// Required flags an item that holds no value; it never refuses a save.
	Required bool `json:"required"`
	// Unit is the word after a number, and Currency what an amount starts in.
	Unit        string    `json:"unit,omitempty" example:"km"`
	Currency    string    `json:"currency,omitempty" example:"USD"`
	ShowInLists bool      `json:"show_in_lists"`
	Position    int       `json:"position"`
	Retired     bool      `json:"retired"`
	Options     []Option  `json:"options"`
	UpdatedAt   time.Time `json:"updated_at"`
	// Uses is how many items hold a value, listed to administrators only.
	Uses *int `json:"uses,omitempty" example:"14"`
}

// Option is a value a choice attribute offers.
type Option struct {
	ID    string `json:"id,omitempty"`
	Key   string `json:"key" example:"priority"`
	Label string `json:"label" example:"Priority"`
	// Aliases are other spellings that mean the option.
	Aliases  []string `json:"aliases"`
	Position int      `json:"position"`
	// Retired leaves the option out of the pickers; an item holding it keeps it.
	Retired bool `json:"retired"`
	// Uses is how many items hold the option, listed to administrators only.
	Uses *int `json:"uses,omitempty" example:"4"`
}

// appliesTo reports whether an item of kind can carry the group.
func (g *Group) appliesTo(kind string) bool { return slices.Contains(g.Kinds, kind) }

// everywhere reports whether every item of kind carries the group.
func (g *Group) everywhere(kind string) bool {
	switch kind {
	case KindProject:
		return g.EveryProject
	case KindEpic:
		return g.EveryEpic
	case KindWorkItem:
		return g.EveryWorkItem
	}
	return false
}

// On reports whether an item of kind that was given the groups added carries g.
func (g *Group) On(kind string, added []string) bool { return carries(g, kind, added) }

// managersOnly reports whether only the people who manage an item read a.
func (a *Attribute) managersOnly() bool { return a.Visibility == Managers }

// byID reports whether a portal address names a value of the attribute by
// its id and not its text: a request path reaches server and proxy logs.
func (a *Attribute) byID() bool {
	return a.managersOnly() || a.Type == TypeEmail || a.Type == TypePhone
}

// name is the attribute as filters and messages name it.
func name(g *Group, a *Attribute) string { return g.Key + "." + a.Key }

// optionByID is the option with an id, nil for none.
func (a *Attribute) optionByID(id string) *Option {
	for i := range a.Options {
		if a.Options[i].ID == id {
			return &a.Options[i]
		}
	}
	return nil
}

// option is the option a spelling means: its key, its label or an alias,
// whatever the case, the spaces and the hyphens.
func (a *Attribute) option(spelling string) *Option {
	want := plain(spelling)
	for i := range a.Options {
		o := &a.Options[i]
		if plain(o.Key) == want || plain(o.Label) == want ||
			slices.ContainsFunc(o.Aliases, func(s string) bool { return plain(s) == want }) {
			return o
		}
	}
	return nil
}
