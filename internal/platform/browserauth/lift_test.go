package browserauth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// fakeCookieResolver stands in for *browsersession.Authenticator so the
// browser-auth middleware can be exercised without minting a signed cookie.
type fakeCookieResolver struct {
	info *middleware.UserInfo
	err  error
}

func (f fakeCookieResolver) AuthenticateHTTP(_ *http.Request) (*middleware.UserInfo, error) {
	return f.info, f.err
}

// TestLift verifies the middleware lifts a resolved
// cookie user onto the context and otherwise leaves it untouched.
func TestLift(t *testing.T) {
	cases := []struct {
		name     string
		resolver CookieResolver
		wantUser bool
	}{
		{"cookie resolves user", fakeCookieResolver{info: &middleware.UserInfo{UserID: "u1"}}, true},
		{"no cookie", fakeCookieResolver{}, false},
		{"resolver error", fakeCookieResolver{err: errors.New("no cookie")}, false},
		{"nil resolver", nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got *middleware.UserInfo
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got = middleware.GetPreAuthenticatedUser(r.Context())
				w.WriteHeader(http.StatusOK)
			})
			h := Lift(tc.resolver)(next)
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/observability/query", http.NoBody))

			if tc.wantUser && got == nil {
				t.Fatal("expected pre-authenticated user on context, got none")
			}
			if !tc.wantUser && got != nil {
				t.Fatalf("expected no pre-authenticated user, got %+v", got)
			}
			if rr.Code != http.StatusOK {
				t.Fatalf("next handler not reached: status %d", rr.Code)
			}
		})
	}
}
