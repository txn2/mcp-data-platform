// Package personaapi is what the pages about personas read and change (#3479
// to #3483): the list, one persona, the people who have it, and each part of
// it saved on its own.
package personaapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/admin/personaaccess"
	"github.com/txn2/mcp-data-platform/internal/admin/personasave"
	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/configlog"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/auth"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform/personastore"
)

// Config is what the pages are made from.
type Config struct {
	Saver *personasave.Saver
	// People is nil without a database: the personas of the configuration file
	// can then be read, and nothing can be changed.
	People   *people.Service
	Personas *persona.Registry
	// AdminPersona is the administrator persona's name.
	AdminPersona string
	// RoleMapping is personas.role_mapping.oidc_to_persona.
	RoleMapping map[string]string
	// Report says what a persona reaches, saved or not.
	Report *personaaccess.Service
	// Inventory reads the tools and connections served now.
	Inventory func(ctx context.Context) personaaccess.Inventory
	Keys      func() []auth.APIKeySummary
	// Versions are the newest entries of the Change Log for one persona, or
	// for all of them. Nil without a database.
	Versions func(ctx context.Context, name string) ([]configlog.Latest, error)
	// AutomationsByRole counts the automations shared with each role. Nil
	// without a database.
	AutomationsByRole func(ctx context.Context) (map[string]int, error)
	// Description and Instructions are the platform's own texts.
	Description  func(ctx context.Context) string
	Instructions func(ctx context.Context) string
	Author       func(*http.Request) string
	Trail        adminchange.Trail
	Now          func() time.Time
}

type handler struct{ cfg Config }

const (
	route     = "/api/v1/admin/personas"
	pathName  = "name"
	pathEmail = "email"
	maxBody   = 1 << 20
	// undoKind and undoPeople are the kinds of what can be taken back.
	undoKind   = "persona"
	undoPeople = "persona_people"
)

// Register mounts the routes behind wrap, the admin API's authentication.
func Register(mux *http.ServeMux, wrap func(http.Handler) http.Handler, cfg Config) {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	h := &handler{cfg: cfg}
	mux.Handle("GET "+route+"/list", wrap(http.HandlerFunc(h.list)))
	mux.Handle("GET "+route+"/roles", wrap(http.HandlerFunc(h.roles)))
	mux.Handle("GET "+route+"/name-available", wrap(http.HandlerFunc(h.nameAvailable)))
	mux.Handle("GET "+route+"/compare", wrap(http.HandlerFunc(h.compare)))
	mux.Handle("GET "+route+"/{name}/page", wrap(http.HandlerFunc(h.page)))
	if cfg.People == nil {
		return
	}
	cfg.Trail.Steps.Register(undoKind, undo.Behind(wrap), undo.TheirOwn, h.restore)
	cfg.Trail.Steps.Register(undoPeople, undo.Behind(wrap), undo.TheirOwn, h.restorePeople)
	mux.Handle("GET "+route+"/{name}/removal", wrap(http.HandlerFunc(h.removal)))
	mux.Handle("GET "+route+"/{name}/members", wrap(http.HandlerFunc(h.members)))
	mux.Handle("POST "+route+"/{name}/members", wrap(http.HandlerFunc(h.addMembers)))
	mux.Handle("GET "+route+"/{name}/members/{email}", wrap(http.HandlerFunc(h.member)))
	mux.Handle("DELETE "+route+"/{name}/members/{email}", wrap(http.HandlerFunc(h.removeMember)))
	mux.Handle("POST "+route+"/new", wrap(http.HandlerFunc(h.create)))
	mux.Handle("PATCH "+route+"/{name}", wrap(http.HandlerFunc(h.change)))
	mux.Handle("POST "+route+"/{name}/check", wrap(http.HandlerFunc(h.check)))
}

// refusal is an answer in words for the person who asked.
type refusal struct {
	status int
	msg    string
}

func (r *refusal) Error() string { return r.msg }

func invalid(msg string) error { return &refusal{status: http.StatusBadRequest, msg: msg} }

var errNotThere = &refusal{status: http.StatusNotFound, msg: "This persona was not found. It was deleted, or the link is incorrect."}

// fail answers a refusal in its words and logs anything else.
func (*handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	var said *refusal
	var ruled *people.RefusalError
	var bad *personasave.InvalidError
	switch {
	case basedon.Write(w, err):
	case errors.As(err, &said):
		httpjson.WriteError(w, said.status, said.msg)
	case errors.As(err, &ruled):
		httpjson.WriteError(w, http.StatusConflict, ruled.Message)
	case errors.As(err, &bad):
		httpjson.WriteError(w, http.StatusBadRequest, bad.Error())
	case errors.Is(err, people.ErrNoPerson):
		httpjson.WriteError(w, http.StatusNotFound, "At least one of these people is no longer a user.")
	case errors.Is(err, personastore.ErrNotFound):
		httpjson.WriteError(w, errNotThere.status, errNotThere.msg)
	default:
		reqlog.Failed(r, "a request about personas failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "The persona could not be loaded or changed. Try again.")
	}
}

func decode(w http.ResponseWriter, r *http.Request, into any) bool {
	if err := httpjson.DecodeBody(w, r, into, maxBody); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return false
	}
	return true
}

// title is what a person reads for a persona.
func title(p *persona.Persona) string {
	if p.DisplayName != "" {
		return p.DisplayName
	}
	return p.Name
}
