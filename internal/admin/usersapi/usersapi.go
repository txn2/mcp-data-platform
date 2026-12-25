// Package usersapi is what the administrators' pages about users read and
// change (#3484, #3485): the list, one user, what they can use and why, and
// changes for one or several of them.
package usersapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/admin/personaaccess"
	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/auth"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// Config is what the pages are made from.
type Config struct {
	People *people.Service
	DB     *sql.DB
	// AdminPersona is the administrator persona's name.
	AdminPersona string
	// Inventory reads the tools and connections served now, and Titles what a
	// person reads for the tools.
	Inventory func(ctx context.Context) personaaccess.Inventory
	Titles    func(ctx context.Context) map[string]string
	Keys      func() []auth.APIKeySummary
	// RoleAutomations names the automations shared with a role, and
	// AutomationsByRole counts them for every role.
	RoleAutomations   func(ctx context.Context, role string) ([]string, error)
	AutomationsByRole func(ctx context.Context) (map[string]int, error)
	Author            func(*http.Request) string
	Trail             adminchange.Trail
	Now               func() time.Time
}

type handler struct{ cfg Config }

const (
	route     = "/api/v1/admin/people"
	pathEmail = "email"
	maxBody   = 1 << 20
	// undoAccess and undoAdded are the kinds of what can be taken back.
	undoAccess = "user_access"
	undoAdded  = "users_added"
)

// Register mounts the routes behind wrap, the admin API's authentication.
// Without a database there are no users.
func Register(mux *http.ServeMux, wrap func(http.Handler) http.Handler, cfg Config) {
	if cfg.People == nil || cfg.DB == nil {
		return
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	h := &handler{cfg: cfg}
	cfg.Trail.Steps.Register(undoAccess, undo.Behind(wrap), undo.TheirOwn, h.restoreAccess)
	cfg.Trail.Steps.Register(undoAdded, undo.Behind(wrap), undo.TheirOwn, h.dropAdded)
	mux.Handle("GET "+route+"/list", wrap(http.HandlerFunc(h.list)))
	mux.Handle("POST "+route+"/known", wrap(http.HandlerFunc(h.known)))
	mux.Handle("POST "+route+"/new", wrap(http.HandlerFunc(h.add)))
	mux.Handle("POST "+route+"/access", wrap(http.HandlerFunc(h.change)))
	mux.Handle("POST "+route+"/access/check", wrap(http.HandlerFunc(h.check)))
	mux.Handle("GET "+route+"/{email}/page", wrap(http.HandlerFunc(h.page)))
	mux.Handle("GET "+route+"/{email}/use", wrap(http.HandlerFunc(h.use)))
}

// view is everybody and who holds what, at one moment.
type view struct {
	people []people.Entry
	draft  people.Draft
}

func (h *handler) view(ctx context.Context) (*view, error) {
	v := &view{}
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { v.people, err = h.cfg.People.Store.Directory(ctx, ""); return err })
	g.Go(func() error { v.draft = h.cfg.People.Draft(ctx, people.Change{}); return nil })
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading the users: %w", err)
	}
	return v, nil
}

// one is one person, found by any of their addresses.
func (h *handler) one(ctx context.Context, email string) (people.Entry, error) {
	found, err := h.cfg.People.Store.Directory(ctx, h.cfg.People.Resolver.RecordOf(email))
	if err != nil {
		return people.Entry{}, err
	}
	if len(found) == 0 {
		return people.Entry{}, people.ErrNoPerson
	}
	return found[0], nil
}

func (*handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	var ruled *people.RefusalError
	switch {
	case basedon.Write(w, err):
	case errors.As(err, &ruled):
		status := http.StatusBadRequest
		if ruled.Code == people.RefusedLastAdmin {
			status = http.StatusConflict
		}
		httpjson.WriteError(w, status, ruled.Message)
	case errors.Is(err, people.ErrNoPerson):
		httpjson.WriteError(w, http.StatusNotFound, "This user was not found. Nobody has signed in with this email address, and nobody has added it.")
	default:
		reqlog.Failed(r, "a request about users failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "The users could not be read or changed. Try again.")
	}
}

func invalid(msg string) error { return &people.RefusalError{Message: msg} }

func decode(w http.ResponseWriter, r *http.Request, into any) bool {
	if err := httpjson.DecodeBody(w, r, into, maxBody); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return false
	}
	return true
}

// Ref names a persona.
type Ref struct {
	Name        string `json:"name" example:"analyst"`
	DisplayName string `json:"display_name" example:"Analyst"`
}

func refOf(p *persona.Persona) Ref {
	if p.DisplayName == "" {
		return Ref{Name: p.Name, DisplayName: p.Name}
	}
	return Ref{Name: p.Name, DisplayName: p.DisplayName}
}

// refNamed is the persona of a name; one that was deleted is only its name.
func refNamed(reg *persona.Registry, name string) Ref {
	if p, ok := reg.Get(name); ok {
		return refOf(p)
	}
	return Ref{Name: name, DisplayName: name}
}
