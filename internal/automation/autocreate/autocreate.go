// Package autocreate starts an automation from the portal (#3399): an empty
// script or a copy of one, through the gate every saved script crosses. A copy
// of a vendor's template goes through the template's own route.
package autocreate

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsave"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// What a new automation starts with.
const (
	FromEmpty = "empty"
	FromCopy  = "copy"
)

const maxBody = 32 << 10

// Empty is the script an automation starts with when the person writes the code
// themselves. It is held to the save gate, as every script is.
const Empty = `def greeting(name):
    """Returns a line of text. Replace it with the work of the automation."""
    return "Hello, " + name

def main():
    """Runs each time the automation starts."""
    line = greeting("world")
    print(line)
    return line

def test_main():
    """The automation runs and says who it greets."""
    assert.eq(main(), "Hello, world")
`

// Caller is who creates.
type Caller struct {
	scriptsave.Caller
	// Subject is who their session signed in as (script.Author).
	Subject string
}

// Deps is what the routes need.
type Deps struct {
	Names   Names
	Scripts interface {
		GetByID(ctx context.Context, id string) (*script.Script, error)
		Create(ctx context.Context, sc *script.Script, author script.Author) error
	}
	Gate *scriptsave.Gate
	// Caller is the signed-in person, nil for nobody.
	Caller func(*http.Request) *Caller
	// ValidAddress reports whether an endpoint can have a name.
	ValidAddress func(name string) bool
}

type api struct{ Deps }

// Mount serves the routes.
func Mount(mux *http.ServeMux, wrap func(http.Handler) http.Handler, d Deps) {
	a := &api{Deps: d}
	mux.Handle("POST /api/v1/portal/scripts", wrap(http.HandlerFunc(a.create)))
	mux.Handle("GET /api/v1/portal/scripts/name-available", wrap(http.HandlerFunc(a.available)))
	mux.Handle("GET /api/v1/portal/endpoints/name-available", wrap(http.HandlerFunc(a.addressFree)))
}

// Available is whether a name is free.
type Available struct {
	Available bool `json:"available"`
	// Name is the name for code and links it would get.
	Name   string `json:"name,omitempty" example:"weekly-sales-by-store"`
	Reason string `json:"reason,omitempty" example:"An automation with this name exists. Choose another name."`
}

// available answers whether a name can be used.
//
// @Summary      Check the name of a new automation
// @Description  Whether a new automation can have this name, and the name it gets in code and links.
// @Tags         Scripts
// @Produce      json
// @Param        name  query  string  true  "The name as people read it"
// @Success      200  {object}  Available
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/name-available [get]
func (a *api) available(w http.ResponseWriter, r *http.Request) {
	c := a.Caller(r)
	if c == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	name, err := a.Names.Free(r.Context(), c.Email, r.URL.Query().Get("name"))
	if refused, ok := errors.AsType[*RefusedError](err); ok {
		httpjson.WriteJSON(w, http.StatusOK, Available{Reason: refused.Msg})
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, Available{Available: true, Name: name})
}

// Request is a new automation.
type Request struct {
	DisplayName string `json:"display_name" example:"Weekly sales by store"`
	Description string `json:"description" example:"Adds up the sales of each store."`
	// StartWith is empty or copy, and CopyOf the automation to copy.
	StartWith string `json:"start_with" example:"empty" enums:"empty,copy"`
	CopyOf    string `json:"copy_of,omitempty" example:"3f0c6c1e-8f5d-4f7e-9b1a-2f6d1c0a9e55"`
}

// Created is the automation a request made.
type Created struct {
	ID          string `json:"id" example:"3f0c6c1e-8f5d-4f7e-9b1a-2f6d1c0a9e55"`
	Name        string `json:"name" example:"weekly-sales-by-store"`
	DisplayName string `json:"display_name" example:"Weekly sales by store"`
	Version     int    `json:"version" example:"1"`
}

// create starts an automation of the caller's own.
//
// @Summary      Create an automation
// @Description  Creates an automation the caller owns, from an empty script (start_with empty) or a copy of one (start_with copy, copy_of its id). Its name in code and links is made from display_name. Nothing starts it until something is added that does. A copy takes the code, the run form, the category and the tags, and no schedule, form, access, memory or run. It is checked as every saved script is, as the caller: a copy that loads a file the caller cannot open is refused with 422. The copy of a vendor's template is POST /portal/vendor-templates/{catalog}/{name}/use.
// @Tags         Scripts
// @Accept       json
// @Produce      json
// @Param        body  body  Request  true  "The automation"
// @Success      201  {object}  Created
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts [post]
func (a *api) create(w http.ResponseWriter, r *http.Request) {
	c := a.Caller(r)
	if c == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	var req Request
	if err := httpjson.DecodeBody(w, r, &req, maxBody); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	sc, err := a.draft(r.Context(), c, req)
	if err == nil {
		sc.Name, err = a.Names.Free(r.Context(), c.Email, req.DisplayName)
	}
	if refused, ok := errors.AsType[*RefusedError](err); ok {
		httpjson.WriteError(w, http.StatusBadRequest, refused.Msg)
		return
	}
	if errors.Is(err, script.ErrNotFound) {
		httpjson.WriteError(w, http.StatusNotFound, "The automation to copy is not there any more. Choose another one.")
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	a.save(w, r, sc, c)
}

// draft is the script req asks for, still without its name in code.
func (a *api) draft(ctx context.Context, c *Caller, req Request) (*script.Script, error) {
	sc := &script.Script{
		DisplayName: strings.TrimSpace(req.DisplayName), Description: strings.TrimSpace(req.Description), OwnerEmail: c.Email,
		Enabled: true, Status: script.StatusActive, Source: Empty, Tags: []string{},
	}
	if utf8.RuneCountInString(sc.Description) > MaxDescription {
		return nil, &RefusedError{"The description has more than 2,000 characters."}
	}
	switch req.StartWith {
	case "", FromEmpty:
		return sc, nil
	case FromCopy:
	default:
		return nil, &RefusedError{"start_with is empty or copy."}
	}
	if uuid.Validate(req.CopyOf) != nil {
		return nil, script.ErrNotFound
	}
	of, err := a.Scripts.GetByID(ctx, req.CopyOf)
	if err != nil {
		return nil, fmt.Errorf("reading the automation to copy: %w", err)
	}
	if of == nil {
		return nil, script.ErrNotFound
	}
	if of.Library {
		return nil, &RefusedError{"A library cannot be copied. An automation loads it by its name."}
	}
	sc.Source, sc.Params, sc.Category = of.Source, slices.Clone(of.Params), of.Category
	sc.Tags, sc.Exclusive = append(sc.Tags, of.Tags...), of.Exclusive
	return sc, nil
}

func (a *api) save(w http.ResponseWriter, r *http.Request, sc *script.Script, c *Caller) {
	res := a.Gate.Check(r.Context(), scriptsave.Request{Name: sc.Name, Source: sc.Source, Params: sc.Params, Caller: c.Caller})
	if res.Refused() {
		httpjson.WriteError(w, http.StatusUnprocessableEntity, res.Refusal)
		return
	}
	res.Apply(sc)
	if err := sc.Validate(); err != nil {
		httpjson.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	roles := c.Roles
	if roles == nil {
		roles = []string{}
	}
	if err := a.Scripts.Create(r.Context(), sc, script.Author{Email: c.Email, Roles: roles, Subject: c.Subject}); err != nil {
		var pqErr *pq.Error
		if errors.As(err, &pqErr) && pqErr.Code.Name() == "unique_violation" {
			httpjson.WriteError(w, http.StatusBadRequest, nameTaken)
			return
		}
		fail(w, r, err)
		return
	}
	a.Gate.Saved(r.Context(), sc, c.Caller, 0)
	httpjson.WriteJSON(w, http.StatusCreated, Created{ID: sc.ID, Name: sc.Name, DisplayName: sc.DisplayName, Version: sc.Version})
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	reqlog.Failed(r, "automations: creating failed", err)
	httpjson.WriteError(w, http.StatusInternalServerError, "The automation was not created. Try again.")
}
