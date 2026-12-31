package httpauth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/pkg/admin"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// nobody is an authenticator that admits no token.
type nobody struct{}

func (nobody) Authenticate(context.Context) (*middleware.UserInfo, error) { return nil, nil } //nolint:nilnil // nobody

// TestRequirePersona_ARequestServedInProcess is #2086 at the admin API: a
// request the platform-admin connection serves in process is taken as the
// caller it carries, admitted when that caller's roles reach the admin
// persona and refused 403 naming the persona and its roles when not. The
// mock authenticator is never asked: the request has no token.
func TestRequirePersona_ARequestServedInProcess(t *testing.T) {
	reg := persona.NewRegistry()
	require.NoError(t, reg.Register(&persona.Persona{Name: "admin", Roles: []string{"admin"}}))
	require.NoError(t, reg.Register(&persona.Persona{Name: "analyst", Roles: []string{"analyst"}}))
	var served *admin.User
	next := admin.NewPlatformAuthenticator(nobody{}, "admin", reg)
	h := admin.RequirePersona(AdminSelfCalls(next, reg, "admin"))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		served = admin.GetUser(r.Context())
		w.WriteHeader(http.StatusNoContent)
	}))
	serve := func(roles ...string) *httptest.ResponseRecorder {
		served = nil
		ctx := selfcall.With(context.Background(), mcpcontext.Caller{UserID: "script:s", Email: "owner@example.com", Roles: roles})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/", http.NoBody))
		return rec
	}

	rec := serve("admin")
	assert.Equal(t, http.StatusNoContent, rec.Code)
	require.NotNil(t, served)
	assert.Equal(t, admin.User{UserID: "script:s", Email: "owner@example.com", Roles: []string{"admin"}}, *served)

	rec = serve("analyst")
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Nil(t, served)
	assert.Contains(t, rec.Body.String(), `the admin API requires the persona \"admin\", which the roles [admin] reach; script:s presents [analyst]`)
}

// TestAdminSelfCalls_OtherRequestsAreTheWrappedAuthenticators: a request not
// served in process is answered by the authenticator it wraps.
func TestAdminSelfCalls_OtherRequestsAreTheWrappedAuthenticators(t *testing.T) {
	reg := persona.NewRegistry()
	u, err := AdminSelfCalls(admin.NewPlatformAuthenticator(nobody{}, "admin", reg), reg, "admin").
		Authenticate(httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", http.NoBody))
	assert.NoError(t, err)
	assert.Nil(t, u)
}

// TestAdminSelfCalls_OneOfSeveralPersonas is #3732: the caller is admitted
// when one of the personas it holds is the admin persona, and never because a
// persona's name holds the admin persona's or because an external persona is
// named as the admin persona is.
func TestAdminSelfCalls_OneOfSeveralPersonas(t *testing.T) {
	admins := &persona.Persona{Name: "admin", Roles: []string{"dp_admin"}, Priority: 10}
	finance := &persona.Persona{Name: "finance", Roles: []string{"dp_finance"}, Priority: 20}
	analyst := &persona.Persona{Name: "analyst", Roles: []string{"dp_analyst"}, Priority: 5}
	cases := []struct {
		name     string
		personas []*persona.Persona
		combine  string
		admin    string
		roles    []string
		admitted bool
	}{
		{"the admin persona and another", []*persona.Persona{admins, finance}, persona.CombineAll, "admin", []string{"dp_admin", "dp_finance"}, true},
		{"the admin persona named second", []*persona.Persona{admins, finance}, persona.CombineAll, "admin", []string{"dp_finance", "dp_admin"}, true},
		{"a second persona an administrator assigned", []*persona.Persona{admins, finance}, persona.CombinePriority, "admin", []string{"dp_admin", persona.AssignedRole("finance")}, true},
		{"the admin persona an administrator assigned", []*persona.Persona{admins, finance}, persona.CombinePriority, "admin", []string{"dp_finance", persona.AssignedRole("admin")}, true},
		{"two personas, neither the admin persona", []*persona.Persona{admins, finance, analyst}, persona.CombineAll, "admin", []string{"dp_finance", "dp_analyst"}, false},
		{"the admin persona taken away", []*persona.Persona{admins, finance}, persona.CombineAll, "admin", []string{"dp_finance"}, false},
		{"a name the admin persona's opens", []*persona.Persona{admins, {Name: "admin2", Roles: []string{"dp_admin2"}}, finance}, persona.CombineAll, "admin", []string{"dp_admin2", "dp_finance"}, false},
		{"a name the admin persona's ends", []*persona.Persona{admins, {Name: "data-admin", Roles: []string{"dp_data"}}, finance}, persona.CombineAll, "admin", []string{"dp_data", "dp_finance"}, false},
		{"an external persona named as the admin persona", []*persona.Persona{{Name: "admin", Roles: []string{"dp_partner"}, External: true}}, persona.CombineAll, "admin", []string{"dp_partner"}, false},
		{"no admin persona named", []*persona.Persona{admins, finance}, persona.CombineAll, "", []string{"dp_admin", "dp_finance"}, false},
		{"no roles", []*persona.Persona{admins, finance}, persona.CombineAll, "admin", nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reg := persona.NewRegistry()
			for _, p := range tc.personas {
				require.NoError(t, reg.Register(p))
			}
			reg.SetCombine(tc.combine)
			ctx := selfcall.With(context.Background(), mcpcontext.Caller{UserID: "script:s", Email: "owner@example.com", Roles: tc.roles})

			u, err := AdminSelfCalls(nil, reg, tc.admin).Authenticate(httptest.NewRequestWithContext(ctx, http.MethodGet, "/", http.NoBody))
			if tc.admitted {
				require.NoError(t, err)
				assert.Equal(t, &admin.User{UserID: "script:s", Email: "owner@example.com", Roles: tc.roles}, u)
				return
			}
			assert.Nil(t, u)
			var refused *selfcall.PersonaError
			require.ErrorAs(t, err, &refused)
			assert.Equal(t, tc.admin, refused.Persona)
			assert.Equal(t, tc.roles, refused.Has)
		})
	}
}
