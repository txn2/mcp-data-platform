package formpublishwire

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/approval/apprhttp"
	"github.com/txn2/mcp-data-platform/internal/endpoint/eppreview"
	"github.com/txn2/mcp-data-platform/internal/platform/callrun"
	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

type users struct {
	people []user.User
	err    error
	asked  user.Filter
}

func (u *users) List(_ context.Context, f user.Filter) ([]user.User, int, error) {
	u.asked = f
	if f.Offset >= len(u.people) {
		return nil, len(u.people), u.err
	}
	return u.people[f.Offset:min(f.Offset+f.Limit, len(u.people))], len(u.people), u.err
}

func isAdmin(roles []string) bool { return len(roles) > 0 && roles[0] == "admin" }

// TestApprovers names the administrators to tell: confirmed people whose last
// reported roles make them administrators, never a person without an email.
func TestApprovers(t *testing.T) {
	u := &users{people: []user.User{
		{Email: "a@b.io", Roles: []string{"admin"}}, {Email: "j@b.io", Roles: []string{"analyst"}}, {Roles: []string{"admin"}},
	}}
	assert.Equal(t, []string{"a@b.io"}, Approvers(u, isAdmin)(context.Background()))
	assert.True(t, u.asked.ConfirmedOnly)
	assert.Equal(t, []string{"key@b.io", "A@b.io"}, Approvers(u, isAdmin, "key@b.io", "A@b.io")(context.Background()),
		"a configured address is told, and an address is told once")
	u.err = errors.New("down")
	assert.Equal(t, []string{"key@b.io"}, Approvers(u, isAdmin, "key@b.io")(context.Background()), "the configured addresses survive a failed read")
	assert.Empty(t, Approvers(u, isAdmin)(context.Background()))
	assert.Equal(t, []string{"k@b.io"}, keyAdmins([]platform.APIKeyDef{
		{Email: "k@b.io", Roles: []string{"admin"}}, {Email: "a@b.io", Roles: []string{"analyst"}}, {Roles: []string{"admin"}},
	}, isAdmin))
}

type bridge struct {
	requested []notifydelivery.AccessNotice
	to        [][]string
	decided   []notifydelivery.AccessNotice
	withdrawn []string
}

func (b *bridge) WithdrawApprovalRequest(_ context.Context, id string) {
	b.withdrawn = append(b.withdrawn, id)
}

func (b *bridge) NotifyApprovalRequest(_ context.Context, to []string, a notifydelivery.AccessNotice) {
	b.to, b.requested = append(b.to, to), append(b.requested, a)
}

func (b *bridge) NotifyApprovalDecision(_ context.Context, a notifydelivery.AccessNotice) {
	b.decided = append(b.decided, a)
}

func TestNotifier(t *testing.T) {
	b := &bridge{}
	n := Notifier{Bridge: b}
	r := &approval.Request{
		ID: "apr_1", Purpose: approval.PurposeFormPublic, ScriptName: "intake", Version: 2, RequesterEmail: "j@b.io", Reason: "launch",
		Status: approval.StatusApproved, DecidedBy: "a@b.io", DecisionComment: "looks right",
	}
	n.Requested(context.Background(), r, []string{"a@b.io"})
	n.Decided(context.Background(), r)
	assert.Equal(t, [][]string{{"a@b.io"}}, b.to)
	assert.Equal(t, "version 2 of the form intake for use without signing in", b.requested[0].ItemTitle)
	assert.Equal(t, "launch", b.requested[0].Message)
	assert.Equal(t, "j@b.io", b.decided[0].To)
	assert.Equal(t, "looks right", b.decided[0].Message, "the email says yes itself and quotes the approver")
	assert.Equal(t, approval.StatusApproved, b.decided[0].Status)
	r.DecisionComment = ""
	n.Decided(context.Background(), r)
	assert.Empty(t, b.decided[1].Message)
	r.Status = approval.StatusDenied
	n.Decided(context.Background(), r)
	assert.Equal(t, approval.StatusDenied, b.decided[2].Status)
	r.Status = approval.StatusExpired
	n.Decided(context.Background(), r)
	assert.Contains(t, b.decided[3].Message, "The request expired after 7 days.")
	until := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	r.ExpiresAt = &until
	n.Requested(context.Background(), r, nil)
	assert.Equal(t, until, b.requested[1].Until, "a request that ends says when")
	n.Withdraw(context.Background(), r)
	assert.Equal(t, []string{"apr_1"}, b.withdrawn, "a decided request's unsent notices are withdrawn by its id (#2725)")
}

func TestActorAndOpener(t *testing.T) {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", http.NoBody)
	assert.Nil(t, Actor(isAdmin, func([]string) string { return "" })(r))
	assert.Nil(t, Opener(isAdmin)(r))
	r = r.WithContext(portal.ContextWithUser(r.Context(), &portal.User{UserID: "u1", Email: "a@b.io", Roles: []string{"admin"}, AuthType: "oidc"}))
	a := Actor(isAdmin, func([]string) string { return "admin" })(r)
	assert.Equal(t, approval.Actor{Email: "a@b.io", Admin: true, Persona: "admin", Roles: []string{"admin"}}, *a,
		"the roles a handler version this administrator approves runs with")
	o := Opener(isAdmin)(r)
	assert.Equal(t, "u1", o.UserID)
	assert.True(t, o.Admin)
	pc := middleware.GetPlatformContext(as(isAdmin, func([]string) string { return "admin" })(r))
	assert.Equal(t, []any{"u1", "a@b.io", "admin", []string{"admin"}, true}, []any{pc.UserID, pc.UserEmail, pc.PersonaName, pc.Roles, pc.IsAdmin},
		"whether they may read a file is judged as their own tool calls are")
	out := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", http.NoBody)
	assert.Nil(t, middleware.GetPlatformContext(as(isAdmin, nil)(out)))
}

func TestMountWithoutEndpoints(t *testing.T) {
	p, err := platform.New(platform.WithConfig(&platform.Config{}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	assert.NotPanics(t, func() { Mount(http.NewServeMux(), p, Deps{}) })
}

// TestApprovers_EveryPage reads past the first page of people: an
// administrator who comes after it is asked, and is one (#3600).
type directory struct {
	user.Store
	*users
}

func (d directory) List(ctx context.Context, f user.Filter) ([]user.User, int, error) {
	return d.users.List(ctx, f)
}

// TestApprovers_GivenInThePlatform: an administrator by a role given to them in
// the platform is one, and one set to No access is not.
func TestApprovers_GivenInThePlatform(t *testing.T) {
	now := people.NewResolver(nil)
	now.Set(people.Snapshot{Roles: map[string][]string{"new@b.io": {"admin"}}, NoAccess: map[string]bool{"left@b.io": true}})
	u := &users{people: []user.User{{Email: "left@b.io", Roles: []string{"admin"}}, {Email: "new@b.io"}, {Email: "j@b.io", Roles: []string{"analyst"}}}}
	assert.Equal(t, []string{"new@b.io"}, Approvers(people.SignedIn(directory{users: u}, now), isAdmin)(context.Background()))
}

func TestApprovers_EveryPage(t *testing.T) {
	u := &users{}
	for i := range user.MaxListLimit + 5 {
		u.people = append(u.people, user.User{Email: fmt.Sprintf("p%d@b.io", i), Roles: []string{"analyst"}})
	}
	u.people = append(u.people, user.User{Email: "last@b.io", Roles: []string{"admin"}})
	assert.Equal(t, []string{"last@b.io"}, Approvers(u, isAdmin)(context.Background()))
}

// TestRegister mounts both routes: the preview the script page opens and
// the Approvals queue, each behind the portal's authentication.
func TestRegister(t *testing.T) {
	db, _, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	mux := http.NewServeMux()
	wrapped := 0
	register(mux, Deps{IsAdmin: isAdmin, Wrap: func(h http.Handler) http.Handler { wrapped++; return h }}, routes{
		approvals: &approval.Service{}, previews: &eppreview.Previews{}, db: db, personaOf: func([]string) string { return "" },
	})
	assert.Equal(t, 13, wrapped, "one preview route, seven approval routes and the five of the Approvals pages (#3331, #3332), all behind the portal's authentication")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), http.MethodGet, apprhttp.Prefix, http.NoBody))
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestPersonaName(t *testing.T) {
	assert.Empty(t, personaName(nil)([]string{"x"}))
	reg := persona.NewRegistry()
	_ = reg.Register(&persona.Persona{Name: "analyst", Roles: []string{"analyst"}})
	assert.Equal(t, "analyst", personaName(reg)([]string{"analyst"}))
	assert.Empty(t, personaName(reg)([]string{"nobody"}))
}

// TestRecentCalls reads a held call's recent calls through the tool-call
// handlers' evaluator, and nothing with no handlers wired.
func TestRecentCalls(t *testing.T) {
	assert.Nil(t, recentCalls(nil, nil))
	assert.Nil(t, recentCalls(&callrun.Runtime{}, nil))
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	read := recentCalls(&callrun.Runtime{Evaluator: &callrun.Evaluator{}}, db)
	got, err := read(context.Background(), &approval.Request{SubjectKind: approval.SubjectScriptVersion})
	assert.NoError(t, err)
	assert.Empty(t, got, "a request that is not a call's has no calls")
	mock.ExpectQuery("FROM audit_logs").WillReturnError(errors.New("down"))
	_, err = read(context.Background(), &approval.Request{SubjectKind: approval.SubjectCall, CallTool: "t", CallConnection: "c"})
	assert.Error(t, err)
}

// TestExternal: a person of an external persona, and a caller nobody knows, is
// outside, and reads nothing of who had a request (#3710).
func TestExternal(t *testing.T) {
	reg := persona.NewRegistry()
	require.NoError(t, reg.Register(&persona.Persona{Name: "guest", Roles: []string{"guest"}, External: true}))
	require.NoError(t, reg.Register(&persona.Persona{Name: "staff", Roles: []string{"staff"}}))
	as := func(roles ...string) context.Context {
		return middleware.WithPlatformContext(context.Background(), &middleware.PlatformContext{Roles: roles})
	}
	assert.False(t, external(reg)(as("staff")))
	for name, ctx := range map[string]context.Context{"a guest": as("guest"), "nobody": context.Background()} {
		assert.True(t, external(reg)(ctx), name)
		list, err := changes(external(reg), nil)(ctx, "apr_1")
		require.NoError(t, err)
		assert.Empty(t, list, name)
	}
}
