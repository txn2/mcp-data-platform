package accessreq

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/portal/waiting"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// asked is a request whose portal areas are a, as the access gate leaves them.
func asked(a persona.PortalAccess) *http.Request {
	return httptest.NewRequestWithContext(portalperm.WithAccess(context.Background(), a), http.MethodGet, waiting.Route, http.NoBody)
}

func waitingStore() *memRequests {
	at := time.Date(2026, 12, 5, 8, 0, 0, 0, time.UTC)
	return &memRequests{rows: []*Request{
		{ID: "ar1", TargetType: TargetCollection, TargetID: "col_1", RequesterEmail: "lee@example.com", OwnerEmail: "sam@example.com", Status: StatusPending, CreatedAt: at},
		{ID: "ar2", TargetType: TargetAsset, TargetID: "gone", RequesterEmail: "kim@example.com", OwnerEmail: "sam@example.com", Status: StatusPending, CreatedAt: at},
		{ID: "ar3", TargetType: TargetPrompt, TargetID: "p1", RequesterEmail: "kim@example.com", OwnerEmail: "other@example.com", Status: StatusPending, CreatedAt: at},
		{ID: "ar4", TargetType: TargetResource, TargetID: "r1", RequesterEmail: "kim@example.com", OwnerEmail: "sam@example.com", Status: StatusApproved, CreatedAt: at},
	}}
}

func waitingDeps(store Requests) Deps {
	return Deps{
		Store: store,
		Resolve: func(_ context.Context, _, id string) (Target, error) {
			if id == "gone" {
				return Target{}, errors.New("not found")
			}
			return Target{Name: "Q3 forecast"}, nil
		},
		IsAdmin: func(u *access.User) bool { return u != nil && u.Email == "root@example.com" },
	}
}

// TestWaitingSource_IsTheOwnersPendingRequests holds the access-request
// entries (#2907): the pending requests on items the person owns, each naming
// who asks, for what, and where the item is.
func TestWaitingSource_IsTheOwnersPendingRequests(t *testing.T) {
	src := WaitingSource(waitingDeps(waitingStore()))
	assert.Equal(t, waiting.KindAccessRequest, src.Kind())

	got, err := src.Waiting(asked(persona.FullPortalAccess()), &access.User{Email: "sam@example.com"})
	require.NoError(t, err)
	require.Len(t, got, 2)
	byID := map[string]waiting.Entry{}
	for _, e := range got {
		byID[e.ID] = e
	}
	col := byID["ar1"]
	assert.Equal(t, "lee@example.com asks to open Q3 forecast", col.Title)
	assert.Equal(t, "lee@example.com", col.AskedBy)
	assert.Equal(t, &waiting.About{Type: TargetCollection, ID: "col_1", Title: "Q3 forecast"}, col.About)
	assert.Equal(t, "/portal/collections/col_1", col.Link)
	rec, ok := col.Record.(Request)
	require.True(t, ok)
	assert.Equal(t, "Q3 forecast", rec.TargetName)

	gone := byID["ar2"]
	assert.Equal(t, "kim@example.com asks to open an item of yours", gone.Title, "an item that cannot be read is not named")
	assert.Equal(t, "/portal/assets/gone", gone.Link)

	// An administrator answers every request.
	got, err = src.Waiting(asked(persona.FullPortalAccess()), &access.User{Email: "root@example.com"})
	require.NoError(t, err)
	assert.Len(t, got, 3)
}

// TestWaitingSource_RefusedToAnExternalPersona shows an external person no
// request: every route an answer is given through is refused them.
func TestWaitingSource_RefusedToAnExternalPersona(t *testing.T) {
	ext := (&persona.Persona{Name: "client-a", External: true}).PortalPermissions(nil)
	got, err := WaitingSource(waitingDeps(waitingStore())).Waiting(asked(ext), &access.User{Email: "sam@example.com"})
	require.NoError(t, err)
	assert.Empty(t, got)
}

// TestWaitingSource_StoreDown reports a store that cannot be read.
func TestWaitingSource_StoreDown(t *testing.T) {
	_, err := WaitingSource(waitingDeps(brokenRequests{&memRequests{}})).Waiting(asked(persona.FullPortalAccess()), &access.User{Email: "sam@example.com"})
	require.Error(t, err)
}

func TestItemLink(t *testing.T) {
	assert.Equal(t, "/portal/prompts/p1", itemLink(TargetPrompt, "p1"))
	assert.Equal(t, "/portal/resources/r1", itemLink(TargetResource, "r1"))
	assert.Equal(t, "/portal/assets/a1", itemLink(TargetAsset, "a1"))
}
