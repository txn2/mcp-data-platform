package desktop

import (
	"context"
	"errors"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
)

// API serves the computers of a person: to that person, and to an
// administrator.
type API struct {
	// Service is nil where nobody can sign in through a browser. Nobody is
	// signed in to the app there either.
	Service *Service
	// Me is the signed-in person's address and id.
	Me func(r *http.Request) (email, id string)
	// Admin is the administrator who asks.
	Admin func(r *http.Request) string
	// Addresses are all the addresses of the person who has this one.
	Addresses func(email string) []string
	Trail     adminchange.Trail
}

// deviceList is the answer of the routes that list computers.
type deviceList struct {
	Devices []Device `json:"devices"`
}

// Register adds the person's own routes, and the administrator's when there is
// an admin API.
func (a API) Register(mux *http.ServeMux, person, admin func(http.Handler) http.Handler) {
	mux.Handle("GET /api/v1/portal/desktop/devices", person(http.HandlerFunc(a.mine)))
	mux.Handle("DELETE /api/v1/portal/desktop/devices/{id}", person(http.HandlerFunc(a.removeMine)))
	if admin == nil {
		return
	}
	mux.Handle("GET /api/v1/admin/people/{email}/devices", admin(http.HandlerFunc(a.theirs)))
	mux.Handle("DELETE /api/v1/admin/people/{email}/devices/{id}", admin(http.HandlerFunc(a.removeTheirs)))
}

// me is who asks, and false after it answered a request that is nobody's.
func (a API) me(w http.ResponseWriter, r *http.Request) ([]string, bool) {
	who := Listed(a.Me(r))
	if who == "" {
		httpjson.WriteError(w, http.StatusUnauthorized, "Sign in to see your computers.")
		return nil, false
	}
	return a.Addresses(who), true
}

// mine handles GET /api/v1/portal/desktop/devices.
//
// @Summary      List the computers you are signed in on with the desktop app
// @Description  Each computer with its own name for itself, its operating system when the app says it, when you signed in there and when it was last used, the one used last first.
// @Tags         People
// @Produce      json
// @Success      200  {object}  deviceList
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/desktop/devices [get]
func (a API) mine(w http.ResponseWriter, r *http.Request) {
	if emails, ok := a.me(w, r); ok {
		a.list(w, r, emails)
	}
}

// removeMine handles DELETE /api/v1/portal/desktop/devices/{id}.
//
// @Summary      Sign one of your computers out of the desktop app
// @Description  Its sign-in cannot be renewed from then on, and what it has ends within 15 minutes. The other computers and the browsers stay signed in.
// @Tags         People
// @Param        id  path  string  true  "The computer"
// @Success      204
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/desktop/devices/{id} [delete]
func (a API) removeMine(w http.ResponseWriter, r *http.Request) {
	if emails, ok := a.me(w, r); ok {
		_, err := a.remove(r.Context(), r.PathValue("id"), emails)
		a.removed(w, r, err)
	}
}

// theirs handles GET /api/v1/admin/people/{email}/devices.
//
// @Summary      List the computers a person is signed in on with the desktop app
// @Description  As the person sees them, under every address of the person.
// @Tags         People
// @Produce      json
// @Param        email  path      string  true  "An address of the person"
// @Success      200    {object}  deviceList
// @Failure      401    {object}  httpjson.ProblemDetail
// @Failure      403    {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/people/{email}/devices [get]
func (a API) theirs(w http.ResponseWriter, r *http.Request) {
	a.list(w, r, a.Addresses(Listed(r.PathValue("email"), "")))
}

// removeTheirs handles DELETE /api/v1/admin/people/{email}/devices/{id}.
//
// @Summary      Sign a person's computer out of the desktop app
// @Description  Its sign-in cannot be renewed from then on, and what it has ends within 15 minutes. The person can sign in there again. It is recorded in the audit log as people.device_remove.
// @Tags         People
// @Param        email  path  string  true  "An address of the person"
// @Param        id     path  string  true  "The computer"
// @Success      204
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/people/{email}/devices/{id} [delete]
func (a API) removeTheirs(w http.ResponseWriter, r *http.Request) {
	email, id := Listed(r.PathValue("email"), ""), r.PathValue("id")
	device, err := a.remove(r.Context(), id, a.Addresses(email))
	a.Trail.Record(r.Context(), a.Admin(r), "people.device_remove", map[string]any{"person": email, "device_id": id, "device": device.Name, "system": device.System}, err)
	a.removed(w, r, err)
}

func (a API) list(w http.ResponseWriter, r *http.Request, emails []string) {
	out := deviceList{Devices: []Device{}}
	if a.Service != nil {
		found, err := a.Service.Devices(r.Context(), emails...)
		if err != nil {
			a.Service.unavailable(w, r, err)
			return
		}
		out.Devices = found
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func (a API) remove(ctx context.Context, id string, emails []string) (Device, error) {
	if a.Service == nil {
		return Device{}, ErrGone
	}
	return a.Service.Remove(ctx, id, emails...)
}

func (a API) removed(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, ErrGone):
		httpjson.WriteError(w, http.StatusNotFound, "This computer was already removed.")
	default:
		a.Service.unavailable(w, r, err)
	}
}
