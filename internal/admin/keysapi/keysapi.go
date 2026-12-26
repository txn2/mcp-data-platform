// Package keysapi is Admin > Keys (#3486): the list of every key with what
// it can do, when it was last used and how much, and making, changing,
// replacing and deleting them. The value of a key is in the answer to the
// request that made it and nowhere else.
package keysapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/admin/personaaccess"
	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/apikeyissue"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/platform/apikeystore"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/auth"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

const (
	route    = "/api/v1/admin/api-keys"
	one      = route + "/{name}"
	pathName = "name"
	maxBody  = 64 << 10
)

// Store is the stored keys (*apikeystore.PostgresStore).
type Store interface {
	Records(ctx context.Context) ([]apikeystore.Record, error)
	Change(ctx context.Context, name string, c apikeystore.Change) (before, after apikeystore.Record, err error)
	Delete(ctx context.Context, name string) error
	FileKeyUses(ctx context.Context) (map[string]time.Time, error)
}

// Config is what the routes read and write.
type Config struct {
	// Held is every key this replica holds, those of the configuration file
	// among them.
	Held func() []auth.APIKeySummary
	// Store is nil without a database: the keys of the configuration file are
	// then the only ones, to read.
	Store Store
	// Issuer makes keys, by the rules every route that makes one shares.
	Issuer *apikeyissue.Issuer
	// Changed brings this replica up to the store and tells the others.
	Changed func(ctx context.Context)
	// People is nil without a database.
	People *people.Service
	// Personas decides what a key can do.
	Personas     *persona.Registry
	RoleMapping  map[string]string
	AdminPersona string
	Inventory    func(ctx context.Context) personaaccess.Inventory
	// Calls counts the calls of the last 7 days by the name of the key that
	// made them.
	Calls  func(ctx context.Context) (map[string]int, error)
	Author func(*http.Request) string
	Trail  adminchange.Trail
	Now    func() time.Time
}

type handler struct{ cfg Config }

// Register mounts the routes behind wrap, the admin API's authentication.
func Register(mux *http.ServeMux, wrap func(http.Handler) http.Handler, cfg Config) {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	h := &handler{cfg: cfg}
	mux.Handle("GET "+route+"/list", wrap(http.HandlerFunc(h.list)))
	mux.Handle("GET "+route+"/name-available", wrap(http.HandlerFunc(h.nameAvailable)))
	mux.Handle("GET "+route+"/personas", wrap(http.HandlerFunc(h.personas)))
	mux.Handle("POST "+route+"/preview", wrap(http.HandlerFunc(h.preview)))
	mux.Handle("GET "+one, wrap(http.HandlerFunc(h.get)))
	if cfg.Store == nil {
		return
	}
	cfg.Trail.Steps.Register(undoKind, undo.Behind(wrap), undo.TheirOwn, h.restore)
	mux.Handle("POST "+route, wrap(http.HandlerFunc(h.create)))
	mux.Handle("PATCH "+one, wrap(http.HandlerFunc(h.change)))
	mux.Handle("POST "+one+"/replace", wrap(http.HandlerFunc(h.replace)))
	mux.Handle("POST "+one+"/confirm", wrap(http.HandlerFunc(h.confirm)))
	mux.Handle("DELETE "+one, wrap(http.HandlerFunc(h.remove)))
	mux.Handle("POST "+route+"/bulk", wrap(bulk(mux)))
}

// refusal is what was asked for and cannot be done, in words for the person
// who asked.
type refusal struct {
	status int
	msg    string
}

func (e *refusal) Error() string { return e.msg }

func invalid(msg string) error { return &refusal{http.StatusBadRequest, msg} }

var (
	errNotThere = &refusal{http.StatusNotFound, "This key does not exist."}
	errFile     = &refusal{http.StatusConflict, "It is set in the configuration file of the server. Change it or remove it there."}
	errNobody   = &refusal{http.StatusConflict, "Nobody has signed in with this address. Delete the key."}
	errEnded    = &refusal{http.StatusConflict, "It has ended. Make a new one."}
)

func (*handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	var said *refusal
	switch {
	case basedon.Write(w, err):
	case errors.As(err, &said):
		httpjson.WriteError(w, said.status, said.msg)
	case errors.Is(err, apikeystore.ErrNotFound):
		httpjson.WriteError(w, errNotThere.status, errNotThere.msg)
	case errors.Is(err, apikeyissue.ErrReservedName):
		httpjson.WriteError(w, http.StatusBadRequest, nameReserved)
	case errors.Is(err, apikeyissue.ErrName):
		httpjson.WriteError(w, http.StatusBadRequest, apikeyissue.NameRule+".")
	case errors.Is(err, apikeyissue.ErrNameTaken):
		httpjson.WriteError(w, http.StatusConflict, "Someone made a key with this name a moment ago. Choose another one.")
	case errors.Is(err, apikeyissue.ErrUnknownPerson):
		httpjson.WriteError(w, http.StatusBadRequest, "Only people who have signed in can have a key.")
	default:
		reqlog.Failed(r, "api keys", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "The keys could not be read or changed. Try again.")
	}
}

// Why a tool call does not make or confirm a key. What a tool answers is kept
// in the conversation and in a recording, and a tool cannot have asked the
// person whose key it is.
const (
	shownOnce   = "A key is shown once, so an administrator makes it in the portal, on Admin > Keys."
	personsWord = "A key is confirmed when its person says that it is theirs, so an administrator confirms it in the portal, on Admin > Keys."
)

// person refuses what a tool call may not do, saying why.
func person(w http.ResponseWriter, r *http.Request, why string) bool {
	if selfcall.ByTool(r.Context()) {
		httpjson.WriteError(w, http.StatusForbidden, why)
		return false
	}
	return true
}
