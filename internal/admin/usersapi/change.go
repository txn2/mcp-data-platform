package usersapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// fieldPeople names the people of a change in the audit log.
const fieldPeople = "people"

// Limits of one change.
const (
	maxPeople = 200
	maxEmail  = 254
	maxName   = 100
)

// known handles POST /api/v1/admin/people/known.
//
// @Summary      Look addresses up before adding them
// @Description  Which of up to 200 addresses are new, which are not whole addresses, and which somebody here has already, as their main address or another one. It changes nothing.
// @Tags         People
// @Accept       json
// @Produce      json
// @Param        body  body  Addresses  true  "The addresses"
// @Success      200  {object}  Checked
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/people/known [post]
func (h *handler) known(w http.ResponseWriter, r *http.Request) {
	var in Addresses
	if !decode(w, r, &in) {
		return
	}
	if len(in.Emails) > maxPeople {
		h.fail(w, r, tooMany(len(in.Emails)))
		return
	}
	v, err := h.view(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, h.sort(v, in.Emails))
}

// sort says of each address whether it is new, wrong or here already.
func (h *handler) sort(v *view, emails []string) Checked {
	out := Checked{New: []string{}, Wrong: []string{}, Already: []Known{}}
	asked := make([]string, 0, len(emails))
	for _, raw := range emails {
		email := strings.ToLower(strings.TrimSpace(raw))
		if email == "" || slices.Contains(asked, email) {
			continue
		}
		asked = append(asked, email)
		switch u, here := h.whoHas(v, email); {
		case here:
			out.Already = append(out.Already, Known{Asked: email, User: u})
		case !people.IsAddress(email) || len(email) > maxEmail:
			out.Wrong = append(out.Wrong, email)
		default:
			out.New = append(out.New, email)
		}
	}
	return out
}

func tooMany(n int) error {
	return invalid(fmt.Sprintf("You chose %d people. Choose up to %d at once.", n, maxPeople))
}

func (h *handler) whoHas(v *view, email string) (User, bool) {
	record := h.cfg.People.Resolver.RecordOf(email)
	i := slices.IndexFunc(v.people, func(e people.Entry) bool { return e.Email == record })
	if i < 0 {
		return User{}, false
	}
	return h.user(v, v.people[i]), true
}

// add handles POST /api/v1/admin/people/new.
//
// @Summary      Add users
// @Description  Adds one or up to 200 people before their first sign-in, all with the same personas, which count once their sign-in confirms the address. An address somebody here has already is named and left alone. The portal sends them no message. The answer says how to take it back; whoever has signed in or was changed by then stays, and the undo says how many.
// @Tags         People
// @Accept       json
// @Produce      json
// @Param        body  body  NewUsers  true  "The people"
// @Success      201  {object}  Added
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/people/new [post]
func (h *handler) add(w http.ResponseWriter, r *http.Request) {
	var in NewUsers
	if !decode(w, r, &in) {
		return
	}
	ctx, by := r.Context(), h.cfg.Author(r)
	all, err := newPeople(in.Users)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	done, err := h.cfg.People.AddPeople(ctx, all, in.Personas, by)
	h.cfg.Trail.Record(ctx, by, "people.add", map[string]any{fieldPeople: done.Added, "personas": in.Personas}, err)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	v, err := h.view(ctx)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := Added{Added: []User{}, Already: []Known{}}
	for _, p := range all {
		email := strings.ToLower(strings.TrimSpace(p.Email))
		u, here := h.whoHas(v, email)
		switch _, was := done.Known[email]; {
		case !here:
		case was:
			out.Already = append(out.Already, Known{Asked: email, User: u})
		default:
			out.Added = append(out.Added, u)
		}
	}
	if len(done.Added) > 0 {
		out.Undo = h.cfg.Trail.Undo(ctx, undo.Step{Kind: undoAdded, Subject: done.Added[0], By: by, Before: done.Was})
	}
	httpjson.WriteJSON(w, http.StatusCreated, out)
}

func newPeople(all []NewUser) ([]people.NewPerson, error) {
	switch {
	case len(all) == 0:
		return nil, invalid("Enter an email address.")
	case len(all) > maxPeople:
		return nil, tooMany(len(all))
	}
	out := make([]people.NewPerson, 0, len(all))
	seen := map[string]bool{}
	for _, u := range all {
		email := strings.ToLower(strings.TrimSpace(u.Email))
		switch {
		case !people.IsAddress(email) || len(email) > maxEmail:
			return nil, invalid(fmt.Sprintf("This is not a valid email address: %s.", email))
		case utf8.RuneCountInString(u.FirstName) > maxName:
			return nil, invalid(fmt.Sprintf("The first name has more than %d characters.", maxName))
		case utf8.RuneCountInString(u.LastName) > maxName:
			return nil, invalid(fmt.Sprintf("The last name has more than %d characters.", maxName))
		}
		if !seen[email] {
			seen[email] = true
			out = append(out, people.NewPerson{Email: email, FirstName: u.FirstName, LastName: u.LastName})
		}
	}
	return out, nil
}

func (h *handler) dropAdded(ctx context.Context, by, _ string, raw json.RawMessage) error {
	var was []people.Access
	if err := json.Unmarshal(raw, &was); err != nil {
		return fmt.Errorf("reading who was added: %w", err)
	}
	gone, err := h.cfg.People.DropAdded(ctx, was)
	h.cfg.Trail.Record(ctx, by, "people.remove_added", map[string]any{fieldPeople: gone, "stay": len(was) - len(gone)}, err)
	switch {
	case err != nil:
		return fmt.Errorf("taking back that people were added: %w", err)
	case len(gone) == 0:
		return undo.ErrChanged
	case len(gone) < len(was):
		return &undo.PartError{Left: len(was) - len(gone)}
	}
	return nil
}

// Change is one change of the access of one or several users. Send the
// version of a user who is changed alone in If-Match.
type Change struct {
	People         []string `json:"people" example:"dana@example.com" validate:"required"`
	AddPersonas    []string `json:"add_personas,omitempty" example:"finance"`
	RemovePersonas []string `json:"remove_personas,omitempty"`
	AddRoles       []string `json:"add_roles,omitempty"`
	RemoveRoles    []string `json:"remove_roles,omitempty"`
	// NoAccess sets it with true and clears it with false.
	NoAccess *bool `json:"no_access,omitempty"`
}

func (c Change) edit(by string) (people.Edit, error) {
	switch {
	case len(c.People) == 0:
		return people.Edit{}, invalid("Choose at least one user.")
	case len(c.People) > maxPeople:
		return people.Edit{}, tooMany(len(c.People))
	case len(c.AddPersonas)+len(c.RemovePersonas)+len(c.AddRoles)+len(c.RemoveRoles) == 0 && c.NoAccess == nil:
		return people.Edit{}, invalid("Choose what to change.")
	}
	return people.Edit{
		People: c.People, Add: c.AddPersonas, Remove: c.RemovePersonas, AddRoles: c.AddRoles, RemoveRoles: c.RemoveRoles, NoAccess: c.NoAccess, By: by,
	}, nil
}

// Changed is for whom something changed.
type Changed struct {
	Changed int `json:"changed" example:"3"`
	// Users are those that were changed, as they are now.
	Users []User       `json:"users"`
	Undo  *undo.Ticket `json:"undo,omitempty"`
}

// change handles POST /api/v1/admin/people/access.
//
// @Summary      Change the access of users
// @Description  Gives or takes personas and roles, and sets or clears No access, for one or up to 200 users as one change: for all of them, or for nobody when it would leave nobody who can administer. It counts from their next request. The answer says how to take it back.
// @Tags         People
// @Accept       json
// @Produce      json
// @Param        body  body  Change  true  "The change"
// @Success      200  {object}  Changed
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/people/access [post]
func (h *handler) change(w http.ResponseWriter, r *http.Request) {
	var in Change
	if !decode(w, r, &in) {
		return
	}
	ctx, by := r.Context(), h.cfg.Author(r)
	edit, err := in.edit(by)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	done, err := h.cfg.People.EditAccess(ctx, edit)
	h.cfg.Trail.Record(ctx, by, "people.change_access", in.params(), err)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	v, err := h.view(ctx)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := Changed{Changed: len(done.Before), Users: []User{}}
	for _, a := range done.Before {
		if u, here := h.whoHas(v, a.Email); here {
			out.Users = append(out.Users, u)
		}
	}
	if out.Changed > 0 {
		out.Undo = h.cfg.Trail.Undo(ctx, undo.Step{Kind: undoAccess, Subject: done.Before[0].Email, By: by, Before: done})
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func (c Change) params() map[string]any {
	out := map[string]any{fieldPeople: c.People}
	for name, list := range map[string][]string{
		"add_personas": c.AddPersonas, "remove_personas": c.RemovePersonas, "add_roles": c.AddRoles, "remove_roles": c.RemoveRoles,
	} {
		if len(list) > 0 {
			out[name] = list
		}
	}
	if c.NoAccess != nil {
		out["no_access"] = *c.NoAccess
	}
	return out
}

func (h *handler) restoreAccess(ctx context.Context, by, _ string, raw json.RawMessage) error {
	var done people.Edited
	if err := json.Unmarshal(raw, &done); err != nil {
		return fmt.Errorf("reading the access people had: %w", err)
	}
	emails := make([]string, 0, len(done.Before))
	for _, a := range done.Before {
		emails = append(emails, a.Email)
	}
	err := h.cfg.People.UndoAccess(ctx, done)
	h.cfg.Trail.Record(ctx, by, "people.change_access", map[string]any{fieldPeople: emails, "undone": true}, err)
	if _, stale := errors.AsType[*basedon.StaleError](err); stale {
		return undo.ErrChanged
	}
	return err
}

func difference(before, after []string) Lists {
	return Lists{Gains: minus(after, before), Loses: minus(before, after)}
}

func minus(a, b []string) []string {
	return slices.DeleteFunc(orEmpty(slices.Clone(a)), func(s string) bool { return slices.Contains(b, s) })
}

// check handles POST /api/v1/admin/people/access/check.
//
// @Summary      What a change of access would do
// @Description  For whom a change changes something, for whom it does not count yet, and whether it is refused; for one user also what they could use more and less, by the rules a sign-in and a call are decided by. The body is that of the change. It changes nothing.
// @Tags         People
// @Accept       json
// @Produce      json
// @Param        body  body  Change  true  "The change"
// @Success      200  {object}  Check
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/people/access/check [post]
func (h *handler) check(w http.ResponseWriter, r *http.Request) {
	var in Change
	if !decode(w, r, &in) {
		return
	}
	out, err := h.checked(r.Context(), in, h.cfg.Author(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func (h *handler) checked(ctx context.Context, in Change, by string) (Check, error) {
	edit, err := in.edit(by)
	if err != nil {
		return Check{}, err
	}
	next, change, err := h.cfg.People.DraftEdit(ctx, edit)
	if err != nil {
		return Check{}, err
	}
	v, err := h.view(ctx)
	if err != nil {
		return Check{}, err
	}
	out := Check{}
	chosen := h.chosen(v, in.People)
	if len(chosen) == 0 {
		return Check{}, people.ErrNoPerson
	}
	for _, e := range chosen {
		out.count(v.draft, next, e)
	}
	var refused *people.RefusalError
	switch err := h.cfg.People.CheckAdmin(ctx, change); {
	case errors.As(err, &refused):
		out.Refused = refused.Message
	case err != nil:
		return Check{}, err
	}
	if len(chosen) == 1 {
		out.Effect, err = h.effect(ctx, v.draft, next, chosen[0].Person(), in)
	}
	return out, err
}

func (h *handler) chosen(v *view, emails []string) []people.Entry {
	records := map[string]bool{}
	for _, email := range emails {
		records[h.cfg.People.Resolver.RecordOf(email)] = true
	}
	out := []people.Entry{}
	for _, e := range v.people {
		if records[e.Email] {
			out = append(out, e)
		}
	}
	return out
}

func (c *Check) count(now, next people.Draft, e people.Entry) {
	person := e.Person()
	if !sameSet(now.Assigned(e.Email), next.Assigned(e.Email)) || !sameSet(now.AddedRoles(e.Email), next.AddedRoles(e.Email)) ||
		now.NoAccess(e.Email) != next.NoAccess(e.Email) {
		c.Changes++
	}
	if slices.ContainsFunc(next.Clear(e.Email).Holds(person), func(p *persona.Persona) bool { return p.External }) {
		c.External++
	}
	if next.NoAccess(e.Email) {
		c.NoAccess++
	}
	if person.Unverified {
		c.NotConfirmed++
	}
	if person.NotYet {
		c.NotSignedIn++
	}
	if gives(next, person) && !gives(now, person) {
		c.MakesAdministrators++
	}
}

// gives reports whether somebody would administer once they have signed in.
func gives(d people.Draft, person people.Person) bool {
	person.NotYet = false
	return d.Administers(person)
}

func sameSet(a, b []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}

func (h *handler) effect(ctx context.Context, now, next people.Draft, person people.Person, in Change) (*Effect, error) {
	inv := h.cfg.Inventory(ctx)
	now, person.Unverified = now.Clear(person.Email), false
	if in.NoAccess == nil {
		next = next.Clear(person.Email)
	}
	before, after := h.usable(ctx, now, person, inv), h.usable(ctx, next, person, inv)
	out := &Effect{
		Before: held(now, person), After: held(next, person), Roles: []RoleEffect{},
		Tools:       difference(names(before.Tools), names(after.Tools)),
		Connections: difference(names(before.Connections), names(after.Connections)),
		Portal:      difference(names(before.Portal), names(after.Portal)),
	}
	for _, role := range append(slices.Clone(in.AddRoles), in.RemoveRoles...) {
		shared, err := h.cfg.RoleAutomations(ctx, strings.TrimSpace(role))
		if err != nil {
			return nil, err
		}
		e := roleEffect(next, person, strings.TrimSpace(role))
		e.Automations = shared
		out.Roles = append(out.Roles, e)
	}
	return out, nil
}

// roleEffect is what a role gives one user: nothing, when another persona of
// theirs comes first.
func roleEffect(d people.Draft, person people.Person, role string) RoleEffect {
	person.Unverified = false
	out := RoleEffect{Role: role, Gives: []Ref{}, Automations: []string{}}
	has := d.Holds(person)
	theirs := false
	for _, p := range d.Registry().HeldForRolesIf([]string{role}, persona.CombineAll) {
		out.Gives = append(out.Gives, refOf(p))
		theirs = theirs || slices.ContainsFunc(has, func(o *persona.Persona) bool { return o.Name == p.Name })
	}
	if len(out.Gives) > 0 && !theirs && len(has) > 0 {
		out.First = new(refOf(has[0]))
	}
	return out
}
