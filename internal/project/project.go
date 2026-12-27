// Package project is projects (#2892): a named piece of work with a team,
// fields a deployment's administrators define, a parent and related
// projects, links to every kind of item the work produces, and a home of its
// own (a Resources folder in the project scope and knowledge pages the
// project owns, the first of them says what it is about).
//
// A project is seen by its team, the teams of its ancestors and
// administrators; to anyone else it does not exist. A member of a project is
// a member of each of its descendants with the same role unless a descendant
// names them with a role of its own. Linking an item grants nothing on it:
// every linked item is shown only to a reader its own rules let open it.
package project

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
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
	// KindSecret is a stored secret an administrator linked ahead of the work
	// that will use it (#3158). Its name is shown to administrators alone, so
	// nobody else links, unlinks, lists or looks one up.
	KindSecret = "secret"
)

// Kinds is every kind a project links, in the order the Overview shows them.
var Kinds = []string{
	KindSite, KindApplication, KindAutomation, KindAsset, KindCollection, KindResource, KindResourceFolder,
	KindKnowledgePage, KindPrompt, KindConnection, KindWebhookSource, KindDataset, KindSecret,
}

// adminLinked reports whether only an administrator links an item of kind
// k: linking a webhook source shows its name and health to the project's
// team, which is a disclosure an administrator chooses, and a secret's name
// is an administrator's to know.
func adminLinked(k string) bool { return k == KindWebhookSource || k == KindSecret }

// adminNamed refuses a request naming a secret from anyone but an
// administrator (#3158): before anything is looked up, and in words that name
// nothing, so the refusal reads the same whether or not the secret exists or
// is linked.
func adminNamed(actor Actor, kind string) error {
	if kind == KindSecret && !actor.Admin {
		return notAllowed("only an administrator links, unlinks or looks up a secret")
	}
	return nil
}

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
	// Version names the project's name, purpose, status and place. A change
	// that sends it in If-Match is refused when somebody else changed one of
	// them since (#3328).
	Version string `json:"version,omitempty" example:"9f86d081884c7d65"`
}

// VersionOf names what a person changes of p on its Details.
func VersionOf(p *Project) string {
	const digest = 8
	sum := sha256.Sum256([]byte(strings.Join([]string{p.Name, p.Description, p.Status, p.ParentID}, "\x00")))
	return hex.EncodeToString(sum[:digest])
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
	A, B string
	// Label is what A reads, and LabelOther what B reads; empty is the same
	// words on both sides (#3328).
	Label, LabelOther string
	CreatedBy         string
}

// rank orders roles; 0 is none.
func rank(role string) int {
	return roleRank[role]
}

// roleRank is each role's place, lowest first.
var roleRank = map[string]int{RoleViewer: 1, RoleMember: 2, RoleLead: 3} // a fixed table

// AtLeast reports whether role is want or stronger.
func AtLeast(role, want string) bool { return rank(role) >= rank(want) && rank(want) > 0 }

// validRole reports whether r is a role.
func validRole(r string) bool { return rank(r) > 0 }

// ValidKind reports whether k is a kind a project links.
func ValidKind(k string) bool { return slices.Contains(Kinds, k) }

// RoleIn is actor's role on the project whose chain (the project
// first, then its parent, ...) has these members: the nearest project naming
// the actor (by email or a persona they hold) decides, and where it names
// them twice the stronger role does. "" for none.
func RoleIn(actor Actor, chain []string, members map[string][]Member) string {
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
