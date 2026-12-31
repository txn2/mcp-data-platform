// Package adminlist is what administrators see of all automations: every
// handler (#3402), every endpoint (#3403) and one endpoint's numbers (#3404).
// Its routes stand behind the administrators' sign-in.
package adminlist

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/automation/startable"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
)

// Deps is what the routes read.
type Deps struct {
	DB  *sql.DB
	Now func() time.Time
	// Problems is why handlers cannot start their automation.
	Problems func(ctx context.Context, scripts []string) ([]startable.Problem, error)
	// BaseURL is the address of the portal, which an endpoint's is under.
	BaseURL string
}

type api struct{ Deps }

// Mount serves the routes under prefix.
func Mount(mux *http.ServeMux, prefix string, wrap func(http.Handler) http.Handler, d Deps) {
	a := &api{Deps: d}
	mux.Handle("GET "+prefix+"/handlers/list", wrap(http.HandlerFunc(a.handlers)))
	mux.Handle("GET "+prefix+"/script-endpoints/list", wrap(http.HandlerFunc(a.endpoints)))
	mux.Handle("GET "+prefix+"/script-endpoints/{name}/numbers", wrap(http.HandlerFunc(a.endpoint)))
	mux.Handle("GET "+prefix+"/script-endpoints/automations", wrap(http.HandlerFunc(a.candidates)))
}

// Automation is the automation something starts.
type Automation struct {
	ID          string `json:"id" example:"3f0c6c1e-8f5d-4f7e-9b1a-2f6d1c0a9e55"`
	Name        string `json:"name" example:"weekly-sales-by-store"`
	DisplayName string `json:"display_name" example:"Weekly sales by store"`
	Owner       string `json:"owner" example:"jane@example.com"`

	ownerName string
}

func (a Automation) title() string { return cmp.Or(a.DisplayName, a.Name) }

func (a Automation) names() []string { return []string{a.DisplayName, a.Name} }

func (a Automation) owners() []listquery.Owner {
	return []listquery.Owner{{Address: a.Owner, Name: a.ownerName}}
}

// ownerShown is the owner as the list shows them: their name, or else the
// address.
func (a Automation) ownerShown() string { return cmp.Or(strings.TrimSpace(a.ownerName), a.Owner) }

func (a Automation) ownerKey() []string { return []string{strings.ToLower(a.Owner)} }

func byText(x, y string) int { return strings.Compare(strings.ToLower(x), strings.ToLower(y)) }

// answer writes what was made of a request, or why it was not.
func answer(w http.ResponseWriter, r *http.Request, what string, out any, err error) {
	if refused, ok := errors.AsType[*listquery.RefusedError](err); ok {
		httpjson.WriteError(w, http.StatusBadRequest, refused.Msg)
		return
	}
	if err != nil {
		reqlog.Failed(r, "automations: reading "+what+" failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "The "+what+" could not be loaded. Try again.")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}
