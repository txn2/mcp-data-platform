package personaapi

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/admin/personaaccess"
	"github.com/txn2/mcp-data-platform/internal/admin/personasave"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// How a text of a persona is used.
const (
	ModeAdd     = "add"
	ModeReplace = "replace"
)

// Page is one persona with all the page shows.
type Page struct {
	Row
	// Rank is where it stands in the order of the personas, Place where in
	// the list the request describes.
	Rank  Place           `json:"rank"`
	Place listquery.Place `json:"place"`
	// Order are all personas, the first deciding.
	Order []Ref `json:"order"`
	// Combined is true when people get every persona their roles give.
	Combined bool      `json:"combined"`
	Editable bool      `json:"editable"`
	GivenBy  []GivenBy `json:"given_by"`
	// Mapped are the roles the configuration file gives this persona by.
	Mapped []Role `json:"mapped"`
	Texts  Texts  `json:"texts"`
	// Persona is the whole persona, as POST effective-access takes it.
	Persona personaaccess.Draft `json:"persona"`
	// References are what else names it. The people are at members.
	References personaaccess.References `json:"references"`
}

// page handles GET /api/v1/admin/personas/{name}/page.
//
// @Summary      Get a persona as its page shows it
// @Description  One persona: what it is, the roles that give it with how many people have each, its place in the order, its texts beside the platform's own, its rules, and what else names it. The version goes with a change in If-Match. With the list's own q, f.* and sort, place says where the persona stands in that list and which come before and after it.
// @Tags         Personas
// @Produce      json
// @Param        name  path   string  true   "The persona"
// @Param        q     query  string  false  "The list's search, for place"
// @Param        sort  query  string  false  "The list's order, for place"
// @Success      200  {object}  Page
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/personas/{name}/page [get]
func (h *handler) page(w http.ResponseWriter, r *http.Request) {
	req, err := listquery.Read(r, rows.Fields())
	if err != nil {
		listanswer.Failed(w, r, "the persona", err)
		return
	}
	h.answerPage(w, r, http.StatusOK, r.PathValue(pathName), req)
}

func (h *handler) answerPage(w http.ResponseWriter, r *http.Request, status int, name string, req listquery.Request) {
	out, err := h.pageOf(r.Context(), name, req)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpjson.WriteJSON(w, status, out)
}

func (h *handler) pageOf(ctx context.Context, name string, req listquery.Request) (Page, error) {
	var v *view
	var refs personaaccess.References
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { v, err = h.view(ctx); return err })
	g.Go(func() (err error) { refs, err = h.cfg.Report.References(ctx, name); return err })
	if err := g.Wait(); err != nil {
		return Page{}, fmt.Errorf("reading a persona: %w", err)
	}
	p, ok := v.find(name)
	if !ok {
		return Page{}, errNotThere
	}
	refs.People = []string{}
	all := h.rows(v)
	out := Page{
		Row: h.row(v, p), Rank: v.place(p), Place: rows.Place(all, req, func(r Row) string { return r.Name }, name), Order: []Ref{}, Combined: h.combined(), Editable: h.cfg.People != nil,
		GivenBy: v.givenBy(p, p.Roles), Mapped: []Role{}, Persona: personaaccess.DraftOf(p, v.inv), References: refs,
		Texts: Texts{
			Description:  textOf(p.Context.DescriptionPrefix, p.Context.DescriptionOverride, h.cfg.Description(ctx), p.ApplyDescription),
			Instructions: textOf(p.Context.AgentInstructionsSuffix, p.Context.AgentInstructionsOverride, h.cfg.Instructions(ctx), p.ApplyAgentInstructions),
		},
	}
	for _, other := range v.personas {
		out.Order = append(out.Order, refOf(other))
	}
	for _, role := range v.roles() {
		if h.cfg.RoleMapping[role.Role] == name {
			out.Mapped = append(out.Mapped, role)
		}
	}
	for role, gives := range h.cfg.RoleMapping {
		if gives == name && !slices.ContainsFunc(out.Mapped, func(have Role) bool { return have.Role == role }) {
			out.Mapped = append(out.Mapped, Role{Role: role, Gives: []Ref{}})
		}
	}
	slices.SortFunc(out.Mapped, func(a, b Role) int { return cmp.Compare(a.Role, b.Role) })
	return out, nil
}

func textOf(add, replace, platform string, read func(string) string) Text {
	out := Text{Mode: ModeAdd, Text: add, Platform: platform, Read: read(platform)}
	if replace != "" {
		out.Mode, out.Text = ModeReplace, replace
	}
	return out
}

// givenBy says who has each of some roles, and what else the role gives.
func (v *view) givenBy(p *persona.Persona, names []string) []GivenBy {
	known := map[string]Role{}
	for _, role := range v.roles() {
		known[role.Role] = role
	}
	out := make([]GivenBy, 0, len(names))
	for _, name := range names {
		g := GivenBy{Role: known[name]}
		g.Role.Role = name
		g.Gives = slices.DeleteFunc(slices.Clone(g.Gives), func(other Ref) bool { return other.Name == p.Name })
		if g.Gives == nil {
			g.Gives = []Ref{}
		}
		for _, e := range v.people {
			if slices.Contains(v.rolesOf(e), name) && !slices.Contains(v.held[e.Email], p.Name) {
				g.OtherFirst++
			}
		}
		out = append(out, g)
	}
	return out
}

// Removal is what deleting a persona does, or going back to the file.
type Removal struct {
	// ToFile is true when the configuration file has it too: it is then as
	// the file says.
	ToFile bool `json:"to_file"`
	// Refused says why it cannot be done, empty when it can.
	Refused string `json:"refused,omitempty"`
	// People have it now, and NoOther of those who lose it have no persona at
	// all afterwards.
	People int `json:"people" example:"24"`
	Moved
	NoOther int `json:"no_other" example:"21"`
	// ByHand would have it again at once if one with this name was added.
	ByHand int `json:"by_hand" example:"5"`
	// RolesGone and RolesBack are the difference to the file's.
	RolesGone []string `json:"roles_gone"`
	RolesBack []string `json:"roles_back"`
	// For is whom it is for afterwards, when that changes.
	For        string                   `json:"for,omitempty" example:"internal"`
	References personaaccess.References `json:"references"`
}

// removal handles GET /api/v1/admin/personas/{name}/removal.
//
// @Summary      What deleting a persona does
// @Description  Who loses it, who then has no persona, which automations and keys lose its access, and what goes on naming it. For a persona the configuration file has too, what changes when the file's serves again. It changes nothing.
// @Tags         Personas
// @Produce      json
// @Param        name  path  string  true  "The persona"
// @Success      200  {object}  Removal
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/personas/{name}/removal [get]
func (h *handler) removal(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue(pathName)
	v, err := h.view(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	p, ok := v.find(name)
	if !ok {
		h.fail(w, r, errNotThere)
		return
	}
	out := Removal{Refused: h.notDeletable(p), RolesGone: []string{}, RolesBack: []string{}}
	if out.References, err = h.cfg.Report.References(r.Context(), name); err != nil {
		h.fail(w, r, err)
		return
	}
	out.References.People = []string{}
	file := h.cfg.Saver.FromFile(name)
	after := h.without(v, name)
	if file != nil && p.Source != personasave.SourceFile {
		out.ToFile = true
		after = v.draft.With(h.cfg.AdminPersona, func(reg *persona.Registry) { _ = reg.Register(file) })
		out.RolesGone, out.RolesBack = minus(p.Roles, file.Roles), minus(file.Roles, p.Roles)
		if forWhom(file) != forWhom(p) {
			out.For = forWhom(file)
		}
	}
	next := v.heldIn(after)
	out.Moved = h.moved(v, next, name)
	out.count(v, name, next)
	if out.Refused == "" {
		out.Refused, err = h.refusedFor(r.Context(), people.Change{Refusal: noAdministrator, Personas: func(reg *persona.Registry) {
			_ = reg.Unregister(name)
			if file != nil {
				_ = reg.Register(file)
			}
		}})
		if err != nil {
			h.fail(w, r, err)
			return
		}
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// count is who has the persona, and who has none afterwards.
func (o *Removal) count(v *view, name string, next map[string][]string) {
	for _, e := range v.people {
		if slices.Contains(v.held[e.Email], name) {
			o.People++
			if len(next[e.Email]) == 0 {
				o.NoOther++
			}
		}
		if slices.Contains(v.draft.Assigned(e.Email), name) {
			o.ByHand++
		}
	}
}

func minus(a, b []string) []string {
	return slices.DeleteFunc(orEmpty(slices.Clone(a)), func(s string) bool { return slices.Contains(b, s) })
}

// Member is one person who has a persona, or was given it by hand.
type Member struct {
	Email     string `json:"email" example:"dana@example.com"`
	FirstName string `json:"first_name,omitempty" example:"Dana"`
	LastName  string `json:"last_name,omitempty" example:"Scully"`
	// Roles are those that give it to them.
	Roles []string `json:"roles"`
	// ByHand says who added them, absent when nobody did.
	ByHand *people.AssignedPersona `json:"by_hand,omitempty"`
	// Also are the other personas they have.
	Also []Ref `json:"also"`
	// Counted is false for somebody added by hand who does not have it yet,
	// because their sign-in does not confirm the address.
	Counted bool `json:"counted"`
	// Instead are the personas they have once they are removed here.
	Instead []Ref `json:"instead"`
	// NotRemovable says why they cannot be removed here, empty when they can.
	NotRemovable string `json:"not_removable,omitempty"`
	// Version goes with the removal in If-Match.
	Version string `json:"version"`
}

// Members is a page of the people of a persona.
type Members struct {
	listquery.Counts
	Members []Member `json:"members"`
	// People counts who has it.
	People int `json:"people" example:"24"`
	// Addable is false for a persona only a role can give.
	Addable bool `json:"addable"`
	// Added are those of the addresses asked for in among who were added by
	// hand already, as they were asked for.
	Added []string `json:"added"`
}

// byShownName orders people by the name the page shows, the address for
// somebody without one.
func byShownName(a, b Member) int {
	return cmp.Or(strings.Compare(a.shown(), b.shown()), strings.Compare(a.Email, b.Email))
}

func (m Member) shown() string {
	return strings.ToLower(cmp.Or(strings.TrimSpace(m.FirstName+" "+m.LastName), m.Email))
}

var members = listquery.Memory[Member]{
	Text: func(m Member) []string {
		out := append([]string{m.FirstName + " " + m.LastName, m.Email}, m.Roles...)
		for _, p := range m.Also {
			out = append(out, p.DisplayName)
		}
		return out
	},
	Name: func(m Member) []string { return []string{m.FirstName + " " + m.LastName, m.Email} },
	Filters: map[string]func(Member) []string{"view": func(m Member) []string {
		if !m.Counted {
			return []string{"not_counted"}
		}
		out := []string{"everyone"}
		if len(m.Roles) > 0 {
			out = append(out, "by_role")
		}
		if m.ByHand != nil {
			out = append(out, "by_hand")
		}
		if len(m.Also) > 0 {
			out = append(out, "also")
		}
		return out
	}},
	Sorts:   map[string]func(a, b Member) int{pathName: byShownName},
	Default: byShownName,
	Labels: map[string]func(string) string{"view": func(v string) string {
		return map[string]string{
			"everyone": "Everyone", "by_role": "By role", "by_hand": "Added by hand", "also": "Has other personas", "not_counted": "Not signed in yet",
		}[v]
	}},
}

// members handles GET /api/v1/admin/personas/{name}/members.
//
// @Summary      List the people of a persona
// @Description  Who has the persona, how each got it, and which other personas they have. f.view is everyone, by_role, by_hand, also, or not_counted: added by hand, with an address their sign-in does not confirm.
// @Tags         Personas
// @Produce      json
// @Param        name      path   string  true   "The persona"
// @Param        q         query  string  false  "Name, address, role or other persona"
// @Param        among     query  []string  false  "Addresses, up to 200: added says which of them were added by hand already"  collectionFormat(multi)
// @Param        page      query  int     false  "Page"
// @Param        per_page  query  int     false  "Rows on a page"
// @Success      200  {object}  Members
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/personas/{name}/members [get]
func (h *handler) members(w http.ResponseWriter, r *http.Request) {
	req, err := listquery.Read(r, members.Fields())
	if err != nil {
		listanswer.Failed(w, r, "the people", err)
		return
	}
	among := r.URL.Query()["among"]
	if len(among) > maxPeople {
		h.fail(w, r, invalid(fmt.Sprintf("Request up to %d people at once.", maxPeople)))
		return
	}
	p, all, err := h.membersOf(r.Context(), r.PathValue(pathName))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := Members{Addable: !p.External, Added: h.added(p.Name, among)}
	for _, m := range all {
		if m.Counted {
			out.People++
		}
	}
	out.Members, out.Counts = members.Of(all, req)
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// added are those of emails the persona was given to by hand, whether it counts
// for them now or not.
func (h *handler) added(name string, emails []string) []string {
	snap, out := h.cfg.People.Resolver.Snapshot(), []string{}
	for _, email := range emails {
		if slices.Contains(snap.Assigned[h.cfg.People.Resolver.RecordOf(email)], name) {
			out = append(out, email)
		}
	}
	return out
}

func (h *handler) membersOf(ctx context.Context, name string) (*persona.Persona, []Member, error) {
	v, err := h.view(ctx)
	if err != nil {
		return nil, nil, err
	}
	p, ok := v.find(name)
	if !ok {
		return nil, nil, errNotThere
	}
	byHand := []string{}
	for _, e := range v.people {
		if slices.Contains(v.draft.Assigned(e.Email), name) {
			byHand = append(byHand, e.Email)
		}
	}
	given, err := h.givenByHand(ctx, name, byHand)
	if err != nil {
		return nil, nil, err
	}
	out := []Member{}
	for _, e := range v.people {
		if has := slices.Contains(v.held[e.Email], name); has || !v.draft.NoAccess(e.Email) && slices.Contains(byHand, e.Email) {
			out = append(out, h.memberOf(v, p, e, has, given))
		}
	}
	return p, out, nil
}

// givenByHand is who gave the persona to each of emails, and when.
func (h *handler) givenByHand(ctx context.Context, name string, emails []string) (map[string]people.AssignedPersona, error) {
	access, err := h.cfg.People.Store.Access(ctx, emails)
	if err != nil {
		return nil, err
	}
	given := map[string]people.AssignedPersona{}
	for _, a := range access {
		for _, g := range a.Personas {
			if g.Persona == name {
				given[a.Email] = g
			}
		}
	}
	return given, nil
}

func (h *handler) memberOf(v *view, p *persona.Persona, e people.Entry, has bool, given map[string]people.AssignedPersona) Member {
	m := Member{
		Email: h.cfg.People.Resolver.PrimaryOf(e.Email), FirstName: e.FirstName, LastName: e.LastName, Roles: []string{}, Counted: has,
		Also: []Ref{}, Instead: []Ref{}, Version: h.cfg.People.Version(e.Email),
	}
	for _, other := range v.draft.Holds(e.Person()) {
		if other.Name != p.Name {
			m.Also = append(m.Also, refOf(other))
		}
	}
	for _, then := range v.draft.Without(e.Email, p.Name).Holds(e.Person()) {
		if then.Name != p.Name {
			m.Instead = append(m.Instead, refOf(then))
		}
	}
	if has {
		m.Roles = v.draft.GivenBy(e.Person(), p.Name)
	}
	if g, ok := given[e.Email]; ok {
		m.ByHand = &g
	} else {
		m.NotRemovable = "The role " + strings.Join(m.Roles, " or ") + " assigns this persona. Remove the role in your sign-in system or on the page of the user"
	}
	return m
}

// member handles GET /api/v1/admin/personas/{name}/members/{email}.
//
// @Summary      What removing a person from a persona does
// @Tags         Personas
// @Produce      json
// @Param        name   path  string  true  "The persona"
// @Param        email  path  string  true  "The person"
// @Success      200  {object}  Member
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/personas/{name}/members/{email} [get]
func (h *handler) member(w http.ResponseWriter, r *http.Request) {
	name, record := r.PathValue(pathName), h.cfg.People.Resolver.RecordOf(r.PathValue(pathEmail))
	_, all, err := h.membersOf(r.Context(), name)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	i := slices.IndexFunc(all, func(m Member) bool { return h.cfg.People.Resolver.RecordOf(m.Email) == record })
	if i < 0 {
		httpjson.WriteError(w, http.StatusNotFound, "This person does not have the persona.")
		return
	}
	m := all[i]
	if m.NotRemovable == "" {
		m.NotRemovable, err = h.refusedFor(r.Context(), people.Change{
			Refusal: "At least one administrator is required. Add another person to this persona first.",
			People: func(s *people.Snapshot) {
				s.Assigned[record] = slices.DeleteFunc(slices.Clone(s.Assigned[record]), func(have string) bool { return have == name })
			},
		})
		if err != nil {
			h.fail(w, r, err)
			return
		}
	}
	httpjson.WriteJSON(w, http.StatusOK, m)
}
