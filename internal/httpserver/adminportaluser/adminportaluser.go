// Package adminportaluser lets the lists shared with the portal know which
// administrator asks, so an administrator's list shows the projects they can
// open (#3461, #3490).
package adminportaluser

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/pkg/admin"
)

// Behind is auth with the administrator it let through set as the portal's
// caller too.
func Behind(auth func(http.Handler) http.Handler) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return auth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if u := admin.GetUser(r.Context()); u != nil {
				r = r.WithContext(access.ContextWithUser(r.Context(), &access.User{
					UserID: u.UserID, Email: u.Email, Roles: u.Roles, FromCookie: u.FromCookie,
				}))
			}
			next.ServeHTTP(w, r)
		}))
	}
}
