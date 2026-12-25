// Package changelogapi serves the Change Log at
// GET /api/v1/admin/config/changelog: who changed the platform's settings,
// connections, personas and texts, and when (#3553, #3563).
package changelogapi

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/configlog"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/pkg/configstore"
)

const (
	// defaultLimit is the page size used when no limit is requested.
	defaultLimit = 50
	// maxLimit caps a client-supplied page size so a single request cannot
	// pull an unbounded window (CWE-770).
	maxLimit = 200
)

// Store reads the Change Log.
type Store interface {
	Changelog(ctx context.Context, q configstore.ChangelogQuery) ([]configstore.ChangelogEntry, int, error)
}

// List is a page of entries plus the full-history total, so the page can reach
// every change (#972), not just the most recent window.
type List struct {
	Entries []configstore.ChangelogEntry `json:"entries"`
	Total   int                          `json:"total"`
}

// Register mounts the route on mux.
func Register(mux *http.ServeMux, store Store) {
	mux.HandleFunc("GET /api/v1/admin/config/changelog", list(store))
	if v, ok := store.(Versioned); ok {
		mux.HandleFunc("GET /api/v1/admin/config/versions", versions(v))
	}
}

// Versioned is a store that knows the version of what it records.
type Versioned interface {
	Versions(ctx context.Context, kind, key string) ([]configlog.Latest, error)
}

// VersionList is the newest change of each thing.
type VersionList struct {
	Versions []configlog.Latest `json:"versions"`
}

// versions handles GET /api/v1/admin/config/versions.
//
// @Summary      Get the version of settings, connections and personas
// @Description  Answers the newest change of everything of a kind, or of one key: its version, who made it and when. A save that sends the version in If-Match is refused with 409 when somebody else saved since, naming who and when. Something that was never changed is not listed, and its version is 0.
// @Tags         Config
// @Produce      json
// @Param        kind  query  string  true   "What to answer for"  Enums(platform, setting, connection, persona)
// @Param        key   query  string  false  "Only this one: a section, kind/name of a connection, or a persona"
// @Success      200  {object}  VersionList
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/config/versions [get]
func versions(store Versioned) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		kind := r.URL.Query().Get("kind")
		if !slices.Contains(configlog.Kinds(), kind) {
			httpjson.WriteError(w, http.StatusBadRequest, "kind must be one of "+strings.Join(configlog.Kinds(), ", "))
			return
		}
		out, err := store.Versions(r.Context(), kind, r.URL.Query().Get("key"))
		if err != nil {
			httpjson.WriteError(w, http.StatusInternalServerError, "failed to read the versions")
			return
		}
		httpjson.WriteJSON(w, http.StatusOK, VersionList{Versions: out})
	}
}

// list handles GET /api/v1/admin/config/changelog.
//
// @Summary      Get config changelog
// @Description  Returns a page of the Change Log, newest first, with the total count: who changed a settings section, a connection, a persona, the platform's description, the agent instructions, the hidden tools or a tool's description, and when. An entry of kind setting, connection or persona names the changed fields in fields, a key its schema does not have as "other fields", and holds no value.
// @Tags         Config
// @Produce      json
// @Param        kind    query  string  false  "Only entries of this kind"  Enums(platform, setting, connection, persona)
// @Param        limit   query  int  false  "Max entries to return (default 50, max 200)"
// @Param        offset  query  int  false  "Pagination offset (default 0)"
// @Success      200  {object}  List
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/config/changelog [get]
func list(store Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		kind := q.Get("kind")
		if kind != "" && !slices.Contains(configlog.Kinds(), kind) {
			httpjson.WriteError(w, http.StatusBadRequest, "kind must be one of "+strings.Join(configlog.Kinds(), ", "))
			return
		}
		limit := min(positive(q.Get("limit"), defaultLimit), maxLimit)
		entries, total, err := store.Changelog(r.Context(), configstore.ChangelogQuery{
			Kind: kind, Limit: limit, Offset: positive(q.Get("offset"), 0),
		})
		if err != nil {
			httpjson.WriteError(w, http.StatusInternalServerError, "failed to load config changelog")
			return
		}
		if entries == nil {
			entries = []configstore.ChangelogEntry{}
		}
		httpjson.WriteJSON(w, http.StatusOK, List{Entries: entries, Total: total})
	}
}

// positive is raw as a number above zero, or def.
func positive(raw string, def int) int {
	if n, err := strconv.Atoi(raw); err == nil && n > 0 {
		return n
	}
	return def
}
