package accessreq

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// TestAskSite: a request made on a site's own address waits on the site's
// owner like any other, for the environment that refused the person (#3535).
func TestAskSite(t *testing.T) {
	ctx := context.Background()
	store, told := &memRequests{}, 0
	given := ""
	d := Deps{
		Store: store, Steps: undo.New(nil),
		Resolve: func(_ context.Context, tt, id string) (Target, error) {
			if tt != TargetSite || id != "s1" {
				return Target{}, ErrNotFound
			}
			return Target{Name: "news", OwnerEmail: "owner@example.com"}, nil
		},
		IsAdmin:     func(*access.User) bool { return false },
		MayGive:     func(_ context.Context, u *access.User, _, _ string) bool { return u.UserID != "sam" },
		NotifyOwner: func(_ context.Context, _ *Request, name string, _ []string) { told++; assert.Equal(t, "news", name) },
		ShareSite: func(_ context.Context, _ undo.Execer, by *access.User, r *Request) (string, func(), error) {
			given = by.Email + " " + r.RequesterEmail + " " + r.Environment
			return "g1", nil, nil
		},
	}
	sam := &access.User{UserID: "sam", Email: "sam@example.com"}
	require.ErrorIs(t, d.AskSite(ctx, sam, "gone", "prod", ""), ErrNotFound)
	require.Error(t, d.AskSite(ctx, sam, "s1", "prod", strings.Repeat("x", maxMessageLen+1)))
	require.NoError(t, d.AskSite(ctx, sam, "s1", "prod", " For the launch. "))
	require.NoError(t, d.AskSite(ctx, sam, "s1", "prod", "again"))
	assert.Equal(t, 1, told, "a request that waits tells nobody twice")
	before, err := d.BeforeSite(ctx, "s1", "sam")
	require.NoError(t, err)
	require.NotNil(t, before.Pending)
	assert.Equal(t, "For the launch.", before.Pending.Message)
	assert.Equal(t, "prod", before.Pending.Environment)
	assert.Equal(t, "/portal/sites/s1", requestLink(*before.Pending))

	f := newFixture()
	f.mux = http.NewServeMux()
	pass := func(h http.Handler) http.Handler { return h }
	Register(f.mux, pass, pass, d)
	approve := "/api/v1/portal/access-requests/" + before.Pending.ID + "/approve"
	w, _ := f.do("sam", http.MethodPost, approve, `{"permission":"viewer"}`)
	assert.Equal(t, http.StatusNotFound, w.Code, "who asked does not answer")
	w, out := f.do("owner", http.MethodPost, approve, `{"permission":"editor"}`)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, out["detail"], "approved as viewer")
	_, _ = f.do("owner", http.MethodPost, approve, `{"permission":"viewer"}`)
	assert.Equal(t, "owner@example.com sam@example.com prod", given)
}
