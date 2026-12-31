package usersapi

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/nojit"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

func cmpString(a, b string) int { return cmp.Compare(a, b) }

// WhyDeleted is why a persona given by hand does not count when it is not there
// any more.
const WhyDeleted = "deleted"

// Uncounted is a persona an administrator added that does not count now.
type Uncounted struct {
	people.AssignedPersona
	DisplayName string `json:"display_name" example:"Finance"`
	// Why is not_confirmed; deleted for a persona that is not there any more;
	// or external for somebody who has an external persona, which is then their
	// only one. No access is none of them: what counts again once it is ended is
	// in personas.
	Why string `json:"why" enums:"not_confirmed,deleted,external" example:"not_confirmed"`
}

// RoleRow is one role of a user.
type RoleRow struct {
	Role string `json:"role" example:"finance"`
	// Gives are its personas; First is the one of the user that comes first in
	// their place, absent when one of them is the user's.
	Gives []Ref `json:"gives"`
	First *Ref  `json:"first,omitempty"`
	// Automations counts those that are shared with the role.
	Automations int `json:"automations" example:"2"`
	// AddedBy and AddedAt are there for a role that was given here.
	AddedBy string     `json:"added_by,omitempty" example:"alex@example.com"`
	AddedAt *time.Time `json:"added_at,omitempty"`
}

// AddressRow is one address of a user.
type AddressRow struct {
	Address string `json:"address" example:"dana@example.com"`
	// Main is the one the portal shows. First is the one they are kept under,
	// which cannot be removed.
	Main       bool       `json:"main"`
	First      bool       `json:"first"`
	AddedBy    string     `json:"added_by,omitempty"`
	AddedAt    *time.Time `json:"added_at,omitempty"`
	LastSignIn *time.Time `json:"last_sign_in,omitempty"`
	// NotConfirmed is set when the sign-in system does not confirm it.
	NotConfirmed bool `json:"not_confirmed"`
}

// Owns counts what is somebody's.
type Owns struct {
	Assets      int `json:"assets" example:"31"`
	Automations int `json:"automations" example:"3"`
	APIKeys     int `json:"api_keys" example:"1"`
	// CallsThisWeek are the calls of the last 7 days.
	CallsThisWeek int `json:"calls_7d" example:"214"`
}

// Page is one user with all the page shows. What they can use is at use.
type Page struct {
	User
	// Place is where the user stands in the list the request describes, by
	// their email.
	Place      listquery.Place `json:"place"`
	NotCounted []Uncounted     `json:"not_counted"`
	// SignInRoles are those of the last sign-in, HereRoles those given here.
	SignInRoles []RoleRow    `json:"sign_in_roles"`
	HereRoles   []RoleRow    `json:"here_roles"`
	Addresses   []AddressRow `json:"addresses"`
	// MessagesTo is where their messages go, and MessagesChosen whether they
	// chose it, in place of the main address.
	MessagesTo     string `json:"messages_to" example:"dana@example.com"`
	MessagesChosen bool   `json:"messages_chosen"`
	Tools          Some   `json:"tools"`
	Connections    Some   `json:"connections"`
	Owns           Owns   `json:"owns"`
}

// page handles GET /api/v1/admin/people/{email}/page.
//
// @Summary      Get a user as their page shows them
// @Description  One user, found by any of their addresses: their personas and how they got each, their roles and what each gives, their addresses, where their messages go, how much they can use, and how much is theirs. The version goes with a change in If-Match. With the list's own q, f.* and sort, place says where the user stands in that list and who comes before and after.
// @Tags         People
// @Produce      json
// @Param        email  path   string  true   "An address of the user"
// @Param        q      query  string  false  "The list's search, for place"
// @Param        sort   query  string  false  "The list's order, for place"
// @Success      200  {object}  Page
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/people/{email}/page [get]
func (h *handler) page(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	req, err := listquery.Read(r, h.rows(&view{}).Fields())
	if err != nil {
		listanswer.Failed(w, r, "the user", err)
		return
	}
	e, err := h.one(ctx, r.PathValue(pathEmail))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	var out Page
	var place listquery.Place
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { out, err = h.pageOf(gctx, e); return err })
	g.Go(func() error {
		v, err := h.view(gctx)
		if err == nil {
			place = h.rows(v).Place(h.users(v), req, func(u User) string { return u.Email }, e.Email)
		}
		return err
	})
	if err := g.Wait(); err != nil {
		h.fail(w, r, err)
		return
	}
	out.Place = place
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func (h *handler) pageOf(ctx context.Context, e people.Entry) (Page, error) {
	v := &view{draft: h.cfg.People.Draft(ctx, people.Change{})}
	out := Page{User: h.user(v, e), NotCounted: []Uncounted{}, SignInRoles: []RoleRow{}, HereRoles: []RoleRow{}, Addresses: []AddressRow{}}
	var (
		access    []people.Access
		addresses []people.Address
		shared    map[string]int
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { access, err = h.cfg.People.Store.Access(gctx, []string{e.Email}); return err })
	g.Go(func() (err error) { addresses, err = h.cfg.People.Store.Addresses(gctx, e.Email); return err })
	g.Go(func() (err error) { shared, err = h.cfg.AutomationsByRole(gctx); return err })
	g.Go(func() (err error) { out.Owns, err = h.owns(gctx, e.Email); return err })
	if err := g.Wait(); err != nil {
		return Page{}, fmt.Errorf("reading a user: %w", err)
	}
	// With No access the page still says which personas count again.
	d, person := v.draft.Clear(e.Email), e.Person()
	out.Personas = held(d, person)
	for _, a := range access {
		out.givenByHand(d.Registry(), a.Personas, person)
		for _, role := range a.Roles {
			row := roleRow(d, person, role.Role, shared)
			row.AddedBy, row.AddedAt = role.By, role.At
			out.HereRoles = append(out.HereRoles, row)
		}
	}
	for _, role := range e.Roles {
		out.SignInRoles = append(out.SignInRoles, roleRow(d, person, role, shared))
	}
	out.addresses(e, addresses)
	out.MessagesTo, out.MessagesChosen = cmp.Or(e.NotifyTo, out.Address), e.NotifyTo != "" && e.NotifyTo != out.Address
	use := h.usable(ctx, v.draft, person, h.cfg.Inventory(ctx))
	out.Tools = Some{Can: len(names(use.Tools)), Of: len(use.Tools)}
	out.Connections = Some{Can: len(names(use.Connections)), Of: len(use.Connections)}
	return out, nil
}

func (p *Page) givenByHand(reg *persona.Registry, given []people.AssignedPersona, person people.Person) {
	for _, a := range given {
		if i := slices.IndexFunc(p.Personas, func(o Held) bool { return o.Name == a.Persona }); i >= 0 {
			p.Personas[i].AddedBy, p.Personas[i].AddedAt = a.By, a.At
			continue
		}
		p.NotCounted = append(p.NotCounted, Uncounted{AssignedPersona: a, DisplayName: refNamed(reg, a.Persona).DisplayName, Why: whyNot(reg, a.Persona, person)})
	}
}

// whyNot is why a persona given by hand does not count for a person.
func whyNot(reg *persona.Registry, name string, person people.Person) string {
	if _, there := reg.Get(name); !there {
		return WhyDeleted
	}
	if person.Unverified {
		return AccessNotConfirmed
	}
	return WhyExternal
}

func roleRow(d people.Draft, person people.Person, role string, shared map[string]int) RoleRow {
	e := roleEffect(d, person, role)
	return RoleRow{Role: role, Gives: e.Gives, First: e.First, Automations: shared[role]}
}

func (p *Page) addresses(e people.Entry, others []people.Address) {
	p.Addresses = append(p.Addresses, AddressRow{
		Address: e.Email, Main: p.Address == e.Email, First: true, LastSignIn: e.LastSeenAt, NotConfirmed: e.Person().Unverified,
	})
	for _, a := range others {
		p.Addresses = append(p.Addresses, AddressRow{
			Address: a.Address, Main: p.Address == a.Address, AddedBy: a.AddedBy, AddedAt: a.AddedAt, LastSignIn: a.SignedIn,
		})
	}
	slices.SortStableFunc(p.Addresses, func(a, b AddressRow) int {
		switch {
		case a.Main == b.Main:
			return 0
		case a.Main:
			return -1
		}
		return 1
	})
}

// owns counts by every address: what was made with one before it became
// somebody's stays under it.
func (h *handler) owns(ctx context.Context, email string) (Owns, error) {
	addresses := append([]string{email}, h.cfg.People.Resolver.AliasesOf(email)...)
	out := Owns{}
	err := nojit.Row(ctx, h.cfg.DB, []any{&out.Assets, &out.Automations, &out.CallsThisWeek}, `SELECT
		(SELECT count(*) FROM portal_assets WHERE owner_email = ANY($1) AND deleted_at IS NULL),
		(SELECT count(*) FROM scripts WHERE owner_email = ANY($1)),
		(SELECT count(*) FROM call_records r WHERE COALESCE(NULLIF(r.user_email, ''), r.user_id) = ANY($1) AND r.created_at >= NOW() - INTERVAL '7 days')`,
		pq.Array(addresses))
	if err != nil {
		return Owns{}, fmt.Errorf("counting what a user owns: %w", err)
	}
	for _, k := range h.cfg.Keys() {
		if k.UserEmail != "" && h.cfg.People.Resolver.RecordOf(k.UserEmail) == email {
			out.APIKeys++
		}
	}
	return out, nil
}
