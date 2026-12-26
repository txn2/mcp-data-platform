package personaapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/admin/personaaccess"
	"github.com/txn2/mcp-data-platform/internal/admin/personarules"
	"github.com/txn2/mcp-data-platform/internal/admin/personasave"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/configlog"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform/personastore"
)

// Limits of what a persona holds. A longer text or list that is stored
// already stays, and can be saved as it is.
const (
	maxDisplayName = 100
	maxName        = 60
	maxDescription = 500
	maxTextBytes   = 32 << 10
	maxRules       = 500
	maxPattern     = 200
	maxPaths       = 50
	maxRoles       = 200
	maxPeople      = 200
)

const (
	noAdministrator      = "At least one administrator is required. Keep a role that someone has, or add a person manually first."
	noAdministratorOther = "At least one administrator is required. This persona has a higher priority and shares the roles of the administrators. Remove a role or change the order."
	noAdministratorOrder = "At least one administrator is required. Choose another position, or add an administrator manually first."
)

// Parts are the parts of a persona to change. What is left out stays.
type Parts struct {
	About        *About                  `json:"about,omitempty"`
	Roles        *[]string               `json:"roles,omitempty"`
	Order        *Order                  `json:"order,omitempty"`
	Description  *OwnText                `json:"description,omitempty"`
	Instructions *OwnText                `json:"instructions,omitempty"`
	Rules        *Rules                  `json:"rules,omitempty"`
	APIRoutes    *[]persona.APIRouteRule `json:"api_routes,omitempty"`
	Portal       *Portal                 `json:"portal,omitempty"`
}

// on is the persona with the parts changed.
func (in Parts) on(old *persona.Persona, adminPersona string) (*persona.Persona, error) {
	p := *old
	for _, part := range []func(p *persona.Persona, adminPersona string) error{in.about, in.roles, in.texts, in.rules, in.apiRoutes, in.portal} {
		if err := part(&p, adminPersona); err != nil {
			return nil, err
		}
	}
	return &p, nil
}

func (in Parts) about(p *persona.Persona, adminPersona string) error {
	if in.About == nil {
		return nil
	}
	name, text := strings.TrimSpace(in.About.DisplayName), strings.TrimSpace(in.About.Description)
	if err := checkAbout(p, name, text); err != nil {
		return err
	}
	switch {
	case forLabels[in.About.For] == "":
		return invalid("Choose who the persona is for.")
	case p.Name == adminPersona && in.About.For != ForInternal:
		return invalid("The administrator persona is always for internal people.")
	}
	p.DisplayName, p.Description = name, text
	p.External, p.ServiceAccount = in.About.For == ForExternal, in.About.For == ForProgram
	if !p.External && p.Portal != nil && p.Portal.Uploads != nil {
		portal := *p.Portal
		portal.Uploads = nil
		p.Portal = &portal
	}
	return nil
}

func checkAbout(p *persona.Persona, name, text string) error {
	switch {
	case name == "":
		return invalid("Enter a name.")
	case name != p.DisplayName && utf8.RuneCountInString(name) > maxDisplayName:
		return invalid(fmt.Sprintf("The name has more than %d characters.", maxDisplayName))
	case text != p.Description && utf8.RuneCountInString(text) > maxDescription:
		return invalid(fmt.Sprintf("The description has more than %d characters.", maxDescription))
	}
	return nil
}

var roleShape = regexp.MustCompile(`^[\w.:-]{1,128}$`)

func (in Parts) roles(p *persona.Persona, _ string) error {
	if in.Roles == nil {
		return nil
	}
	out := []string{}
	for _, role := range *in.Roles {
		role = strings.TrimSpace(role)
		if !slices.Contains(p.Roles, role) && (!roleShape.MatchString(role) || persona.IsAssignedRole(role)) {
			return invalid("Roles can contain up to 128 letters, numbers and the characters . _ - :")
		}
		if !slices.Contains(out, role) {
			out = append(out, role)
		}
	}
	if len(out) > max(maxRoles, len(p.Roles)) {
		return invalid(fmt.Sprintf("Choose at most %d roles.", maxRoles))
	}
	p.Roles = out
	return nil
}

func (in Parts) texts(p *persona.Persona, _ string) error {
	c := &p.Context
	if err := in.Description.on("The description", &c.DescriptionPrefix, &c.DescriptionOverride); err != nil {
		return err
	}
	return in.Instructions.on("The text", &c.AgentInstructionsSuffix, &c.AgentInstructionsOverride)
}

func (t *OwnText) on(field string, add, replace *string) error {
	if t == nil {
		return nil
	}
	text := strings.TrimSpace(t.Text)
	switch {
	case t.Mode != ModeAdd && t.Mode != ModeReplace:
		return invalid("Choose how the text is used.")
	case text != *add && text != *replace && len(text) > maxTextBytes:
		return invalid(fmt.Sprintf("%s is larger than %d KB. Move long texts to a Knowledge page and add a link here.", field, maxTextBytes>>10))
	}
	*add, *replace = text, ""
	if t.Mode == ModeReplace {
		*add, *replace = "", text
	}
	return nil
}

func (in Parts) rules(p *persona.Persona, _ string) error {
	if in.Rules == nil {
		return nil
	}
	for _, list := range []struct {
		now []string
		old *[]string
	}{
		{in.Rules.AllowTools, &p.Tools.Allow},
		{in.Rules.DenyTools, &p.Tools.Deny},
		{in.Rules.AllowConnections, &p.Connections.Allow},
		{in.Rules.DenyConnections, &p.Connections.Deny},
	} {
		patterns, err := checkPatterns(list.now, *list.old)
		if err != nil {
			return err
		}
		*list.old = patterns
	}
	return nil
}

func checkPatterns(now, old []string) ([]string, error) {
	out := []string{}
	for _, pattern := range now {
		pattern = strings.TrimSpace(pattern)
		if slices.Contains(out, pattern) {
			continue
		}
		if !slices.Contains(old, pattern) {
			if err := checkPattern(pattern); err != nil {
				return nil, err
			}
		}
		out = append(out, pattern)
	}
	if len(out) > max(maxRules, len(old)) {
		return nil, invalid(fmt.Sprintf("A persona can have up to %d rules. Use a pattern instead of single names.", maxRules))
	}
	return out, nil
}

func checkPattern(pattern string) error {
	switch {
	case pattern == "":
		return invalid("Enter a pattern.")
	case utf8.RuneCountInString(pattern) > maxPattern:
		return invalid(fmt.Sprintf("A pattern can have up to %d characters.", maxPattern))
	case strings.ContainsAny(pattern, " \t\r\n,"):
		return invalid("Patterns cannot contain spaces or commas. Add each pattern separately.")
	case !persona.ValidPattern(pattern):
		return invalid(fmt.Sprintf("%q is not a valid pattern: a closing ] is missing.", pattern))
	}
	return nil
}

func (in Parts) apiRoutes(p *persona.Persona, _ string) error {
	if in.APIRoutes == nil {
		return nil
	}
	rules := personarules.Normalize(*in.APIRoutes)
	if len(rules) > max(maxRules, len(p.APIRoutes)) {
		return invalid(fmt.Sprintf("A persona can have up to %d rules.", maxRules))
	}
	for _, rule := range rules {
		if len(rule.Paths) > maxPaths && !slices.ContainsFunc(p.APIRoutes, func(old persona.APIRouteRule) bool { return slices.Equal(old.Paths, rule.Paths) }) {
			return invalid(fmt.Sprintf("A rule can have up to %d paths.", maxPaths))
		}
	}
	p.APIRoutes = rules
	return nil
}

func (in Parts) portal(p *persona.Persona, _ string) error {
	if in.Portal == nil {
		return nil
	}
	portal := in.Portal.Portal
	portal.External = false
	if !p.External {
		portal.Uploads = nil
	}
	p.Portal, p.AllowSharing, p.MessagePeople = &portal, &in.Portal.Sharing, in.Portal.Messages
	return nil
}

// plan is a change of one persona, and of those the server numbers anew to
// make place for it, in the order they are saved.
type plan struct {
	items   []personasave.Item
	refused string
}

func (pl plan) change() people.Change {
	return people.Change{Refusal: pl.refused, Personas: func(reg *persona.Registry) {
		for _, it := range pl.items {
			_ = reg.Register(it.Persona)
		}
	}}
}

func (h *handler) plan(v *view, name string, in Parts) (plan, error) {
	old, ok := v.find(name)
	if !ok {
		return plan{}, errNotThere
	}
	p, err := in.on(old, h.cfg.AdminPersona)
	if err != nil {
		return plan{}, err
	}
	pl := plan{refused: noAdministrator}
	if name != h.cfg.AdminPersona {
		pl.refused = noAdministratorOther
	}
	if in.Order != nil {
		pl.refused = noAdministratorOrder
		others, priority, err := placed(v.personas, old, in.Order.After)
		if err != nil {
			return plan{}, err
		}
		p.Priority = priority
		for _, o := range others {
			pl.items = append(pl.items, personasave.Item{Persona: o})
		}
	}
	pl.items = append(pl.items, personasave.Item{Persona: p})
	if err := personarules.Validate(p, h.cfg.AdminPersona); err != nil {
		return plan{}, &personasave.InvalidError{Err: err}
	}
	return pl, nil
}

// step is how far apart the server numbers personas, so that another fits
// between two without changing them.
const step = 10

// placed is the priority that puts p after another persona, and the others
// whose own must rise to make place, the first of the order first.
func placed(order []*persona.Persona, p *persona.Persona, after string) (raised []*persona.Persona, priority int, err error) {
	rest := slices.DeleteFunc(slices.Clone(order), func(o *persona.Persona) bool { return o.Name == p.Name })
	i := 0
	if after != "" {
		if i = slices.IndexFunc(rest, func(o *persona.Persona) bool { return o.Name == after }) + 1; i == 0 {
			return nil, 0, invalid("Choose a persona.")
		}
	}
	switch {
	case len(rest) == 0:
		return nil, p.Priority, nil
	case i == len(rest):
		return nil, max(rest[i-1].Priority-step, math.MinInt32), nil
	}
	below := rest[i].Priority
	if i == 0 && below <= math.MaxInt32-step {
		return nil, below + step, nil
	}
	if i > 0 && rest[i-1].Priority-below > 1 {
		return nil, below + (rest[i-1].Priority-below)/2, nil
	}
	if below > math.MaxInt32-step*(i+1) {
		return nil, 0, invalid("The priority numbers of the following personas are too high. Lower the priority of the next persona first.")
	}
	return raise(rest[:i], below+step), below + step, nil
}

// raise numbers anew those just before a place that are not above last.
func raise(before []*persona.Persona, last int) (raised []*persona.Persona) {
	for _, p := range slices.Backward(before) {
		if p.Priority > last {
			break
		}
		o := *p
		last += step
		o.Priority = last
		raised = append(raised, &o)
	}
	slices.Reverse(raised)
	return raised
}

func difference(before, after []string) Lists {
	return Lists{Gains: minus(after, before), Loses: minus(before, after)}
}

// check handles POST /api/v1/admin/personas/{name}/check.
//
// @Summary      What a change of a persona would do
// @Description  Who would get and lose the persona, who could still administer, and what its people could use, worked out by the rules a sign-in and a call are decided by. The body is that of the change. It changes nothing.
// @Tags         Personas
// @Accept       json
// @Produce      json
// @Param        name  path  string  true  "The persona"
// @Param        body  body  Parts   true  "The parts to change"
// @Success      200  {object}  Effect
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/personas/{name}/check [post]
func (h *handler) check(w http.ResponseWriter, r *http.Request) {
	var in Parts
	if !decode(w, r, &in) {
		return
	}
	out, err := h.effect(r.Context(), r.PathValue(pathName), in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func (h *handler) effect(ctx context.Context, name string, in Parts) (Effect, error) {
	v, err := h.view(ctx)
	if err != nil {
		return Effect{}, err
	}
	pl, err := h.plan(v, name, in)
	if err != nil {
		return Effect{}, err
	}
	old, _ := v.find(name)
	p := pl.items[len(pl.items)-1].Persona
	next := &view{people: v.people, inv: v.inv, draft: v.draft.With(h.cfg.AdminPersona, pl.change().Personas)}
	next.held = v.heldIn(next.draft)
	next.personas = next.draft.Registry().All()
	persona.SortByPriority(next.personas)
	out := Effect{Renumbered: []Ref{}, FromFile: []Ref{}, Use: personaaccess.UseOf(p, v.inv), Moved: h.moved(v, next.held, name)}
	for _, e := range v.people {
		person := e.Person()
		out.count(slices.Contains(next.held[e.Email], name), slices.Contains(v.draft.Assigned(e.Email), name))
		if v.draft.Administers(person) {
			out.AdministratorsNow++
		}
		if next.draft.Administers(person) {
			out.AdministratorsAfter++
		}
	}
	was, will := h.row(v, old), h.row(next, p)
	out.GivenBy = next.givenBy(p, p.Roles)
	out.Tools, out.Connections = difference(was.tools, will.tools), difference(was.connections, will.connections)
	out.BeforeAdministrator = h.newlyFirst(v, next)
	for _, it := range pl.items[:len(pl.items)-1] {
		out.Renumbered = append(out.Renumbered, refOf(it.Persona))
		if it.Persona.Source == personasave.SourceFile {
			out.FromFile = append(out.FromFile, refOf(it.Persona))
		}
	}
	out.Refused, err = h.refusedFor(ctx, pl.change())
	return out, err
}

func (e *Effect) count(will, byHand bool) {
	if will {
		e.People++
		if byHand {
			e.ByHand++
		}
	}
}

// refusedFor is what is said of a change that would leave nobody who can
// administer, empty for one that can be made.
func (h *handler) refusedFor(ctx context.Context, c people.Change) (string, error) {
	err := h.cfg.People.CheckAdmin(ctx, c)
	if refused, ok := errors.AsType[*people.RefusalError](err); ok {
		return refused.Message, nil
	}
	return "", err
}

func (h *handler) newlyFirst(now, next *view) []Ref {
	out := []Ref{}
	before := h.beforeAdmin(now)
	for _, p := range h.beforeAdmin(next) {
		if !slices.ContainsFunc(before, func(o *persona.Persona) bool { return o.Name == p.Name }) {
			out = append(out, refOf(p))
		}
	}
	return out
}

func (h *handler) beforeAdmin(v *view) []*persona.Persona {
	return v.personas[:max(0, slices.IndexFunc(v.personas, func(p *persona.Persona) bool { return p.Name == h.cfg.AdminPersona }))]
}

// Changed is a changed persona and how to take the change back.
type Changed struct {
	Page
	Undo *undo.Ticket `json:"undo,omitempty"`
}

// change handles PATCH /api/v1/admin/personas/{name}.
//
// @Summary      Change parts of a persona
// @Description  Changes only the parts sent: what it is, its roles, its place in the order, its texts, its tool and connection rules, its API rules, or its portal settings. It counts from each person's next request. Send the persona's version in If-Match. A change that would leave nobody who can administer is refused. The answer says how to take the change back.
// @Tags         Personas
// @Accept       json
// @Produce      json
// @Param        name  path  string  true  "The persona"
// @Param        body  body  Parts   true  "The parts to change"
// @Success      200  {object}  Changed
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Conflict
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/personas/{name} [patch]
func (h *handler) change(w http.ResponseWriter, r *http.Request) {
	var in Parts
	if !decode(w, r, &in) {
		return
	}
	ctx, name := r.Context(), r.PathValue(pathName)
	ticket, err := h.save(ctx, name, in, h.cfg.Author(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	page, err := h.pageOf(ctx, name, listquery.Request{})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, Changed{Page: page, Undo: ticket})
}

// kept is one persona before a change.
type kept struct {
	Name string `json:"name"`
	// Was is nil for one that only the configuration file had.
	Was *personastore.Definition `json:"was,omitempty"`
	// After is the version the change made: a later one is not undone.
	After string `json:"after"`
}

func (h *handler) save(ctx context.Context, name string, in Parts, by string) (*undo.Ticket, error) {
	v, err := h.view(ctx)
	if err != nil {
		return nil, err
	}
	// Before any of several is saved.
	now := v.versions[name]
	if err := basedon.Check(ctx, v.version(name), now.ChangedBy, now.ChangedAt); err != nil {
		return nil, err
	}
	pl, err := h.plan(v, name, in)
	if err != nil {
		return nil, err
	}
	version, checked := basedon.Version(ctx)
	steps := make([]kept, 0, len(pl.items))
	for i := range pl.items {
		it := &pl.items[i]
		// A persona nobody sent a version of is saved over the one read here.
		it.Version = v.version(it.Persona.Name)
		if it.Persona.Name == name && checked {
			it.Version = version
		}
		old, _ := v.find(it.Persona.Name)
		k := kept{Name: old.Name}
		if old.Source != personasave.SourceFile {
			k.Was = new(personastore.DefinitionFromPersona(old, by))
		}
		steps = append(steps, k)
	}
	if err := h.cfg.Saver.Apply(ctx, by, pl.refused, pl.items...); err != nil {
		return nil, fmt.Errorf("saving the persona: %w", err)
	}
	return h.offerUndo(ctx, name, by, steps, pl.items), nil
}

// offerUndo keeps how to take a change back. The change stands without it.
func (h *handler) offerUndo(ctx context.Context, name, by string, steps []kept, items []personasave.Item) *undo.Ticket {
	for i := range steps {
		after, err := h.versionOf(ctx, items[i].Persona, by)
		if err != nil {
			slog.WarnContext(ctx, "a change of a persona cannot be offered to be undone", "error", logsan.SanitizeForLog(err.Error()))
			return nil
		}
		steps[i].After = after
	}
	return h.cfg.Trail.Undo(ctx, undo.Step{Kind: undoKind, Subject: name, By: by, Before: steps})
}

func (v *view) version(name string) string {
	if l, ok := v.versions[name]; ok {
		return l.Version
	}
	return configlog.NeverChanged
}

var errChangedAgain = errors.New("the persona was changed again")

// versionOf is the version a save of p made. The version is read before the
// persona, so one that somebody else made a moment later is not taken for it.
func (h *handler) versionOf(ctx context.Context, p *persona.Persona, by string) (string, error) {
	latest, err := h.cfg.Versions(ctx, p.Name)
	if err != nil {
		return "", err
	}
	now, ok := h.cfg.Saver.Load(ctx, p.Name)
	if len(latest) == 0 || !ok || !same(now, p, by) {
		return "", errChangedAgain
	}
	return latest[0].Version, nil
}

func same(a, b *persona.Persona, by string) bool {
	x, errX := json.Marshal(personastore.DefinitionFromPersona(a, by))
	y, errY := json.Marshal(personastore.DefinitionFromPersona(b, by))
	return errX == nil && errY == nil && bytes.Equal(x, y)
}

// restore takes a change of a persona back, with what the server numbered
// anew for it.
func (h *handler) restore(ctx context.Context, by, _ string, raw json.RawMessage) error {
	var steps []kept
	if err := json.Unmarshal(raw, &steps); err != nil {
		return fmt.Errorf("reading what a persona was: %w", err)
	}
	items := make([]personasave.Item, 0, len(steps))
	for _, k := range slices.Backward(steps) {
		it := personasave.Item{Version: k.After}
		if k.Was != nil {
			it.Persona = k.Was.ToPersona()
		} else if it.Persona, it.ToFile = h.cfg.Saver.FromFile(k.Name), true; it.Persona == nil {
			return undo.ErrChanged
		}
		items = append(items, it)
	}
	err := h.cfg.Saver.Apply(ctx, by, noAdministrator, items...)
	var stale *basedon.StaleError
	if errors.As(err, &stale) || errors.Is(err, personastore.ErrNotFound) {
		return undo.ErrChanged
	}
	if err != nil {
		return fmt.Errorf("taking the change of a persona back: %w", err)
	}
	return nil
}

var nameShape = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// ownPaths are the names of pages beside those of the personas.
var ownPaths = []string{"list", "roles", "compare", "new", "name-available", "effective-access"}

const nameTaken = "A persona with this name already exists."

func checkName(v *view, name string) error {
	switch _, taken := v.find(name); {
	case name == "":
		return invalid("Enter an ID.")
	case utf8.RuneCountInString(name) > maxName:
		return invalid(fmt.Sprintf("The ID has more than %d characters.", maxName))
	case !nameShape.MatchString(name):
		return invalid("Use only lowercase letters, numbers and hyphens. The ID must start with a letter or a number.")
	case slices.Contains(ownPaths, name):
		return invalid("This ID is reserved. Enter another ID.")
	case taken:
		return &refusal{status: http.StatusConflict, msg: nameTaken}
	}
	return nil
}

// create handles POST /api/v1/admin/personas/new.
//
// @Summary      Create a persona, from another one if wanted
// @Description  Creates a persona without rules, or with the rules, texts and portal settings of another one. The roles of the other one are not taken over. A persona that was deleted leaves the people it was given to by hand and what names it: the answer counts them in people and references, as name-available does before.
// @Tags         Personas
// @Accept       json
// @Produce      json
// @Param        body  body  New  true  "The persona"
// @Success      201  {object}  Page
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/personas/new [post]
func (h *handler) create(w http.ResponseWriter, r *http.Request) {
	var in New
	if !decode(w, r, &in) {
		return
	}
	ctx := r.Context()
	v, err := h.view(ctx)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	p, err := h.newPersona(v, in)
	if err == nil {
		err = h.cfg.Saver.Apply(ctx, h.cfg.Author(r), noAdministratorOther, personasave.Item{Persona: p, Version: v.version(p.Name)})
	}
	if _, stale := errors.AsType[*basedon.StaleError](err); stale {
		err = &refusal{status: http.StatusConflict, msg: "A persona with this name was just added. Enter another name."}
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Location", route+"/"+url.PathEscape(p.Name))
	h.answerPage(w, r, http.StatusCreated, p.Name, listquery.Request{})
}

func (h *handler) newPersona(v *view, in New) (*persona.Persona, error) {
	if err := checkName(v, in.Name); err != nil {
		return nil, err
	}
	base := &persona.Persona{Name: in.Name, Portal: new(freshPortal(in.For)), AllowSharing: new(in.For == ForInternal)}
	if in.From != "" {
		from, ok := v.find(in.From)
		switch {
		case !ok:
			return nil, invalid("The persona to copy from no longer exists.")
		case from.External || in.For == ForExternal:
			return nil, invalid("Rules cannot be copied to or from a persona for external people.")
		}
		draft := personaaccess.DraftOf(from, v.inv)
		base = draft.Persona()
		base.Name, base.Roles, base.Priority = in.Name, nil, 0
	}
	return Parts{About: &About{DisplayName: in.DisplayName, Description: in.Description, For: in.For}, Roles: &in.Roles}.on(base, h.cfg.AdminPersona)
}

// freshPortal is what the people of a new persona can do in the portal until
// somebody chooses.
func freshPortal(forWhom string) persona.PortalAccess {
	on, off := new(true), new(false)
	if forWhom == ForExternal {
		return persona.PortalAccess{
			Assets: persona.PortalShared, Resources: persona.PortalShared, Knowledge: persona.PortalNone, Catalog: persona.PortalNone,
			APIs: persona.PortalNone, ScratchTables: persona.PortalNone, ExternalFiles: persona.PortalNone,
			Feedback: on, Prompts: off, Automations: off, Sites: off, Search: off, Memory: off, Download: on, History: off, VerifyAssets: off,
		}
	}
	return persona.PortalAccess{
		Assets: persona.PortalOwn, Resources: persona.PortalPersonaFolders, Knowledge: persona.PortalRead, Catalog: persona.PortalRead,
		APIs: persona.PortalBrowse, ScratchTables: persona.PortalRegister, ExternalFiles: persona.PortalNone,
		Feedback: on, Prompts: on, Automations: on, Sites: on, Search: on, Memory: on, Download: on, History: off, VerifyAssets: off,
	}
}

// nameAvailable handles GET /api/v1/admin/personas/name-available.
//
// @Summary      Whether a persona can have a short name
// @Description  Says whether the name is free, and why not. references are what a deleted persona of that name left behind: a new one has these people, shares, automations and secrets from its first moment, so show it before creating.
// @Tags         Personas
// @Produce      json
// @Param        name  query  string  true  "The short name"
// @Success      200  {object}  Available
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/personas/name-available [get]
func (h *handler) nameAvailable(w http.ResponseWriter, r *http.Request) {
	v, err := h.view(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := Available{Available: true}
	if err := checkName(v, r.URL.Query().Get(pathName)); err != nil {
		out = Available{Reason: err.Error()}
	} else if refs, err := h.cfg.Report.LeftFor(r.Context(), r.URL.Query().Get(pathName)); err != nil {
		h.fail(w, r, err)
		return
	} else if !refs.Empty() {
		out.References = &refs
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// PeopleChanged is how many people a change was made for, and how to take it
// back.
type PeopleChanged struct {
	Changed int `json:"changed" example:"3"`
	// Members are those of the changed who are in the list now, as it shows
	// them, and Versions what a next change of each goes with in If-Match.
	Members  []Member          `json:"members"`
	Versions map[string]string `json:"versions"`
	Undo     *undo.Ticket      `json:"undo,omitempty"`
}

// addMembers handles POST /api/v1/admin/personas/{name}/members.
//
// @Summary      Add people to a persona by hand
// @Description  Gives the persona to up to 200 people, added to those they have. Someone who was added already is left alone. A persona for external people is refused: only a role gives it.
// @Tags         Personas
// @Accept       json
// @Produce      json
// @Param        name  path  string       true  "The persona"
// @Param        body  body  PeopleInput  true  "The people"
// @Success      200  {object}  PeopleChanged
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/personas/{name}/members [post]
func (h *handler) addMembers(w http.ResponseWriter, r *http.Request) {
	var in PeopleInput
	if !decode(w, r, &in) {
		return
	}
	switch {
	case len(in.People) == 0:
		h.fail(w, r, invalid("Choose at least one person."))
		return
	case len(in.People) > maxPeople:
		h.fail(w, r, invalid(fmt.Sprintf("Add up to %d people at once.", maxPeople)))
		return
	}
	h.edit(w, r, people.Edit{People: in.People, Add: []string{r.PathValue(pathName)}})
}

// removeMember handles DELETE /api/v1/admin/personas/{name}/members/{email}.
//
// @Summary      Remove a person who was added by hand
// @Description  Takes the persona from someone it was given to by hand. They keep it when a role gives it too. The last administrator is not removed.
// @Tags         Personas
// @Produce      json
// @Param        name   path  string  true  "The persona"
// @Param        email  path  string  true  "The person"
// @Success      200  {object}  PeopleChanged
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/personas/{name}/members/{email} [delete]
func (h *handler) removeMember(w http.ResponseWriter, r *http.Request) {
	h.edit(w, r, people.Edit{People: []string{r.PathValue(pathEmail)}, Remove: []string{r.PathValue(pathName)}})
}

func (h *handler) edit(w http.ResponseWriter, r *http.Request, e people.Edit) {
	e.By = h.cfg.Author(r)
	done, err := h.cfg.People.EditAccess(r.Context(), e)
	h.cfg.Trail.Record(r.Context(), e.By, "personas.edit_people", map[string]any{fieldPeople: e.People, "add": e.Add, "remove": e.Remove}, err)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := PeopleChanged{Changed: len(done.Before), Members: []Member{}, Versions: done.After}
	if out.Changed > 0 {
		_, now, err := h.membersOf(r.Context(), r.PathValue(pathName))
		if err != nil {
			h.fail(w, r, err)
			return
		}
		out.Members = slices.DeleteFunc(now, func(m Member) bool {
			_, changed := done.After[h.cfg.People.Resolver.RecordOf(m.Email)]
			return !changed
		})
		out.Undo = h.cfg.Trail.Undo(r.Context(), undo.Step{Kind: undoPeople, Subject: r.PathValue(pathName), By: e.By, Before: done})
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func (h *handler) restorePeople(ctx context.Context, by, subject string, raw json.RawMessage) error {
	var done people.Edited
	if err := json.Unmarshal(raw, &done); err != nil {
		return fmt.Errorf("reading the access people had: %w", err)
	}
	err := h.cfg.People.UndoAccess(ctx, done)
	h.cfg.Trail.Record(ctx, by, "personas.edit_people", map[string]any{pathName: subject, "undone": true}, err)
	if _, stale := errors.AsType[*basedon.StaleError](err); stale {
		return undo.ErrChanged
	}
	return err
}
