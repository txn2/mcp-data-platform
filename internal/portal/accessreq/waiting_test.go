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
	"github.com/txn2/mcp-data-platform/internal/waitson"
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

	assert.Equal(t, waitson.ByName(waitson.Owner, TargetCollection, "sam@example.com"), *col.WaitsOn)
}

// TestWaitingSource_AnAdministratorIsNotAskedForAnOwner is #3600: what an owner
// can answer waits on the owner alone. The administrators' queue is what no
// owner can.
func TestWaitingSource_AnAdministratorIsNotAskedForAnOwner(t *testing.T) {
	store := waitingStore()
	at := store.rows[0].CreatedAt
	pending := func(id, kind, target, owner string) *Request {
		return &Request{ID: id, TargetType: kind, TargetID: target, RequesterEmail: "kim@example.com", OwnerEmail: owner, owner: owner, Status: StatusPending, CreatedAt: at}
	}
	for _, r := range store.rows {
		r.owner = r.OwnerEmail
	}
	store.rows = append(store.rows,
		pending("ar5", TargetAsset, "a5", "gone@example.com"), pending("ar6", TargetPortal, "portal", ""), pending("ar7", TargetSection, "scratch", ""),
		pending("ar8", TargetResource, "led", "gone@example.com"), pending("ar9", TargetResource, "alone", "gone@example.com"),
		pending("ar10", TargetResource, "unread", "gone@example.com"), pending("ar11", TargetAsset, "a11", "root@example.com"))
	d := waitingDeps(store)
	d.Left = func(email string) bool { return email == "gone@example.com" }
	d.Resolve = func(_ context.Context, _, id string) (Target, error) {
		switch id {
		case "led":
			return Target{OwnerEmail: "gone@example.com", OwnerOut: true, Others: []string{"lead@example.com"}}, nil
		case "unread":
			return Target{}, errDown
		}
		return Target{OwnerEmail: "gone@example.com", OwnerOut: true}, nil
	}
	root := &access.User{Email: "root@example.com"}
	found, err := WaitingSource(d).Waiting(asked(persona.FullPortalAccess()), root, 2)
	require.NoError(t, err)
	assert.Equal(t, 1, found.Total, "their own item's")
	assert.Equal(t, "ar11", found.Entries[0].ID)
	require.Len(t, found.Queues, 1)
	q := found.Queues[0]
	assert.Equal(t, []any{waitson.Administrators, 4}, []any{q.Name, q.Total})
	require.Len(t, q.Entries, 2, "at most as many as were asked for")
	assert.Equal(t, []string{"ar5", "ar6"}, []string{q.Entries[0].ID, q.Entries[1].ID})
	assert.Equal(t, waitson.InQueue(), *q.Entries[0].WaitsOn)

	found, err = WaitingSource(d).Waiting(asked(persona.FullPortalAccess()), &access.User{Email: "sam@example.com"}, 2)
	require.NoError(t, err)
	assert.Empty(t, found.Queues, "a member has no queue")

	d.Store = &failsForAll{store}
	_, err = WaitingSource(d).Waiting(asked(persona.FullPortalAccess()), root, 2)
	require.ErrorIs(t, err, errDown)
}

// failsForAll cannot list every request, and lists an owner's.
type failsForAll struct{ *memRequests }

func (f *failsForAll) ListForOwner(ctx context.Context, by ListFilter) ([]Request, int, error) {
	if by.All {
		return nil, 0, errDown
	}
	return f.memRequests.ListForOwner(ctx, by)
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
	assert.Equal(t, "file", nounOf(TargetResource))
}
