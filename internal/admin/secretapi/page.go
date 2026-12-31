package secretapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/admin/connlistapi"
	"github.com/txn2/mcp-data-platform/internal/admin/secretneeds"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/botcheck"
	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/connserved"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/nojit"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/internal/secretref"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

const undoKind = "secret"

// What the platform does with a secret at a place it may be sent to.
const (
	StatusSignsIn     = "signs_in"
	StatusWaits       = "waits"
	StatusRefused     = "refused"
	StatusCannot      = "cannot_use"
	StatusAutomations = "automations_send"
	StatusInUse       = "in_use"
)

// Destination is one place a secret may be sent to.
type Destination struct {
	Name string `json:"name" example:"shop"`
	// Use is a use of the platform itself, with Label in place of a name.
	Use   bool   `json:"use,omitempty"`
	Label string `json:"label" example:"shop"`
	// Exists is false when no connection has the name yet.
	Exists  bool   `json:"exists"`
	Kind    string `json:"kind,omitempty" example:"api"`
	Address string `json:"address,omitempty" example:"shop.example.com/api"`
	Href    string `json:"href,omitempty" example:"/portal/admin/connections/api/shop"`
	// Status is empty when nothing there uses it.
	Status string `json:"status,omitempty" enums:"signs_in,waits,refused,cannot_use,automations_send,in_use"`
}

// Details is one secret as its page shows it. It never has the value.
type Details struct {
	Row
	Uses   []secretneeds.Use `json:"uses"`
	SentTo []Destination     `json:"sent_to"`
	// PersonaNames are what the personas it is limited to are called.
	PersonaNames []string `json:"persona_names"`
	// Unlimited is true when it cannot be limited to some personas.
	Unlimited bool `json:"cannot_be_limited"`
	// Calls are those of the last 7 days that used it. The ones that name it
	// are in the events with f.secret; CallsOn are the connections that hold
	// it, all of whose calls use it.
	Calls    int             `json:"calls_7d" example:"640"`
	CallsOn  []string        `json:"calls_on"`
	CanStore bool            `json:"can_store"`
	Place    listquery.Place `json:"place"`
	Undo     *undo.Ticket    `json:"undo,omitempty"`
}

// details handles GET /api/v1/admin/secrets/{name}/details.
//
// @Summary      Get a secret as its page shows it
// @Description  One secret an administrator saved: where it may be sent and what happens there, who may use it, everything that uses it and why some of it cannot, when its value was entered and runs out, and how much it was used. With the list's own q, f.* and sort, place says where it stands in that list. The version goes with a change in If-Match. The value is never returned.
// @Tags         Secrets
// @Produce      json
// @Param        name  path   string  true   "Secret name"
// @Param        q     query  string  false  "The list's search, for place"
// @Param        sort  query  string  false  "The list's order, for place"
// @Success      200  {object}  Details
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/secrets/{name}/details [get]
func (h *handler) details(w http.ResponseWriter, r *http.Request) {
	q, ok := h.ask(w, r)
	if !ok {
		return
	}
	name := r.PathValue(pathName)
	out, err := h.detailsOf(r.Context(), q.all, name)
	if err != nil {
		h.failed(w, r, err)
		return
	}
	out.Place = q.list.Place(q.all, q.req, func(s Row) string { return s.Name }, name)
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func (h *handler) detailsOf(ctx context.Context, all []Row, name string) (Details, error) {
	i := slices.IndexFunc(all, func(r Row) bool { return r.Name == name && r.Application == "" && r.State != StateNotStored })
	if i < 0 {
		return Details{}, secretstore.ErrNotFound
	}
	p := h.cfg.Pages
	out := Details{
		Row: all[i], Uses: all[i].uses, SentTo: []Destination{}, PersonaNames: []string{}, CallsOn: []string{},
		CanStore: p.Store.CanSeal(), Unlimited: slices.Contains(all[i].AllowConnections, botcheck.SecretUse),
	}
	if out.Uses == nil {
		out.Uses = []secretneeds.Use{}
	}
	for _, persona := range out.AllowPersonas {
		out.PersonaNames = append(out.PersonaNames, h.personaName(persona))
	}
	for _, u := range out.uses {
		if u.Holds() {
			out.CallsOn = append(out.CallsOn, u.Name)
		}
	}
	conns, err := p.Connections(ctx)
	if err != nil {
		return Details{}, fmt.Errorf("reading the connections: %w", err)
	}
	for _, c := range out.AllowConnections {
		out.SentTo = append(out.SentTo, destination(c, conns, &out.Row))
	}
	out.Calls, err = p.calls(ctx, name, out.CallsOn)
	return out, err
}

// calls counts the calls of a week that sent the secret, or went to a
// connection that holds it.
func (p *Pages) calls(ctx context.Context, name string, holding []string) (n int, err error) {
	if err := nojit.Row(ctx, p.DB, []any{&n}, `SELECT count(*) FROM audit_logs
		WHERE timestamp > NOW() - INTERVAL '7 days' AND ($1 = ANY(secrets) OR connection = ANY($2))`, name, pq.Array(holding)); err != nil {
		return 0, fmt.Errorf("counting the calls that used a secret: %w", err)
	}
	return n, nil
}

func destination(name string, conns []connserved.Connection, r *Row) Destination {
	out := Destination{Name: name, Label: name}
	if label := secretneeds.PortalUses[name]; label != "" {
		out.Use, out.Label, out.Exists = true, label, true
		if slices.ContainsFunc(r.uses, func(u secretneeds.Use) bool { return usedAt(u, name) && len(u.Cannot) == 0 }) {
			out.Status = StatusInUse
		}
		return out
	}
	for _, c := range conns {
		if c.Name == name {
			out.Exists, out.Kind, out.Address = true, c.Kind, connlistapi.Address(c.Kind, c.Config)
			out.Href = "/portal/admin/connections/" + url.PathEscape(c.Kind) + "/" + url.PathEscape(c.Name)
			break
		}
	}
	out.Status = statusAt(name, r)
	return out
}

func usedAt(u secretneeds.Use, name string) bool {
	return u.Through() == name || u.Kind == secretneeds.KindBotCheck && name == botcheck.SecretUse
}

// statusAt is what happens at a connection: its own sign-in, which is first
// among the uses, else an automation that can send the secret, whatever others
// cannot.
func statusAt(name string, r *Row) string {
	status := ""
	for _, u := range r.uses {
		if !usedAt(u, name) {
			continue
		}
		status = statusOf(u, r.Waiting)
		if u.Kind == secretneeds.KindConnection || status == StatusAutomations {
			break
		}
	}
	return status
}

func statusOf(u secretneeds.Use, waiting bool) string {
	switch {
	case len(u.Cannot) > 0:
		return StatusCannot
	case u.Refused:
		return StatusRefused
	case u.Kind != secretneeds.KindConnection:
		return StatusAutomations
	case waiting:
		return StatusWaits
	}
	return StatusSignsIn
}

// said is a refusal in words for the person who asked.
type said struct {
	status int
	msg    string
}

func (e *said) Error() string { return e.msg }

func invalid(msg string) error { return &said{http.StatusBadRequest, msg} }

func (*handler) failed(w http.ResponseWriter, r *http.Request, err error) {
	var refusal *said
	switch {
	case errors.As(err, &refusal):
		httpjson.WriteError(w, refusal.status, refusal.msg)
		return
	case basedon.Write(w, err):
		return
	case !errors.Is(err, secretstore.ErrInvalid) && !errors.Is(err, secretstore.ErrNotFound):
		reqlog.Failed(r, "secrets", err)
	}
	writeStoreError(w, r, err)
}

// answer is the secret after a change, as its page shows it.
func (h *handler) answer(w http.ResponseWriter, r *http.Request, name string, ticket *undo.Ticket) {
	var out Details
	all, err := h.all(r.Context(), h.cfg.Author(r))
	if err == nil {
		out, err = h.detailsOf(r.Context(), all, name)
	}
	switch {
	case errors.Is(err, secretstore.ErrNotFound):
		h.failed(w, r, err)
		return
	case err != nil:
		reqlog.Failed(r, "secrets", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "The change was saved, but the secret could not be loaded. Reload the page.")
		return
	}
	out.Undo = ticket
	out.Place = h.secretList(all).Place(all, listquery.Request{}, func(s Row) string { return s.Name }, name)
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// ChangeInput is what a change replaces; what is left out stays.
type ChangeInput struct {
	Description      *string   `json:"description,omitempty"`
	AllowConnections *[]string `json:"allow_connections,omitempty"`
	AllowPersonas    *[]string `json:"allow_personas,omitempty"`
	// ValueEndsOn is the last day the value works; empty takes the day away.
	ValueEndsOn *string `json:"value_ends_on,omitempty" example:"2027-03-31"`
}

func (in ChangeInput) params() map[string]any {
	out := map[string]any{}
	if in.Description != nil {
		out["description"] = *in.Description
	}
	if in.AllowConnections != nil {
		out["allow_connections"] = *in.AllowConnections
	}
	if in.AllowPersonas != nil {
		out["allow_personas"] = *in.AllowPersonas
	}
	if in.ValueEndsOn != nil {
		out["value_ends_on"] = *in.ValueEndsOn
	}
	return out
}

// change handles PATCH /api/v1/admin/secrets/{name}.
//
// @Summary      Change what a secret is and where it may go
// @Description  Changes the description, the connections it may be sent through, the personas that may use it and the day its value runs out; what is left out stays, and so does the value. It counts from the next request. A secret that is allowed for bot checks cannot be limited to personas: allowing it for them takes the limit away. Send the version in If-Match. The answer says how to take the change back.
// @Tags         Secrets
// @Accept       json
// @Produce      json
// @Param        name  path  string       true  "Secret name"
// @Param        body  body  ChangeInput  true  "What to change"
// @Success      200  {object}  Details
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Conflict
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/secrets/{name} [patch]
func (h *handler) change(w http.ResponseWriter, r *http.Request) {
	var in ChangeInput
	if !decode(w, r, &in) {
		return
	}
	name := r.PathValue(pathName)
	ticket, err := h.apply(r, name, in)
	h.record(r, toolChange, name, in.params(), err)
	if err != nil {
		h.failed(w, r, err)
		return
	}
	h.answer(w, r, name, ticket)
}

func (h *handler) apply(r *http.Request, name string, in ChangeInput) (*undo.Ticket, error) {
	ctx, store := r.Context(), h.cfg.Pages.Store
	now, err := store.Get(ctx, name)
	if err != nil {
		return nil, err
	}
	dates, err := store.Dates(ctx, name)
	if err != nil {
		return nil, err
	}
	endsOn := dates[name].ValueEndsOn
	if err := h.check(&in, now, endsOn); err != nil {
		return nil, err
	}
	if _, ok := basedon.Version(ctx); !ok {
		// What was checked is what is changed.
		ctx = basedon.With(ctx, now.Version())
	}
	before, after, err := store.Change(ctx, name, secretstore.Change{
		Description: in.Description, AllowConnections: in.AllowConnections, AllowPersonas: in.AllowPersonas, ValueEndsOn: in.ValueEndsOn, Actor: h.cfg.Author(r),
	})
	if err != nil {
		return nil, err
	}
	if !after.Waiting && (in.AllowConnections != nil || in.AllowPersonas != nil) {
		h.changed(r, name, false)
	}
	return h.cfg.Trail.Undo(ctx, undo.Step{Kind: undoKind, Subject: name, By: h.cfg.Author(r), Before: kept{
		Description: before.Description, AllowConnections: before.AllowConnections, AllowPersonas: before.AllowPersonas, ValueEndsOn: endsOn, After: after.Version(),
	}}), nil
}

// check refuses what a change cannot be, and settles what follows from it.
func (h *handler) check(in *ChangeInput, now secretstore.Secret, endsOn string) error {
	if len(in.params()) == 0 {
		return invalid("Choose what to change.")
	}
	if in.Description != nil {
		*in.Description = strings.TrimSpace(*in.Description)
	}
	if err := h.checkScope(in, now); err != nil {
		return err
	}
	if in.ValueEndsOn == nil || *in.ValueEndsOn == endsOn {
		return nil
	}
	if now.Waiting {
		return invalid("The secret has no value yet.")
	}
	return h.checkDay(*in.ValueEndsOn)
}

// checkScope checks where the secret may go and who may use it.
func (h *handler) checkScope(in *ChangeInput, now secretstore.Secret) error {
	conns, personas := now.AllowConnections, now.AllowPersonas
	if in.AllowConnections != nil {
		conns = distinct(*in.AllowConnections)
		in.AllowConnections = &conns
		if len(conns) == 0 {
			return invalid("Keep at least one use. To stop all uses, delete the secret.")
		}
	}
	if in.AllowPersonas != nil {
		personas = distinct(*in.AllowPersonas)
		in.AllowPersonas = &personas
		if err := h.checkPersonas(personas, now.AllowPersonas); err != nil {
			return err
		}
	}
	if len(personas) == 0 || !slices.Contains(conns, botcheck.SecretUse) {
		return nil
	}
	if in.AllowPersonas != nil {
		return invalid("This secret cannot be limited to personas because it is used for all visitors.")
	}
	in.AllowPersonas = &[]string{}
	return nil
}

// checkPersonas refuses a persona there is not, unless the secret names it
// already.
func (h *handler) checkPersonas(personas, had []string) error {
	for _, p := range personas {
		if _, ok := h.cfg.Pages.Rules.Personas.Get(p); !ok && !slices.Contains(had, p) {
			return invalid(fmt.Sprintf("The persona %q was not found.", p))
		}
	}
	return nil
}

func distinct(list []string) []string {
	out := []string{}
	for _, s := range list {
		if s = strings.TrimSpace(s); s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

func (h *handler) checkDay(day string) error {
	if day == "" {
		return nil
	}
	if _, err := time.Parse(time.DateOnly, day); err != nil {
		return invalid("Choose a date.")
	}
	if day <= h.cfg.Pages.Now().UTC().Format(time.DateOnly) {
		return invalid("Choose a date in the future.")
	}
	return nil
}

// kept is what a change replaced, and the version the change gave the secret.
// It never holds the value.
type kept struct {
	Description      string   `json:"description"`
	AllowConnections []string `json:"allow_connections"`
	AllowPersonas    []string `json:"allow_personas"`
	ValueEndsOn      string   `json:"value_ends_on"`
	After            string   `json:"after"`
}

func (h *handler) restore(ctx context.Context, by, name string, raw json.RawMessage) error {
	var was kept
	if err := json.Unmarshal(raw, &was); err != nil {
		return fmt.Errorf("reading what a secret was: %w", err)
	}
	_, after, err := h.cfg.Pages.Store.Change(basedon.With(ctx, was.After), name, secretstore.Change{
		Description: &was.Description, AllowConnections: &was.AllowConnections, AllowPersonas: &was.AllowPersonas, ValueEndsOn: &was.ValueEndsOn, Actor: by,
	})
	var stale *basedon.StaleError
	if errors.As(err, &stale) || errors.Is(err, secretstore.ErrNotFound) {
		return undo.ErrChanged
	}
	h.cfg.Trail.Record(ctx, by, toolChange, map[string]any{pathName: name, "undone": true}, err)
	if err != nil {
		return fmt.Errorf("taking the change of a secret back: %w", err)
	}
	if h.cfg.Changed != nil && !after.Waiting {
		h.cfg.Changed(context.WithoutCancel(ctx), name, false)
	}
	return nil
}

// ValueInput is a new value.
type ValueInput struct {
	// Kind is value or totp; without it the secret's own.
	Kind string `json:"kind,omitempty" enums:"value,totp"`
	// Value is the value, or the setup key of sign-in codes or its otpauth address.
	Value string `json:"value" validate:"required"`
	// ValueEndsOn is the last day it works.
	ValueEndsOn string `json:"value_ends_on,omitempty" example:"2027-03-31"`
}

// value handles PUT /api/v1/admin/secrets/{name}/value.
//
// @Summary      Enter or replace a secret's value
// @Description  Stores a value, encrypted, in place of the one there is, and leaves the rest of the secret as it is. Everything that uses the secret gets it at its next request, the connections of databases and file stores too. The old value cannot be brought back, and no answer ever holds one. Send the version in If-Match.
// @Tags         Secrets
// @Accept       json
// @Produce      json
// @Param        name  path  string      true  "Secret name"
// @Param        body  body  ValueInput  true  "The value"
// @Success      200  {object}  Details
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Conflict
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/secrets/{name}/value [put]
func (h *handler) value(w http.ResponseWriter, r *http.Request) {
	var in ValueInput
	if !decode(w, r, &in) {
		return
	}
	name := r.PathValue(pathName)
	if err := h.enter(r, name, in); err != nil {
		h.failed(w, r, err)
		return
	}
	h.answer(w, r, name, nil)
}

func (h *handler) enter(r *http.Request, name string, in ValueInput) error {
	now, err := h.cfg.Pages.Store.Get(r.Context(), name)
	if err != nil {
		return err
	}
	kind := in.Kind
	if kind == "" {
		kind = now.Kind
	}
	switch {
	case in.Value == "":
		return invalid("Enter the value.")
	case kind == secretstore.KindValue && len([]rune(in.Value)) < secretref.MinValueLength:
		return invalid(fmt.Sprintf("Value needs at least %d characters.", secretref.MinValueLength))
	case len(in.Value) > secretstore.MaxValueBytes:
		return invalid("The value is larger than 64 KB.")
	}
	if err := h.checkDay(in.ValueEndsOn); err != nil {
		return err
	}
	if _, ok := basedon.Version(r.Context()); !ok {
		r = r.WithContext(basedon.With(r.Context(), now.Version()))
	}
	_, _, err = h.save(r, secretstore.Write{
		Name: name, Description: now.Description, Kind: kind, Value: &in.Value, ValueEndsOn: in.ValueEndsOn,
		AllowConnections: now.AllowConnections, AllowPersonas: now.AllowPersonas,
	})
	return err
}

func decode(w http.ResponseWriter, r *http.Request, into any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		// The error may quote what was sent, which may be a value.
		httpjson.WriteError(w, http.StatusBadRequest, "The request is not valid, or larger than 80 KB.")
		return false
	}
	return true
}

const (
	nameTaken    = "A secret with this name already exists."
	nameReserved = "This name is reserved. Choose another name."
	maxNameRunes = 63
)

// reserved are the names that are routes.
var reserved = map[string]bool{"list": true, "name-available": true, "bulk": true}

// Available says whether a name can be used.
type Available struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty" example:"A secret with this name already exists."`
}

// nameAvailable handles GET /api/v1/admin/secrets/name-available.
//
// @Summary      Whether a secret can have a name
// @Tags         Secrets
// @Produce      json
// @Param        name  query  string  true  "The name"
// @Success      200  {object}  Available
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/secrets/name-available [get]
func (h *handler) nameAvailable(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.URL.Query().Get(pathName))
	reason := nameProblem(name)
	if reason == "" {
		_, err := h.cfg.Store.Get(r.Context(), name)
		if err != nil && !errors.Is(err, secretstore.ErrNotFound) {
			h.failed(w, r, err)
			return
		}
		if err == nil {
			reason = nameTaken
		}
	}
	httpjson.WriteJSON(w, http.StatusOK, Available{Available: reason == "", Reason: reason})
}

// nameProblem is what is wrong with a name that the store would not take.
func nameProblem(name string) string {
	switch {
	case reserved[name]:
		return nameReserved
	case secretref.ValidName(name):
		return ""
	case name == "":
		return "Enter a name."
	case len([]rune(name)) > maxNameRunes:
		return fmt.Sprintf("A name can have up to %d characters.", maxNameRunes)
	case strings.ContainsFunc(name, func(c rune) bool { return c >= 'A' && c <= 'Z' }):
		return "Use lowercase letters only."
	case strings.ContainsAny(name, " \t"):
		return "Names cannot contain spaces. Use - instead."
	}
	return "Use only a to z, 0 to 9 and - . _ and start with a letter or a number."
}

// bulk acts on several secrets, each through its own route.
//
// @Summary      Delete several secrets
// @Description  Deletes up to 500 secrets by name (action delete). Each is allowed or refused as DELETE /admin/secrets/{name} does; one refused is left as it was, with the reason.
// @Tags         Secrets
// @Accept       json
// @Produce      json
// @Param        body  body  bulkroute.Request  true  "Which, and the action"
// @Success      200  {object}  bulkroute.Result
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/secrets/bulk [post]
func bulk(routes http.Handler) http.HandlerFunc {
	return bulkroute.Handler(routes, bulkActions)
}

var bulkActions = map[string]bulkroute.Action{
	"delete": func(id string, _ json.RawMessage) (bulkroute.Call, error) {
		return bulkroute.Call{Method: http.MethodDelete, Path: secretsPath + "/" + url.PathEscape(id)}, nil
	},
}
