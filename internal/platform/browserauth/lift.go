package browserauth

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// CookieResolver resolves a portal session cookie to a user.
// *browsersession.Authenticator is one.
type CookieResolver interface {
	AuthenticateHTTP(r *http.Request) (*middleware.UserInfo, error)
}

// Lift puts the user a session cookie names onto the request's context as a
// pre-authenticated user. A nil resolver or an absent or invalid cookie leaves
// the context unchanged: it never rejects, so whatever reads the user after it
// still takes a token and answers 401 and 403.
func Lift(cookies CookieResolver) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			if cookies != nil {
				if info, err := cookies.AuthenticateHTTP(r); err == nil && info != nil {
					ctx = middleware.WithPreAuthenticatedUser(ctx, info)
				}
			}
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
