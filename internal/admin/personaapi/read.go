package personaapi

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/admin/personaaccess"
	"github.com/txn2/mcp-data-platform/internal/admin/personasave"
	"github.com/txn2/mcp-data-platform/internal/configlog"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// fieldPeople is the filter and order by people, and names them in the audit
// log.
const fieldPeople = "people"

// Whom a persona is for.
const (
	ForInternal = "internal"
	ForExternal = "external"
	ForProgram  = "program"
)

// Where a persona is set.
const (
	SetPortal = "portal"
	SetFile   = "file"
	SetBoth   = "both"
)

// Ref names a persona.
type Ref struct {
	Name        string `json:"name" example:"analyst"`
	DisplayName string `json:"display_name" example:"Analyst"`
}

func refOf(p *persona.Persona) Ref { return Ref{Name: p.Name, DisplayName: title(p)} }

// Row is one persona as the list shows it.
type Row struct {
	Name        string `json:"name" example:"analyst"`
	DisplayName string `json:"display_name" example:"Analyst"`
	Description string `json:"description" example:"Asks questions about sales and stock."`
	// For is internal, external or program.
	For   string   `json:"for" example:"internal"`
	Roles []string `json:"roles"`
	// SetIn is portal, file, or both: the portal, in place of the file.
	SetIn string `json:"set_in" example:"portal"`
	// Administrator marks the persona that gives Administration.
	Administrator bool `json:"administrator"`
	// People counts who has it, Only those of them who have no other and
	// would get none, and ByHand those an administrator added.
	People int `json:"people" example:"24"`
	Only   int `json:"only" example:"21"`
	ByHand int `json:"by_hand" example:"5"`
	// APIKeys counts the keys that have it.
	APIKeys int `json:"api_keys" example:"1"`
	// Use counts what its people can really use.
	Use personaaccess.Use `json:"use"`
	// ChangedAt is absent for one that only the configuration file has.
	ChangedAt *time.Time `json:"changed_at,omitempty"`
	ChangedBy string     `json:"changed_by,omitempty" example:"dana@example.com"`
	// Version goes with a change in If-Match.
	Version string `json:"version" example:"412"`
	// NotDeletable says why it cannot be deleted, empty when it can.
	NotDeletable string `json:"not_deletable,omitempty" example:"This persona is required"`

	tools, connections []string
}

// List is a page of personas.
type List struct {
	listquery.Counts
	Personas []Row `json:"personas"`
	// Editable is false when personas are set in the configuration file only.
	Editable bool `json:"editable"`
	// Combined is true when somebody whose roles give several personas gets
	// all of them, not the first.
	Combined bool `json:"combined"`
}

// view is everything about personas at one moment: the personas in the order
// that decides, and who holds what by the rule of a sign-in.
type view struct {
	personas []*persona.Persona
	draft    people.Draft
	people   []people.Entry
	versions map[string]configlog.Latest
	inv      personaaccess.Inventory
	// held are the personas of each person, by address.
	held map[string][]string
}

func (h *handler) view(ctx context.Context) (*view, error) {
	v := &view{versions: map[string]configlog.Latest{}, held: map[string][]string{}}
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error { v.inv = h.cfg.Inventory(ctx); return nil })
	if h.cfg.People != nil {
		g.Go(func() (err error) { v.people, err = h.cfg.People.Store.Directory(ctx, ""); return err })
		g.Go(func() error { v.draft = h.cfg.People.Draft(ctx, people.Change{}); return nil })
	}
	if h.cfg.Versions != nil {
		g.Go(func() error {
			latest, err := h.cfg.Versions(ctx, "")
			for _, l := range latest {
				v.versions[l.Key] = l
			}
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading the personas: %w", err)
	}
	if h.cfg.People == nil {
		v.personas = h.cfg.Personas.All()
	} else {
		v.personas = v.draft.Registry().All()
	}
	persona.SortByPriority(v.personas)
	for _, e := range v.people {
		v.held[e.Email] = namesOf(v.draft.Holds(e.Person()))
	}
	return v, nil
}

func namesOf(held []*persona.Persona) []string {
	out := make([]string, 0, len(held))
	for _, p := range held {
		out = append(out, p.Name)
	}
	return out
}

func (v *view) find(name string) (*persona.Persona, bool) {
	i := slices.IndexFunc(v.personas, func(p *persona.Persona) bool { return p.Name == name })
	if i < 0 {
		return nil, false
	}
	return v.personas[i], true
}

// holders are the people who have a persona.
func (v *view) holders(name string) []people.Entry {
	out := []people.Entry{}
	for _, e := range v.people {
		if slices.Contains(v.held[e.Email], name) {
			out = append(out, e)
		}
	}
	return out
}

// without is the draft in which a persona is deleted.
func (h *handler) without(v *view, name string) people.Draft {
	return v.draft.With(h.cfg.AdminPersona, func(reg *persona.Registry) { _ = reg.Unregister(name) })
}

func forWhom(p *persona.Persona) string {
	switch {
	case p.External:
		return ForExternal
	case p.ServiceAccount:
		return ForProgram
	}
	return ForInternal
}

func (h *handler) row(v *view, p *persona.Persona) Row {
	f := persona.NewToolFilter(nil)
	out := Row{
		Name: p.Name, DisplayName: title(p), Description: p.Description, For: forWhom(p), Roles: orEmpty(p.Roles), SetIn: setIn(p.Source),
		Administrator: p.Name == h.cfg.AdminPersona, Use: personaaccess.UseOf(p, v.inv), Version: configlog.NeverChanged,
		NotDeletable: h.notDeletable(p),
	}
	if l, ok := v.versions[p.Name]; ok {
		out.Version = l.Version
		if out.SetIn != SetFile {
			out.ChangedAt, out.ChangedBy = &l.ChangedAt, l.ChangedBy
		}
	}
	report := personaaccess.Evaluate(personaaccess.Subject{Persona: p}, personaaccess.Inventory{Tools: v.inv.Tools, Connections: v.inv.Connections})
	for _, t := range report.Tools.Items {
		if t.Callable {
			out.tools = append(out.tools, t.Name)
		}
	}
	for _, c := range v.inv.Connections {
		if !p.External && f.IsConnectionAllowed(p, c.Name) {
			out.connections = append(out.connections, c.Name)
		}
	}
	if h.cfg.People == nil {
		return out
	}
	h.countHolders(&out, v, p)
	return out
}

// countHolders fills in who has the persona.
func (h *handler) countHolders(out *Row, v *view, p *persona.Persona) {
	gone := h.without(v, p.Name)
	for _, e := range v.holders(p.Name) {
		out.People++
		if len(gone.Holds(e.Person())) == 0 {
			out.Only++
		}
		if slices.Contains(v.draft.Assigned(e.Email), p.Name) {
			out.ByHand++
		}
	}
	out.APIKeys = v.draft.KeysOf(p.Name, h.cfg.Keys(), personsOf(v.people))
}

func personsOf(entries []people.Entry) []people.Person {
	out := make([]people.Person, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.Person())
	}
	return out
}

func setIn(source string) string {
	switch source {
	case personasave.SourceFile:
		return SetFile
	case personasave.SourceBoth:
		return SetBoth
	}
	return SetPortal
}

func (h *handler) notDeletable(p *persona.Persona) string {
	switch {
	case h.cfg.People == nil || p.Source == personasave.SourceFile:
		return "It is set in the configuration file"
	case h.cfg.Saver.CanDelete(p.Name) != nil:
		return "This persona is required"
	}
	return ""
}

func orEmpty(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}

func some(l []string, none string) []string {
	if len(l) == 0 {
		return []string{none}
	}
	return l
}

// none is the value of a filter for a persona without any.
const none = "none"

var rows = listquery.Memory[Row]{
	Text: func(r Row) []string {
		return append([]string{r.DisplayName, r.Name, r.Description, forLabels[r.For]}, r.Roles...)
	},
	Name: func(r Row) []string { return []string{r.DisplayName, r.Name} },
	Filters: map[string]func(Row) []string{
		"role":       func(r Row) []string { return some(r.Roles, none) },
		"tool":       func(r Row) []string { return some(r.tools, none) },
		"connection": func(r Row) []string { return some(r.connections, none) },
		"for":        func(r Row) []string { return []string{r.For} },
		"set_in":     func(r Row) []string { return []string{r.SetIn} },
		fieldPeople: func(r Row) []string {
			switch {
			case r.For == ForProgram:
				return []string{ForProgram}
			case r.People > 0:
				return []string{"somebody"}
			}
			return []string{"nobody"}
		},
	},
	Sorts: map[string]func(a, b Row) int{
		"name":        func(a, b Row) int { return cmp.Compare(strings.ToLower(a.DisplayName), strings.ToLower(b.DisplayName)) },
		fieldPeople:   func(a, b Row) int { return cmp.Compare(a.People, b.People) },
		"tools":       func(a, b Row) int { return cmp.Compare(a.Use.Tools, b.Use.Tools) },
		"connections": func(a, b Row) int { return cmp.Compare(a.Use.Connections, b.Use.Connections) },
		"changed":     func(a, b Row) int { return at(a.ChangedAt).Compare(at(b.ChangedAt)) },
	},
	Default: func(a, b Row) int {
		return cmp.Or(cmp.Compare(b.People, a.People), cmp.Compare(strings.ToLower(a.DisplayName), strings.ToLower(b.DisplayName)), cmp.Compare(a.Name, b.Name))
	},
	Labels: map[string]func(string) string{
		"role":       func(v string) string { return label(v, "No role") },
		"tool":       func(v string) string { return label(v, "No tool") },
		"connection": func(v string) string { return label(v, "No connection") },
		"for":        func(v string) string { return forLabels[v] },
		"set_in": func(v string) string {
			return map[string]string{SetPortal: "Portal", SetFile: "Configuration file", SetBoth: "Portal (overrides the file)"}[v]
		},
		fieldPeople: func(v string) string {
			return map[string]string{ForProgram: "Program", "somebody": "Assigned", "nobody": "Not assigned"}[v]
		},
	},
}

var forLabels = map[string]string{ForInternal: "Internal people", ForExternal: "External people", ForProgram: "Program"}

func label(v, forNone string) string {
	if v == none {
		return forNone
	}
	return v
}

func at(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

// list handles GET /api/v1/admin/personas/list.
//
// @Summary      List personas as the page shows them
// @Description  Every persona with who has it, what its people can really use, where it is set and when it was changed. Filters: role, tool, connection, for, set_in, people. Sorts: people, name, tools, connections, changed.
// @Tags         Personas
// @Produce      json
// @Param        q         query  string  false  "Words in the name, description or roles"
// @Param        sort      query  string  false  "people, name, tools, connections or changed; - in front turns it around"
// @Param        page      query  int     false  "Page"
// @Param        per_page  query  int     false  "Rows on a page"
// @Success      200  {object}  List
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/personas/list [get]
func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	req, err := listquery.Read(r, rows.Fields())
	if err != nil {
		listanswer.Failed(w, r, "the personas", err)
		return
	}
	v, err := h.view(r.Context())
	if err != nil {
		listanswer.Failed(w, r, "the personas", err)
		return
	}
	page, counts := rows.Of(h.rows(v), req)
	httpjson.WriteJSON(w, http.StatusOK, List{Counts: counts, Personas: page, Editable: h.cfg.People != nil, Combined: h.combined()})
}

func (h *handler) rows(v *view) []Row {
	out := make([]Row, 0, len(v.personas))
	for _, p := range v.personas {
		out = append(out, h.row(v, p))
	}
	return out
}

func (h *handler) combined() bool { return h.cfg.Personas.Combine() == persona.CombineAll }

// roles handles GET /api/v1/admin/personas/roles.
//
// @Summary      List the roles that can give a persona
// @Description  Every role somebody signed in with or was given here, every role a persona names, and every role an automation is shared with, with how many people have it and which personas it gives.
// @Tags         Personas
// @Produce      json
// @Success      200  {object}  Roles
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/personas/roles [get]
func (h *handler) roles(w http.ResponseWriter, r *http.Request) {
	v, err := h.view(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	shared := map[string]int{}
	if h.cfg.AutomationsByRole != nil {
		if shared, err = h.cfg.AutomationsByRole(r.Context()); err != nil {
			h.fail(w, r, err)
			return
		}
	}
	out := v.roles()
	for i := range out {
		out[i].Automations = shared[out[i].Role]
		delete(shared, out[i].Role)
	}
	for _, role := range slices.Sorted(maps.Keys(shared)) {
		out = append(out, Role{Role: role, Gives: []Ref{}, Automations: shared[role]})
	}
	httpjson.WriteJSON(w, http.StatusOK, Roles{Roles: out})
}

func (v *view) roles() []Role {
	by := map[string]*Role{}
	of := func(name string) *Role {
		if by[name] == nil {
			by[name] = &Role{Role: name, Gives: []Ref{}}
		}
		return by[name]
	}
	for _, e := range v.people {
		for _, name := range v.rolesOf(e) {
			role := of(name)
			role.People++
			role.Seen = true
		}
	}
	for _, p := range v.personas {
		for _, name := range p.Roles {
			role := of(name)
			role.Gives = append(role.Gives, refOf(p))
		}
	}
	out := make([]Role, 0, len(by))
	for _, role := range by {
		out = append(out, *role)
	}
	slices.SortFunc(out, func(a, b Role) int { return cmp.Or(cmp.Compare(b.People, a.People), cmp.Compare(a.Role, b.Role)) })
	return out
}

// rolesOf are the roles a person presents, each once, without the personas
// given to them by hand.
func (v *view) rolesOf(e people.Entry) []string {
	out := []string{}
	for _, role := range v.draft.Roles(e.Person()) {
		if !persona.IsAssignedRole(role) && !slices.Contains(out, role) {
			out = append(out, role)
		}
	}
	return out
}

func (v *view) place(p *persona.Persona) Place {
	return Place{Position: slices.Index(v.personas, p) + 1, Of: len(v.personas)}
}

// compare handles GET /api/v1/admin/personas/compare.
//
// @Summary      Compare two personas
// @Tags         Personas
// @Produce      json
// @Param        a  query  string  true  "The first persona"
// @Param        b  query  string  true  "The second persona"
// @Success      200  {object}  Comparison
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/personas/compare [get]
func (h *handler) compare(w http.ResponseWriter, r *http.Request) {
	v, err := h.view(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	a, okA := v.find(r.URL.Query().Get("a"))
	b, okB := v.find(r.URL.Query().Get("b"))
	if !okA || !okB {
		h.fail(w, r, errNotThere)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, Comparison{A: h.compared(v, a), B: h.compared(v, b)})
}

func (h *handler) compared(v *view, p *persona.Persona) Compared {
	report := personaaccess.Evaluate(personaaccess.Subject{Persona: p, Admin: h.isAdmin(p)}, v.inv)
	row := h.row(v, p)
	return Compared{
		Row: row, Rank: v.place(p), Tools: orEmpty(row.tools), Connections: orEmpty(row.connections),
		Portal: report.Portal.Effective, Sharing: report.Sharing, Messages: report.MessagePeople, APIRules: len(p.APIRoutes),
		OwnDescription:  p.Context.DescriptionPrefix != "" || p.Context.DescriptionOverride != "",
		OwnInstructions: p.Context.AgentInstructionsSuffix != "" || p.Context.AgentInstructionsOverride != "",
	}
}

func (h *handler) isAdmin(p *persona.Persona) bool {
	return h.cfg.AdminPersona != "" && p.Name == h.cfg.AdminPersona && !p.External
}
