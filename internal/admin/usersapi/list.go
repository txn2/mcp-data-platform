package usersapi

import (
	"cmp"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/admin/lastused"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
)

// What somebody's access is.
const (
	AccessPersona      = "has_persona"
	AccessNoPersona    = "no_persona"
	AccessNone         = "no_access"
	AccessNotSignedIn  = "not_signed_in"
	AccessNotConfirmed = "not_confirmed"
)

// How somebody has a persona.
const (
	ByRole  = "role"
	ByHand  = "hand"
	Nothing = "nothing"
)

// Held is a persona somebody has, and how they got it.
type Held struct {
	Ref
	External bool `json:"external,omitempty"`
	// Roles are those that give it to them.
	Roles []string `json:"roles"`
	// ByHand is set when an administrator added it; a user's page says who
	// and when.
	ByHand  bool       `json:"by_hand"`
	AddedBy string     `json:"added_by,omitempty" example:"alex@example.com"`
	AddedAt *time.Time `json:"added_at,omitempty"`
}

// NoAccess says who set No access and when.
type NoAccess struct {
	By string     `json:"by" example:"alex@example.com"`
	At *time.Time `json:"at,omitempty"`
}

// User is one user as the list shows them.
type User struct {
	// Email is what the user is kept under, and Address the main one, which
	// the portal shows.
	Email     string   `json:"email" example:"dana@example.com"`
	Address   string   `json:"address" example:"dana@example.com"`
	FirstName string   `json:"first_name"`
	LastName  string   `json:"last_name"`
	Aliases   []string `json:"aliases"`
	// Access is has_persona, no_persona, no_access, not_signed_in or
	// not_confirmed.
	Access   string `json:"access" example:"has_persona"`
	Personas []Held `json:"personas"`
	// Roles are those of the last sign-in, RolesAdded those given here.
	Roles         []string   `json:"roles"`
	RolesAdded    []string   `json:"roles_added"`
	LastSignIn    *time.Time `json:"last_sign_in,omitempty"`
	NoAccess      *NoAccess  `json:"no_access,omitempty"`
	Administrator bool       `json:"administrator"`
	// Version goes with a change of this user alone, in If-Match.
	Version string `json:"version"`
}

// List is a page of users.
type List struct {
	listquery.Counts
	Users []User `json:"users"`
	// WithoutPersona counts everybody who signed in and has no persona.
	WithoutPersona int `json:"without_persona" example:"12"`
}

func (h *handler) user(v *view, e people.Entry) User {
	person := e.Person()
	out := User{
		Email: e.Email, Address: h.cfg.People.Resolver.PrimaryOf(e.Email), FirstName: e.FirstName, LastName: e.LastName,
		Aliases: orEmpty(h.cfg.People.Resolver.AliasesOf(e.Email)), Personas: held(v.draft, person), Roles: orEmpty(e.Roles),
		RolesAdded: orEmpty(v.draft.AddedRoles(e.Email)), LastSignIn: e.LastSeenAt, Administrator: v.draft.Administers(person),
		Version: h.cfg.People.Version(e.Email),
	}
	switch {
	case e.NoAccess:
		out.Access, out.NoAccess = AccessNone, &NoAccess{By: e.NoAccessBy, At: e.NoAccessAt}
	case len(out.Personas) > 0:
		out.Access = AccessPersona
	case person.Unverified && len(v.draft.Assigned(e.Email)) > 0:
		out.Access = AccessNotConfirmed
	case !e.Confirmed:
		out.Access = AccessNotSignedIn
	default:
		out.Access = AccessNoPersona
	}
	return out
}

func held(d people.Draft, person people.Person) []Held {
	has := d.Holds(person)
	out := make([]Held, 0, len(has))
	for _, p := range has {
		out = append(out, Held{
			Ref: refOf(p), External: p.External, Roles: d.GivenBy(person, p.Name),
			ByHand: !p.External && slices.Contains(d.Assigned(person.Email), p.Name),
		})
	}
	return out
}

func orEmpty(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}

func (u User) givenBy() []string {
	if len(u.Personas) == 0 {
		return []string{Nothing}
	}
	out := []string{}
	if slices.ContainsFunc(u.Personas, func(p Held) bool { return len(p.Roles) > 0 }) {
		out = append(out, ByRole)
	}
	if slices.ContainsFunc(u.Personas, func(p Held) bool { return p.ByHand }) {
		out = append(out, ByHand)
	}
	return out
}

func (u User) personaNames() []string {
	out := make([]string, 0, len(u.Personas))
	for _, p := range u.Personas {
		out = append(out, p.Name)
	}
	return out
}

func (u User) allRoles() []string { return append(slices.Clone(u.Roles), u.RolesAdded...) }

func (u User) name() string {
	return strings.ToLower(cmp.Or(strings.TrimSpace(u.FirstName+" "+u.LastName), u.Address))
}

func (u User) shown() string {
	out := make([]string, 0, len(u.Personas))
	for _, p := range u.Personas {
		out = append(out, p.DisplayName)
	}
	return strings.ToLower(strings.Join(out, ", "))
}

// none is the value of a filter for a user without any.
const none = "none"

func some(l []string) []string {
	if len(l) == 0 {
		return []string{none}
	}
	return l
}

const (
	lastDay = "24h"
	day     = 24 * time.Hour

	fieldPersona    = "persona"
	fieldGivenBy    = "given_by"
	fieldLastSignIn = "last_sign_in"
)

func (h *handler) lastSignIn(at *time.Time) string {
	now := h.cfg.Now()
	if at != nil && now.Sub(*at) < day {
		return lastDay
	}
	return lastused.Group(at, now)
}

var accessLabels = map[string]string{
	AccessPersona: "Persona assigned", AccessNoPersona: "No persona", AccessNone: "No access", AccessNotSignedIn: "Not signed in yet",
	AccessNotConfirmed: "Email address not confirmed",
}

func (h *handler) rows(v *view) listquery.Memory[User] {
	named := func(what string) func(string) string {
		return func(value string) string {
			if value == none {
				return "None"
			}
			if what == fieldPersona {
				return refNamed(v.draft.Registry(), value).DisplayName
			}
			return value
		}
	}
	return listquery.Memory[User]{
		Text: func(u User) []string {
			out := append([]string{u.FirstName + " " + u.LastName, u.Email, u.Address}, u.Aliases...)
			for _, p := range u.Personas {
				out = append(out, p.DisplayName, p.Name)
			}
			return append(out, u.allRoles()...)
		},
		Name: func(u User) []string { return []string{u.FirstName + " " + u.LastName, u.Email} },
		Filters: map[string]func(User) []string{
			"access":        func(u User) []string { return []string{u.Access} },
			fieldPersona:    func(u User) []string { return some(u.personaNames()) },
			fieldGivenBy:    User.givenBy,
			fieldLastSignIn: func(u User) []string { return []string{h.lastSignIn(u.LastSignIn)} },
			"role":          func(u User) []string { return some(u.allRoles()) },
		},
		Sorts: map[string]func(a, b User) int{
			"name":          func(a, b User) int { return cmp.Compare(a.name(), b.name()) },
			fieldLastSignIn: func(a, b User) int { return lastused.Compare(a.LastSignIn, b.LastSignIn) },
			"personas":      func(a, b User) int { return cmp.Compare(a.shown(), b.shown()) },
			fieldGivenBy:    func(a, b User) int { return slices.Compare(a.givenBy(), b.givenBy()) },
		},
		Default: func(a, b User) int {
			return cmp.Or(lastused.Compare(b.LastSignIn, a.LastSignIn), cmp.Compare(a.name(), b.name()), cmp.Compare(a.Email, b.Email))
		},
		Labels: map[string]func(string) string{
			"access": func(v string) string { return accessLabels[v] }, fieldPersona: named(fieldPersona), "role": named("role"),
			fieldGivenBy: func(v string) string {
				return map[string]string{ByRole: "A role", ByHand: "Added by hand", Nothing: "Nothing"}[v]
			},
			fieldLastSignIn: func(v string) string {
				if v == lastDay {
					return "Last 24 hours"
				}
				return lastused.Label(v)
			},
		},
	}
}

// list handles GET /api/v1/admin/people/list.
//
// @Summary      List users as the page shows them
// @Description  Everybody who signed in, and those an administrator added, each once whatever addresses they sign in with. q looks through names, all addresses, personas and roles. Filters: access (has_persona, no_persona, no_access, not_signed_in, not_confirmed), persona, given_by (role, hand, nothing), last_sign_in (24h, 7d, 30d, 90d, older, never) and role; none is for no persona or no role. Sorts: last_sign_in, name, personas, given_by.
// @Tags         People
// @Produce      json
// @Param        q         query  string  false  "Words in a name, address, persona or role"
// @Param        sort      query  string  false  "last_sign_in, name, personas or given_by; - in front turns it around"
// @Param        page      query  int     false  "Page"
// @Param        per_page  query  int     false  "Rows on a page"
// @Success      200  {object}  List
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/people/list [get]
func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	req, err := listquery.Read(r, h.rows(&view{}).Fields())
	if err != nil {
		listanswer.Failed(w, r, "the users", err)
		return
	}
	v, err := h.view(r.Context())
	if err != nil {
		listanswer.Failed(w, r, "the users", err)
		return
	}
	out, all := List{}, h.users(v)
	for _, u := range all {
		if u.Access == AccessNoPersona {
			out.WithoutPersona++
		}
	}
	out.Users, out.Counts = h.rows(v).Of(all, req)
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func (h *handler) users(v *view) []User {
	out := make([]User, 0, len(v.people))
	for _, e := range v.people {
		out = append(out, h.user(v, e))
	}
	return out
}
