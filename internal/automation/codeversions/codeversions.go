// Package codeversions is the versions of an automation's code as its page
// shows them (#3418) and the libraries it loads (#3422): the list with what
// each version changed, one version beside another, going back to one, taking a
// newer version of a library, and who loads a library.
//
// Everyone signed in reads an automation's code and its versions. Saving is its
// owner's and an administrator's, through the one route every save of code
// takes.
package codeversions

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/txn2/mcp-data-platform/internal/application/appenv"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

const (
	maxBody     = 16 << 10
	errNotFound = "script not found"
)

// Save is a save of the automation's code. Params nil leaves its form as it is.
type Save struct {
	Source  string
	Params  []script.Param
	Summary string
	Agreed  bool
}

// Deps is what the routes read.
type Deps struct {
	DB *sql.DB
	// Caller is the signed-in person, nil for nobody.
	Caller func(*http.Request) *Caller
	// Environments lists the environments of the application that holds an
	// automation, with the version each runs.
	Environments appenv.Lister
	// Save saves the code of the automation in the path for its owner or an
	// administrator, writing the answer or the refusal itself.
	Save func(w http.ResponseWriter, r *http.Request, s Save)
	// Vendors is the vendors' libraries as the caller sees them, nil where no
	// vendor publishes any.
	Vendors Vendors
}

// Caller is who asks.
type Caller struct {
	Email string
	Admin bool
}

type api struct{ Deps }

// Mount serves the routes.
func Mount(mux *http.ServeMux, wrap func(http.Handler) http.Handler, d Deps) {
	a := &api{Deps: d}
	mux.Handle("GET /api/v1/portal/scripts/{id}/versions/list", wrap(a.on(a.list)))
	mux.Handle("GET /api/v1/portal/scripts/{id}/versions/{version}", wrap(a.on(a.one)))
	mux.Handle("POST /api/v1/portal/scripts/{id}/versions/{version}/restore", wrap(a.on(a.restore)))
	mux.Handle("GET /api/v1/portal/scripts/{id}/libraries", wrap(a.on(a.libraries)))
	mux.Handle("GET /api/v1/portal/scripts/{id}/libraries/changes", wrap(a.on(a.changes)))
	mux.Handle("POST /api/v1/portal/scripts/{id}/libraries/use", wrap(a.on(a.take)))
	mux.Handle("GET /api/v1/portal/scripts/{id}/used-by/list", wrap(a.on(a.usedBy)))
}

// automation is the row the routes start from.
type automation struct {
	id, name, source string
	version          int
	library          bool
	// released is the version the application's release holds, 0 for none, and
	// owned that the caller is the owner or an administrator.
	released int
	owned    bool
}

// on reads the automation of the path before fn answers.
func (a *api) on(fn func(http.ResponseWriter, *http.Request, *automation)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := a.Caller(r)
		if c == nil {
			httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		au := &automation{id: r.PathValue("id")}
		err, owner := sql.ErrNoRows, script.Script{}
		if uuid.Validate(au.id) == nil {
			err = a.DB.QueryRowContext(r.Context(), `SELECT name, source_code, version, library, COALESCE(released_version, 0), owner_email FROM scripts WHERE id = $1::uuid`, au.id).
				Scan(&au.name, &au.source, &au.version, &au.library, &au.released, &owner.OwnerEmail)
		}
		if errors.Is(err, sql.ErrNoRows) {
			httpjson.WriteError(w, http.StatusNotFound, errNotFound)
			return
		}
		if err != nil {
			a.fail(w, r, fmt.Errorf("reading the automation: %w", err))
			return
		}
		au.owned = c.Admin || owner.OwnedBy(c.Email)
		fn(w, r, au)
	})
}

func (*api) fail(w http.ResponseWriter, r *http.Request, err error) {
	if refused, ok := errors.AsType[*listquery.RefusedError](err); ok {
		httpjson.WriteError(w, http.StatusBadRequest, refused.Msg)
		return
	}
	reqlog.Failed(r, "automation versions: reading failed", err)
	httpjson.WriteError(w, http.StatusInternalServerError, "This part could not be loaded. Try again.")
}

// Agreement is what the person who saves says of the change.
type Agreement struct {
	// ChangeSummary is what the automation then does differently, up to 500
	// characters. Without one it says which version was taken.
	ChangeSummary string `json:"change_summary,omitempty" example:"It is version 7 again."`
	// UserAgreed is that the person agrees to that. A save with other results
	// is answered 409 with the differences until it is set.
	UserAgreed bool `json:"user_agreed,omitempty"`
}

// decode reads a body that can be left out.
func decode(w http.ResponseWriter, r *http.Request, into any) bool {
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(into)
	if err == nil || errors.Is(err, io.EOF) {
		return true
	}
	httpjson.WriteError(w, http.StatusBadRequest, "invalid request body")
	return false
}

// Vendors is what is known of the libraries that vendors publish.
type Vendors interface {
	// Versions is the versions of the library, newest first, and whether the
	// caller sees the catalog it is in and one of its connections is trusted
	// now. A caller who does not see it gets none.
	Versions(ctx context.Context, name string) (VendorLibrary, error)
	// Source is the code of one version, for a caller who sees the catalog or
	// for the version an automation they read already loads.
	Source(ctx context.Context, name string, version int) (string, error)
}

// VendorLibrary is a vendor's library.
type VendorLibrary struct {
	Vendor   string
	Seen     bool
	Trusted  bool
	Versions []VendorVersion
}

// VendorVersion is one version of a vendor's library.
type VendorVersion struct {
	Version     int
	Description string
	At          time.Time
}
