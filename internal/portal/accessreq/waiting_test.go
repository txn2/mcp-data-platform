package accessreq

import (
	"context"
	"fmt"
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
		{ID: "ar1", TargetType: TargetCollection, TargetID: "col_1", TargetName: "Q3 forecast", RequesterEmail: "lee@example.com", OwnerEmail: "sam@example.com", Status: StatusPending, CreatedAt: at},
		{ID: "ar2", TargetType: TargetAsset, TargetID: "gone", Gone: true, RequesterEmail: "kim@example.com", OwnerEmail: "sam@example.com", Status: StatusPending, CreatedAt: at},
		{ID: "ar3", TargetType: TargetPrompt, TargetID: "p1", RequesterEmail: "kim@example.com", OwnerEmail: "other@example.com", Status: StatusPending, CreatedAt: at},
		{ID: "ar4", TargetType: TargetResource, TargetID: "r1", RequesterEmail: "kim@example.com", OwnerEmail: "sam@example.com", Status: StatusApproved, CreatedAt: at},
	}}
}

func waitingDeps(store Requests) Deps {
	return Deps{
		Store:   store,
		IsAdmin: func(u *access.User) bool { return u != nil && u.Email == "root@example.com" },
	}
}

// TestWaitingSource_IsTheOwnersPendingRequests holds the access-request
// entries (#2907): the pending requests on items the person owns, each naming
// who asks, for what, and where the item is.
func TestWaitingSource_IsTheOwnersPendingRequests(t *testing.T) {
	src := WaitingSource(waitingDeps(waitingStore()))
	assert.Equal(t, waiting.KindAccessRequest, src.Kind())

	got, err := entriesOf(src.Waiting(asked(persona.FullPortalAccess()), &access.User{Email: "sam@example.com"}, waiting.DefaultLimit))
	require.NoError(t, err)
	require.Len(t, got, 2)
	byID := map[string]waiting.Entry{}
	for _, e := range got {
		byID[e.ID] = e
	}
	col := byID["ar1"]
	assert.Equal(t, "lee@example.com requests access to Q3 forecast", col.Title)
	assert.Equal(t, "lee@example.com", col.AskedBy)
	assert.Equal(t, &waiting.About{Type: TargetCollection, ID: "col_1", Title: "Q3 forecast"}, col.About)
	assert.Equal(t, "/portal/collections/col_1", col.Link)
	rec, ok := col.Record.(Request)
	require.True(t, ok)
	assert.Equal(t, "Q3 forecast", rec.TargetName)

	gone := byID["ar2"]
	assert.Equal(t, "kim@example.com requests access to one of your items", gone.Title, "an item that cannot be read is not named")
	assert.Equal(t, "/portal/assets/gone", gone.Link)

	// An administrator answers every request.
	got, err = entriesOf(src.Waiting(asked(persona.FullPortalAccess()), &access.User{Email: "root@example.com"}, waiting.DefaultLimit))
	require.NoError(t, err)
	assert.Len(t, got, 3)
}

// TestWaitingSource_RefusedToAnExternalPersona shows an external person no
// request: every route an answer is given through is refused them.
func TestWaitingSource_RefusedToAnExternalPersona(t *testing.T) {
	ext := (&persona.Persona{Name: "client-a", External: true}).PortalPermissions(nil)
	got, err := entriesOf(WaitingSource(waitingDeps(waitingStore())).Waiting(asked(ext), &access.User{Email: "sam@example.com"}, waiting.DefaultLimit))
	require.NoError(t, err)
	assert.Empty(t, got)
}

// TestWaitingSource_StoreDown reports a store that cannot be read, and files
// that cannot.
func TestWaitingSource_StoreDown(t *testing.T) {
	d := waitingDeps(waitingStore())
	d.Files = func(context.Context, *access.User) ([]string, error) { return nil, errDown }
	_, err := WaitingSource(d).Waiting(asked(persona.FullPortalAccess()), &access.User{Email: "sam@example.com"}, waiting.DefaultLimit)
	require.ErrorIs(t, err, errDown)
	_, err = WaitingSource(waitingDeps(brokenRequests{&memRequests{}})).Waiting(asked(persona.FullPortalAccess()), &access.User{Email: "sam@example.com"}, waiting.DefaultLimit)
	require.Error(t, err)
}

// TestTitle is a request in a line, for each thing one can be for.
func TestTitle(t *testing.T) {
	for want, r := range map[string]Request{
		"a@example.com requests edit access to Totals":    {TargetType: TargetAsset, TargetName: "Totals", Wanted: WantEdit},
		"a@example.com requests access to the portal":     {TargetType: TargetPortal},
		"a@example.com requests more access":              {TargetType: TargetPortal, Wanted: WantMore},
		"a@example.com requests access to Scratch tables": {TargetType: TargetSection, TargetName: "Scratch tables"},
	} {
		r.RequesterEmail = "a@example.com"
		assert.Equal(t, want, title(r))
	}
}

// entriesOf is what a source lists, once its number was checked against it.
func entriesOf(found waiting.Found, err error) ([]waiting.Entry, error) {
	if err == nil && found.Total != len(found.Entries) {
		return nil, fmt.Errorf("a source lists %d entries and counts %d", len(found.Entries), found.Total)
	}
	return found.Entries, err
}

func TestItemLink(t *testing.T) {
	assert.Equal(t, "/portal/prompts/p1", itemLink(TargetPrompt, "p1"))
	assert.Equal(t, "/portal/resources/r1", itemLink(TargetResource, "r1"))
	assert.Equal(t, "/portal/assets/a1", itemLink(TargetAsset, "a1"))
}
