package viewsapi

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/views"
)

// broken answers the parts of the list of views that are read beside it.
type broken struct {
	*fakeStore
	names, requests error
}

func (b broken) OwnerNames(ctx context.Context, of []views.View) (map[string]string, error) {
	if b.names != nil {
		return nil, b.names
	}
	return b.fakeStore.OwnerNames(ctx, of)
}

func (b broken) Requests(ctx context.Context, r *portaldomain.Reach, all []*views.View) ([]views.ListRequest, error) {
	if b.requests != nil {
		return nil, b.requests
	}
	return plainLists{}.Requests(ctx, r, all)
}

func (broken) Prepare(context.Context, *portaldomain.Reach, *views.View) error { return nil }

// A part that cannot be read is not left out of the answer in silence.
func TestTheListOfViewsThatCannotBeRead(t *testing.T) {
	unread := newStore()
	unread.err = errBoom
	noStar := func(context.Context, *access.User) (map[string]bool, error) { return nil, errBoom }
	for name, tc := range map[string]struct {
		store broken
		stars func(context.Context, *access.User) (map[string]bool, error)
	}{
		"views": {broken{fakeStore: unread}, noStars}, "stars": {broken{fakeStore: newStore()}, noStar},
		"names": {broken{fakeStore: newStore(), names: errBoom}, noStars}, "requests": {broken{fakeStore: newStore(), requests: errBoom}, noStars},
	} {
		mux := http.NewServeMux()
		Mount(Config{Store: tc.store, Lists: tc.store, Stars: tc.stars, Shares: fakeShares{}})(mux, access.New(access.Config{}))
		rec := call(mux, owner, http.MethodGet, "/api/v1/portal/views/list", "")
		assert.Equal(t, http.StatusInternalServerError, rec.Code, name)
		assert.Contains(t, rec.Body.String(), "the view could not be loaded", name)
		assert.NotContains(t, rec.Body.String(), "boom", name)
		if name == "requests" {
			assert.Equal(t, http.StatusInternalServerError, call(mux, owner, http.MethodGet, "/api/v1/portal/views/v1", "").Code)
		}
	}
}

// The owner sees how many people and personas a view is for, and that it is
// for everyone.
func TestTheAudienceOfAView(t *testing.T) {
	store := newStore()
	store.views["v1"].Shares = slices.Concat(store.shares["v1"], []views.Share{{ID: "s4", SharedWithPersona: "finance"}, {ID: "s5", Everyone: true}})
	rec := call(newServer(t, store, &fakeAssets{}, Config{}), owner, http.MethodGet, "/api/v1/portal/views/list", "")
	require.Equal(t, http.StatusOK, rec.Code)
	var page Page
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page))
	assert.Equal(t, &SharedWith{People: 3, Personas: 1, Everyone: true}, page.Items[0].SharedWith)
}

// refusing refuses every definition with its own sentence.
type refusing struct{ plainLists }

func (refusing) Prepare(context.Context, *portaldomain.Reach, *views.View) error {
	return &listquery.RefusedError{Msg: "this list has no filter \"color\""}
}

func TestAListThatIsNoneIsRefusedInWords(t *testing.T) {
	store := newStore()
	mux := http.NewServeMux()
	Mount(Config{Store: store, Lists: refusing{}, Stars: noStars, Shares: fakeShares{}})(mux, access.New(access.Config{}))
	body := `{"name":"Red","list":{"filters":{"color":["red"]}}}`
	for method, path := range map[string]string{http.MethodPatch: "/api/v1/portal/views/v1", http.MethodPost: "/api/v1/portal/views"} {
		rec := call(mux, owner, method, path, body)
		assert.Equal(t, http.StatusBadRequest, rec.Code, method)
		assert.Contains(t, rec.Body.String(), "this list has no filter", method)
	}
	assert.Nil(t, store.updated)
	assert.NotContains(t, store.views, "v-new")
}
