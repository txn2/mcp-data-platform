package userkeywire

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/platform/userdir"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

// The user directory the key manager resolves bound keys through is what Wire
// finds a recorder in; a change to its signature must fail here, not leave the
// own-key route quietly unsettled (#2279).
var _ callerRecorder = (*userdir.Handle)(nil)

type fakeRecorder struct{ got []*middleware.UserInfo }

func (f *fakeRecorder) Record(_ context.Context, info *middleware.UserInfo) error {
	f.got = append(f.got, info)
	return nil
}

// settle records the request's caller as the authenticator saw them, and
// nobody for a request with no caller.
func TestSettleRecordsTheRequestsCaller(t *testing.T) {
	rec := &fakeRecorder{}
	bare := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/portal/api-keys", http.NoBody)
	if err := settle(bare, rec); err != nil || len(rec.got) != 0 {
		t.Fatalf("a request with no caller: err %v, recorded %v", err, rec.got)
	}

	ctx := portal.ContextWithUser(context.Background(), &portal.User{
		UserID: "sub-ana", Email: "ana@example.com", AuthType: "oidc", Roles: []string{"analyst"},
	})
	signed := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/portal/api-keys", http.NoBody)
	if err := settle(signed, rec); err != nil {
		t.Fatal(err)
	}
	if len(rec.got) != 1 || rec.got[0].UserID != "sub-ana" || rec.got[0].Email != "ana@example.com" || rec.got[0].AuthType != "oidc" {
		t.Errorf("recorded %+v; want the caller sub-ana / ana@example.com / oidc", rec.got)
	}
}

// A key issued by a sign-in whose address was not verified must not count as
// a verified one (#3561), so only an exact true in the claims does.
func TestVerifiedCaller(t *testing.T) {
	for name, tc := range map[string]struct {
		user *portal.User
		want bool
	}{
		"nobody":     {nil, false},
		"verified":   {&portal.User{Email: "a@example.com", AuthType: "oidc", Claims: map[string]any{"email_verified": true}}, true},
		"unverified": {&portal.User{Email: "a@example.com", AuthType: "oidc", Claims: map[string]any{"email_verified": false}}, false},
		"no claim":   {&portal.User{Email: "a@example.com", AuthType: "oidc"}, false},
	} {
		ctx := context.Background()
		if tc.user != nil {
			ctx = portal.ContextWithUser(ctx, tc.user)
		}
		r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/portal/api-keys", http.NoBody)
		if got := verifiedCaller(r); got != tc.want {
			t.Errorf("%s: verifiedCaller = %v; want %v", name, got, tc.want)
		}
	}
}
