package keysapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"github.com/txn2/mcp-data-platform/internal/apikeyissue"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/platform/apikeystore"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/auth"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// Limits of what a key is made with.
const (
	maxName        = 100
	maxDescription = 500
	maxRoles       = 50
	maxContact     = 254
)

const (
	nameReserved = "Names that start with user: are reserved for personal keys."
	nameTaken    = "A key with this name already exists."
)

// The names a change of a key is audited under.
const (
	toolCreate  = "api_key_create"
	toolChange  = "api_key_change"
	toolReplace = "api_key_replace"
	toolDelete  = "api_key_delete"
	toolConfirm = "api_key_confirm"
)

// Input is a new key.
type Input struct {
	Name        string `json:"name" example:"nightly-export" validate:"required"`
	Description string `json:"description" example:"Writes the sales files at night"`
	// Owner is the address of the person it belongs to; empty is a program.
	Owner string `json:"owner,omitempty" example:"dana@example.com"`
	// Contact is whom to ask about a program's key.
	Contact string `json:"contact,omitempty" example:"exports@example.com"`
	// Persona gives a program's key the role that gives only this persona.
	Persona string `json:"persona,omitempty" example:"engineering"`
	// Roles are the key's own, in place of Persona. A person's key without any
	// has what its owner has.
	Roles []string `json:"roles,omitempty"`
	// Ends is 24h, 7d, 30d, 90d, 1y, never, or the last day it works.
	Ends string `json:"ends" example:"90d" validate:"required"`
	// TimeZone is the one the last day is in, UTC when left out.
	TimeZone string `json:"time_zone,omitempty" example:"America/New_York"`
}

// ChangeInput changes some of what a key has. What is left out stays.
type ChangeInput struct {
	Description *string   `json:"description,omitempty"`
	Contact     *string   `json:"contact,omitempty"`
	Persona     *string   `json:"persona,omitempty"`
	Roles       *[]string `json:"roles,omitempty"`
	Ends        string    `json:"ends,omitempty" example:"90d"`
	TimeZone    string    `json:"time_zone,omitempty"`
}

// Made is a key just made or replaced. Value is in this answer only.
type Made struct {
	Key   Key    `json:"key"`
	Value string `json:"value" example:"3f9a1c07e2b84d56a0c3e1f7b9d2468ace13579bdf02468ace13579bdf024681"`
}

// Changed is a changed key and how to take the change back.
type Changed struct {
	Key  Key          `json:"key"`
	Undo *undo.Ticket `json:"undo,omitempty"`
}

// create handles POST /api/v1/admin/api-keys.
//
// @Summary      Make an API key
// @Description  Makes a key for a program, or one that belongs to a person who has signed in. The value is in this answer and never again, so a tool call is refused: what a tool answers is recorded. A name has letters without accents, numbers, and . _ - only, and does not begin with user:. A key with the name of a deleted one gets nothing that was the other one's.
// @Tags         Auth Keys
// @Accept       json
// @Produce      json
// @Param        body  body  Input  true  "The key"
// @Success      201  {object}  Made
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-keys [post]
func (h *handler) create(w http.ResponseWriter, r *http.Request) {
	var in Input
	if !person(w, r, shownOnce) || !decode(w, r, &in) {
		return
	}
	by := h.cfg.Author(r)
	req, err := h.request(in, by)
	var issued *apikeyissue.Issued
	if err == nil {
		h.cfg.Changed(r.Context())
		issued, err = h.cfg.Issuer.Issue(r.Context(), req)
	}
	h.record(r, toolCreate, req.Name, map[string]any{"owner": in.Owner, "roles": req.Roles, "expires_at": req.ExpiresAt}, err)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.answerMade(w, r, http.StatusCreated, req.Name, issued.Key)
}

func (h *handler) answerMade(w http.ResponseWriter, r *http.Request, status int, name, value string) {
	k, err := h.key(r.Context(), name)
	if err != nil {
		// The key is there and its value is only here: a list that cannot be
		// read must not lose it.
		reqlog.Failed(r, "reading a key just made", err)
		k = Key{Name: name, Label: name, Roles: []string{}, Access: Access{Personas: []PersonaRef{}}}
	}
	w.Header().Set("Cache-Control", "no-store")
	httpjson.WriteJSON(w, status, Made{Key: k, Value: value})
}

func (h *handler) request(in Input, by string) (apikeyissue.Request, error) {
	req := apikeyissue.Request{Name: strings.TrimSpace(in.Name), Description: strings.TrimSpace(in.Description), CreatedBy: by}
	if err := checkName(req.Name); err != nil {
		return req, err
	}
	if err := limit("The description", req.Description, maxDescription); err != nil {
		return req, err
	}
	var err error
	if req.Roles, err = h.roles(in.Persona, in.Roles); err != nil {
		return req, err
	}
	if in.Owner != "" {
		if req.UserEmail, err = user.NormalizeEmail(in.Owner); err != nil {
			return req, invalid("Choose a person.")
		}
	} else {
		if len(req.Roles) == 0 {
			return req, invalid("Choose a persona or at least one role.")
		}
		if req.Email, err = contactOf(in.Contact, req.Name); err != nil {
			return req, err
		}
	}
	if in.Ends == "" {
		return req, invalid("Choose an expiration date, or “Never”.")
	}
	req.ExpiresAt, err = ends(in.Ends, in.TimeZone, h.cfg.Now())
	return req, err
}

func checkName(name string) error {
	if name == "" {
		return invalid("Enter a name.")
	}
	if err := limit("The name", name, maxName); err != nil {
		return err
	}
	if apikeyissue.IsSelfIssuedName(name) {
		return invalid(nameReserved)
	}
	if !apikeyissue.NameFits(name) {
		return invalid(apikeyissue.NameRule + ".")
	}
	return nil
}

func limit(field, text string, most int) error {
	if utf8.RuneCountInString(text) > most {
		return invalid(fmt.Sprintf("%s has more than %d characters.", field, most))
	}
	return nil
}

// contactOf is the address a program's key carries: the one to ask, or the one
// the platform makes up for a key without one.
func contactOf(raw, name string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return auth.SyntheticEmail(name), nil
	}
	address, err := user.NormalizeEmail(raw)
	if err != nil || utf8.RuneCountInString(address) > maxContact {
		return "", invalid("This is not a valid email address.")
	}
	return address, nil
}

var roleShape = regexp.MustCompile(`^[\w.:-]{1,128}$`)

// roles are the ones a key gets: those named, or the one that gives only the
// persona.
func (h *handler) roles(name string, own []string) ([]string, error) {
	if name != "" {
		if len(own) > 0 {
			return nil, invalid("Choose a persona or roles, not both.")
		}
		p, ok := h.cfg.Personas.Get(name)
		if !ok || p.Combined() {
			return nil, invalid("This persona no longer exists. Choose another persona.")
		}
		role := h.roleFor(p)
		if role == "" {
			return nil, invalid("No role is assigned only to this persona. Choose roles instead.")
		}
		return []string{role}, nil
	}
	return checkRoles(own)
}

func checkRoles(own []string) ([]string, error) {
	out := []string{}
	for _, role := range own {
		role = strings.TrimSpace(role)
		if !roleShape.MatchString(role) || persona.IsAssignedRole(role) {
			return nil, invalid(fmt.Sprintf("%q is not a valid role. Roles can contain up to 128 letters, numbers and the characters . _ - :", role))
		}
		if !slices.Contains(out, role) {
			out = append(out, role)
		}
	}
	if len(out) > maxRoles {
		return nil, invalid(fmt.Sprintf("Choose at most %d roles.", maxRoles))
	}
	return out, nil
}

// never is the end of a key that has none.
const never = "never"

var spans = map[string]time.Duration{
	"24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour, "30d": 30 * 24 * time.Hour, "90d": 90 * 24 * time.Hour, "1y": 365 * 24 * time.Hour,
}

// ends is when a key ends, nil for never. A day counts to its end.
func ends(what, zone string, now time.Time) (at *time.Time, err error) {
	if what == never {
		return at, nil
	}
	if d, ok := spans[what]; ok {
		return new(now.Add(d).UTC()), nil
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil, invalid("This time zone is not valid.")
	}
	day, err := time.ParseInLocation(time.DateOnly, what, loc)
	if err != nil {
		return nil, invalid("Choose a date.")
	}
	if !day.After(now) {
		return nil, invalid("Choose a date in the future.")
	}
	return new(day.AddDate(0, 0, 1).Add(-time.Second).UTC()), nil
}

// editable finds a key that can be changed here.
func (h *handler) editable(ctx context.Context, name string) (Key, error) {
	k, err := h.key(ctx, name)
	if err == nil && k.SetIn == setFile {
		err = errFile
	}
	return k, err
}

// change handles PATCH /api/v1/admin/api-keys/{name}.
//
// @Summary      Change an API key
// @Description  Changes what a key is for, whom to ask, its persona or roles, and when it ends; what is left out stays. It counts from the key's next request, and its value stays the same. The name and whose it is cannot be changed. Send the key's version in If-Match. The answer says how to take the change back.
// @Tags         Auth Keys
// @Accept       json
// @Produce      json
// @Param        name  path  string       true  "The key's name"
// @Param        body  body  ChangeInput  true  "What to change"
// @Success      200  {object}  Changed
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Conflict
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-keys/{name} [patch]
func (h *handler) change(w http.ResponseWriter, r *http.Request) {
	var in ChangeInput
	if !decode(w, r, &in) {
		return
	}
	name := r.PathValue(pathName)
	ticket, err := h.apply(r, name, in)
	h.record(r, toolChange, name, in.changed(), err)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	k, err := h.key(r.Context(), name)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, Changed{Key: k, Undo: ticket})
}

// changed names what a change is about, for the audit log.
func (in ChangeInput) changed() map[string]any {
	out := map[string]any{}
	if in.Description != nil {
		out["description"] = *in.Description
	}
	if in.Contact != nil {
		out["contact"] = *in.Contact
	}
	if in.Persona != nil {
		out["persona"] = *in.Persona
	}
	if in.Roles != nil {
		out["roles"] = *in.Roles
	}
	if in.Ends != "" {
		out["ends"] = in.Ends
	}
	return out
}

// kept is what a key had before a change, for undo.
type kept struct {
	Description string     `json:"description"`
	Email       string     `json:"email"`
	Roles       []string   `json:"roles"`
	ExpiresAt   *time.Time `json:"expires_at"`
	// After is the version the change made: a later one is not undone.
	After string `json:"after"`
}

const undoKind = "api_key"

func (h *handler) apply(r *http.Request, name string, in ChangeInput) (*undo.Ticket, error) {
	k, err := h.editable(r.Context(), name)
	if err != nil {
		return nil, err
	}
	c, err := h.changeOf(k, in)
	if err != nil {
		return nil, err
	}
	c.Actor = h.cfg.Author(r)
	before, after, err := h.cfg.Store.Change(r.Context(), name, c)
	if err != nil {
		return nil, fmt.Errorf("changing the key: %w", err)
	}
	h.cfg.Changed(r.Context())
	return h.cfg.Trail.Undo(r.Context(), undo.Step{Kind: undoKind, Subject: before.ID, By: c.Actor, Before: kept{
		Description: before.Description, Email: before.Email, Roles: before.Roles, ExpiresAt: before.ExpiresAt, After: after.Version(),
	}}), nil
}

func (h *handler) changeOf(k Key, in ChangeInput) (apikeystore.Change, error) {
	c := apikeystore.Change{}
	if in.Description != nil && *in.Description != k.Description {
		text := strings.TrimSpace(*in.Description)
		if err := limit("The description", text, maxDescription); err != nil {
			return c, err
		}
		c.Description = &text
	}
	if in.Contact != nil && *in.Contact != k.Contact && k.Owner == nil {
		address, err := contactOf(*in.Contact, k.Name)
		if err != nil {
			return c, err
		}
		c.Email = &address
	}
	roles, err := h.changedRoles(k, in)
	if err != nil {
		return c, err
	}
	c.Roles = roles
	if in.Ends != "" {
		c.Ends = true
		c.ExpiresAt, err = ends(in.Ends, in.TimeZone, h.cfg.Now())
	}
	return c, err
}

// changedRoles are the key's roles after the change, nil when it leaves them.
func (h *handler) changedRoles(k Key, in ChangeInput) (changed *[]string, err error) {
	if in.Persona == nil && (in.Roles == nil || slices.Equal(*in.Roles, k.Roles)) {
		return changed, nil
	}
	var name string
	var own []string
	if in.Persona != nil {
		name = *in.Persona
	}
	if in.Roles != nil {
		own = *in.Roles
	}
	roles, err := h.roles(name, own)
	if err != nil {
		return nil, err
	}
	if len(roles) == 0 && k.Owner == nil {
		return nil, invalid("Choose at least one role.")
	}
	return &roles, nil
}

// restore takes a change of a key back.
func (h *handler) restore(ctx context.Context, by, id string, raw json.RawMessage) error {
	var was kept
	if err := json.Unmarshal(raw, &was); err != nil {
		return fmt.Errorf("reading what a key was: %w", err)
	}
	records, err := h.cfg.Store.Records(ctx)
	if err != nil {
		return fmt.Errorf("finding the key: %w", err)
	}
	i := slices.IndexFunc(records, func(r apikeystore.Record) bool { return r.ID == id })
	if i < 0 {
		return undo.ErrChanged
	}
	name := records[i].Name
	_, _, err = h.cfg.Store.Change(basedon.With(ctx, was.After), name, apikeystore.Change{
		Description: &was.Description, Email: &was.Email, Roles: &was.Roles, Ends: true, ExpiresAt: was.ExpiresAt, Actor: by,
	})
	var stale *basedon.StaleError
	if errors.As(err, &stale) || errors.Is(err, apikeystore.ErrNotFound) {
		return undo.ErrChanged
	}
	h.cfg.Trail.Record(ctx, by, toolChange, map[string]any{pathName: name, "undone": true}, err)
	if err != nil {
		return fmt.Errorf("taking the change of a key back: %w", err)
	}
	h.cfg.Changed(ctx)
	return nil
}

// replace handles POST /api/v1/admin/api-keys/{name}/replace.
//
// @Summary      Replace an API key
// @Description  Gives the key a new value. It keeps its name, its access and everything that is open to it, and the old value stops working at once. The new value is in this answer and never again, so a tool call is refused. A key that has ended is not replaced.
// @Tags         Auth Keys
// @Produce      json
// @Param        name  path  string  true  "The key's name"
// @Success      200  {object}  Made
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-keys/{name}/replace [post]
func (h *handler) replace(w http.ResponseWriter, r *http.Request) {
	if !person(w, r, shownOnce) {
		return
	}
	name := r.PathValue(pathName)
	value, err := h.newValue(r, name)
	h.record(r, toolReplace, name, map[string]any{}, err)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.answerMade(w, r, http.StatusOK, name, value)
}

func (h *handler) newValue(r *http.Request, name string) (string, error) {
	k, err := h.editable(r.Context(), name)
	if err != nil {
		return "", err
	}
	if k.State == StateEnded {
		return "", errEnded
	}
	value, err := auth.NewKeyValue()
	if err != nil {
		return "", fmt.Errorf("making the new value of a key: %w", err)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(value), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("hashing the new value of a key: %w", err)
	}
	if _, _, err := h.cfg.Store.Change(r.Context(), name, apikeystore.Change{
		KeyHash: string(hash), KeyDigest: auth.DigestKey(value), Actor: h.cfg.Author(r),
	}); err != nil {
		return "", fmt.Errorf("replacing the key: %w", err)
	}
	h.cfg.Changed(r.Context())
	return value, nil
}

// remove handles DELETE /api/v1/admin/api-keys/{name}.
//
// @Summary      Delete an API key
// @Description  The key is refused from its next request, on every replica, and everything that was open to it ends with it: a key made later under the same name has none of it. It cannot be undone.
// @Tags         Auth Keys
// @Produce      json
// @Param        name  path  string  true  "The key's name"
// @Success      200  {object}  httpjson.StatusResponse
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-keys/{name} [delete]
func (h *handler) remove(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue(pathName)
	_, err := h.editable(r.Context(), name)
	if err == nil {
		err = h.cfg.Store.Delete(r.Context(), name)
	}
	h.record(r, toolDelete, name, map[string]any{}, err)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.cfg.Changed(r.Context())
	httpjson.WriteJSON(w, http.StatusOK, httpjson.StatusResponse{Status: "deleted"})
}

// confirm handles POST /api/v1/admin/api-keys/{name}/confirm.
//
// @Summary      Confirm an API key
// @Description  Ends the attention of a key. One that was made while its owner's address was not verified works from now on for the person who has signed in with that address: confirm it only when that person says that the key is theirs, and delete it otherwise. A program's key goes on as itself and is not pointed out any more. A key without attention stays as it is. A tool call is refused.
// @Tags         Auth Keys
// @Produce      json
// @Param        name  path  string  true  "The key's name"
// @Success      200  {object}  Changed
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-keys/{name}/confirm [post]
func (h *handler) confirm(w http.ResponseWriter, r *http.Request) {
	if !person(w, r, personsWord) {
		return
	}
	name := r.PathValue(pathName)
	k, err := h.confirmed(r, name)
	about := map[string]any{attention: k.Attention}
	if k.Owner != nil {
		about["owner"] = k.Owner.Email
	}
	h.record(r, toolConfirm, name, about, err)
	if err == nil {
		k, err = h.key(r.Context(), name)
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, Changed{Key: k})
}

// confirmed confirms the key and returns it as it was.
func (h *handler) confirmed(r *http.Request, name string) (Key, error) {
	k, err := h.editable(r.Context(), name)
	if err != nil || k.Attention == "" {
		return k, err
	}
	c := apikeystore.Change{Seen: true, Actor: h.cfg.Author(r)}
	if k.Attention == AttentionUnconfirmed {
		person, err := h.cfg.Issuer.Principals.BoundPrincipal(r.Context(), k.Owner.Email)
		if errors.Is(err, auth.ErrNoBoundPrincipal) || err == nil && person.Subject == "" {
			return k, errNobody
		}
		if err != nil {
			return k, fmt.Errorf("reading whose key it is: %w", err)
		}
		c.Subject = person.Subject
	}
	if _, _, err := h.cfg.Store.Change(r.Context(), name, c); err != nil {
		return k, fmt.Errorf("confirming the key: %w", err)
	}
	h.cfg.Changed(r.Context())
	return k, nil
}

// bulk acts on several keys, each through its own route.
//
// @Summary      Delete several API keys
// @Description  Deletes up to 500 keys by name (action delete). Each is allowed or refused as DELETE /admin/api-keys/{name} does; one refused is left as it was, with the reason.
// @Tags         Auth Keys
// @Accept       json
// @Produce      json
// @Param        body  body  bulkroute.Request  true  "Which, and the action"
// @Success      200  {object}  bulkroute.Result
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-keys/bulk [post]
func bulk(routes http.Handler) http.HandlerFunc {
	return bulkroute.Handler(routes, bulkActions)
}

var bulkActions = map[string]bulkroute.Action{
	"delete": func(id string, _ json.RawMessage) (bulkroute.Call, error) {
		return bulkroute.Call{Method: http.MethodDelete, Path: route + "/" + url.PathEscape(id)}, nil
	},
}

// nameAvailable handles GET /api/v1/admin/api-keys/name-available.
//
// @Summary      Whether a key can have a name
// @Tags         Auth Keys
// @Produce      json
// @Param        name  query  string  true  "The name"
// @Success      200  {object}  Available
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-keys/name-available [get]
func (h *handler) nameAvailable(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.URL.Query().Get(pathName))
	var said *refusal
	if err := checkName(name); errors.As(err, &said) {
		httpjson.WriteJSON(w, http.StatusOK, Available{Reason: said.msg})
		return
	}
	keys, err := h.all(r.Context())
	switch {
	case err != nil:
		h.fail(w, r, err)
	case slices.ContainsFunc(keys, func(k Key) bool { return auth.SameKeyName(k.Name, name) }):
		httpjson.WriteJSON(w, http.StatusOK, Available{Reason: nameTaken})
	default:
		httpjson.WriteJSON(w, http.StatusOK, Available{Available: true})
	}
}

// preview handles POST /api/v1/admin/api-keys/preview.
//
// @Summary      What a key would do
// @Description  What a key with this owner, persona or roles could do, before it is made or changed. It changes nothing.
// @Tags         Auth Keys
// @Accept       json
// @Produce      json
// @Param        body  body  PreviewInput  true  "What the key would have"
// @Success      200  {object}  Preview
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-keys/preview [post]
func (h *handler) preview(w http.ResponseWriter, r *http.Request) {
	var in PreviewInput
	if !decode(w, r, &in) {
		return
	}
	roles, err := h.roles(in.Persona, in.Roles)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	from, err := h.read(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	b := builder{h: h, read: from, now: h.cfg.Now(), access: map[string]Access{}}
	k := Key{Roles: roles}
	b.finish(&k, strings.ToLower(strings.TrimSpace(in.Owner)), false)
	httpjson.WriteJSON(w, http.StatusOK, Preview{Access: k.Access, Roles: roles, Owner: k.Owner})
}

func decode(w http.ResponseWriter, r *http.Request, into any) bool {
	if err := httpjson.DecodeBody(w, r, into, maxBody); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "invalid request body")
		return false
	}
	return true
}

func (h *handler) record(r *http.Request, tool, name string, params map[string]any, err error) {
	params[pathName] = name
	h.cfg.Trail.Record(r.Context(), h.cfg.Author(r), tool, params, err)
}
