// Package project is projects (#2892): a named piece of work with a team,
// fields a deployment's administrators define, a parent and related
// projects, links to every kind of item the work produces, and a home of its
// own (a Resources folder in the project scope and knowledge pages the
// project owns, the first of them its brief).
//
// A project is seen by its team, the teams of its ancestors and
// administrators; to anyone else it does not exist. A member of a project is
// a member of each of its descendants with the same role unless a descendant
// names them with a role of its own. Linking an item grants nothing on it:
// every linked item is shown only to a reader its own rules let open it.
package project

import (
	"errors"
	"slices"
	"time"
)

// The roles a team member holds, weakest first.
const (
	RoleViewer = "viewer"
	RoleMember = "member"
	RoleLead   = "lead"
)

// The statuses a project has.
const (
	StatusActive   = "active"
	StatusArchived = "archived"
	// StatusAny lists projects whatever their status.
	StatusAny = "any"
)

// MaxDepth is how many levels of projects there are: a project, its child
// and its grandchild.
const MaxDepth = 3

// The kinds of item a project links.
const (
	KindSite           = "site"
	KindApplication    = "application"
	KindAutomation     = "automation"
	KindAsset          = "asset"
	KindCollection     = "collection"
	KindResourceFolder = "resource_folder"
	// KindResource is one resource file of any library, linked without a
	// copy (#2989).
	KindResource      = "resource"
	KindKnowledgePage = "knowledge_page"
	KindPrompt        = "prompt"
	KindConnection    = "connection"
	// KindWebhookSource is a webhook source, a form's included (#2996). Only
	// an administrator links one, and its team then sees its summary.
	KindWebhookSource = "webhook_source"
	// KindDataset is a catalog table, by its mcp:dataset: reference (#2996).
	KindDataset = "dataset"
)

// Kinds is every kind a project links, in the order the Overview shows them.
var Kinds = []string{
	KindSite, KindApplication, KindAutomation, KindAsset, KindCollection, KindResource, KindResourceFolder,
	KindKnowledgePage, KindPrompt, KindConnection, KindWebhookSource, KindDataset,
}

// adminLinked reports whether only an administrator links an item of kind
// k: linking a webhook source shows its name and health to the project's
// team, which is a disclosure an administrator chooses.
func adminLinked(k string) bool { return k == KindWebhookSource }

// The types a field has.
const (
	FieldText       = "text"
	FieldLongText   = "long_text"
	FieldDate       = "date"
	FieldLink       = "link"
	FieldPerson     = "person"
	FieldChoice     = "choice"
	FieldConnection = "connection"
)

// FieldTypes is every type a field has.
var FieldTypes = []string{FieldText, FieldLongText, FieldDate, FieldLink, FieldPerson, FieldChoice, FieldConnection}

// The visibilities a field has: the whole team, or leads and administrators.
const (
	VisibleTeam  = "team"
	VisibleLeads = "leads"
)

// Errors read by identity.
var (
	// ErrNotFound is a project that does not exist or that the caller does
	// not see: the two answer alike.
	ErrNotFound = errors.New("no such project")
	// ErrNotAllowed is a change the caller's role does not make.
	ErrNotAllowed = errors.New("not allowed")
)

// RefusedError is a request the rules refuse, with the reason a person reads.
type RefusedError struct{ Msg string }

func (e *RefusedError) Error() string { return e.Msg }

func refused(msg string) error { return &RefusedError{Msg: msg} }

// Actor is who is asking.
type Actor struct {
	Email    string
	Personas []string
	Admin    bool
	// External is a person of an external persona, who is never on a team
	// in this layer.
	External bool
	// Agent is a call an agent made.
	Agent bool
	// Subject and Roles are the caller's identity as authenticated, which
	// each linked item's own check reads.
	Subject string
	Roles   []string
}

// Project is the record.
type Project struct {
	ID          string    `json:"id" example:"prj_7c1f..."`
	Name        string    `json:"name" example:"Acme website"`
	Description string    `json:"description" example:"Replace the public site and add booking."`
	Status      string    `json:"status" example:"active"`
	ParentID    string    `json:"parent_id,omitempty" example:"prj_3a90..."`
	BriefPageID string    `json:"brief_page_id,omitempty" example:"kp_51b2..."`
	CreatedBy   string    `json:"created_by" example:"priya@example.com"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	// PageOrder is the order a lead set for the knowledge pages linked to
	// the project, by page id; empty lists them by title (#3145).
	PageOrder []string `json:"page_order"`
	// PinnedPage is the page a lead pinned to the top of the project's page
	// list for every member, "" for none (#3145).
	PinnedPage string `json:"pinned_page,omitempty"`
	// PortalURL is where a person opens the project, on this deployment's
	// portal (#3143): manage_project answers it; the portal's own routes
	// leave it out.
	PortalURL string `json:"portal_url,omitempty"`
}

// Member is one entry of a project's team: a person or a persona.
type Member struct {
	ProjectID string    `json:"project_id"`
	Email     string    `json:"email,omitempty" example:"sam@example.com"`
	Persona   string    `json:"persona,omitempty" example:"web-team"`
	Role      string    `json:"role" example:"member"`
	AddedBy   string    `json:"added_by"`
	AddedAt   time.Time `json:"added_at"`
	// UnknownPersona marks an entry naming a persona the deployment does not
	// have (#2988), which grants nothing: one stored before team writes were
	// checked, or a persona since removed.
	UnknownPersona bool `json:"unknown_persona,omitempty"`
}

// Field is a field definition.
type Field struct {
	ID         string   `json:"id" example:"fld_cost_center"`
	Label      string   `json:"label" example:"Cost center"`
	Type       string   `json:"type" example:"text"`
	Required   bool     `json:"required"`
	Visibility string   `json:"visibility" example:"leads"`
	Help       string   `json:"help,omitempty"`
	Options    []string `json:"options"`
	Position   int      `json:"position"`
	// ShowInLists makes the field a column of project lists: the
	// sub-projects table and the index (#2987).
	ShowInLists bool      `json:"show_in_lists"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	// Uses is how many projects hold a value for the field (#3097), listed to
	// administrators only and absent for anyone else. A save ignores it.
	Uses *int `json:"uses,omitempty" example:"12"`
}

// Link is an item linked to a project.
type Link struct {
	ProjectID string    `json:"project_id"`
	Kind      string    `json:"kind" example:"site"`
	ItemID    string    `json:"item_id" example:"acme-web"`
	LinkedBy  string    `json:"linked_by"`
	LinkedAt  time.Time `json:"linked_at"`
}

// Relation is two related projects.
type Relation struct {
	A, B      string
	Label     string
	CreatedBy string
}

// rank orders roles; 0 is none.
func rank(role string) int {
	return roleRank[role]
}

// roleRank is each role's place, lowest first.
var roleRank = map[string]int{RoleViewer: 1, RoleMember: 2, RoleLead: 3} //nolint:gochecknoglobals // a fixed table

// AtLeast reports whether role is want or stronger.
func AtLeast(role, want string) bool { return rank(role) >= rank(want) && rank(want) > 0 }

// validRole reports whether r is a role.
func validRole(r string) bool { return rank(r) > 0 }

// ValidKind reports whether k is a kind a project links.
func ValidKind(k string) bool { return slices.Contains(Kinds, k) }

// effectiveRole is actor's role on the project whose chain (the project
// first, then its parent, ...) has these members: the nearest project naming
// the actor (by email or a persona they hold) decides, and where it names
// them twice the stronger role does. "" for none.
func effectiveRole(actor Actor, chain []string, members map[string][]Member) string {
	for _, id := range chain {
		best := ""
		for _, m := range members[id] {
			if names(actor, m) && rank(m.Role) > rank(best) {
				best = m.Role
			}
		}
		if best != "" {
			return best
		}
	}
	return ""
}

// names reports whether m names actor.
func names(actor Actor, m Member) bool {
	if m.Email != "" {
		return actor.Email != "" && equalFold(m.Email, actor.Email)
	}
	return m.Persona != "" && slices.Contains(actor.Personas, m.Persona)
}

func equalFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		x, y := a[i], b[i]
		if 'A' <= x && x <= 'Z' {
			x += 'a' - 'A'
		}
		if 'A' <= y && y <= 'Z' {
			y += 'a' - 'A'
		}
		if x != y {
			return false
		}
	}
	return true
}
