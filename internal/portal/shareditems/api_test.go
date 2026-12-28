package shareditems

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// lister answers nothing shared, and keeps what it was asked.
type lister struct {
	asked *Asked
	err   error
}

func (l *lister) List(_ context.Context, in Asked) ([]Item, error) {
	l.asked = &in
	return []Item{}, l.err
}

func get(t *testing.T, l *lister, user *access.User, may persona.PortalAccess, query string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	Mount(l)(mux, access.New(access.Config{PortalPermissions: func([]string) persona.PortalAccess { return may }}))
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, Route+query, http.NoBody)
	if user != nil {
		r = r.WithContext(access.ContextWithUser(r.Context(), user))
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

var (
	lee    = &access.User{UserID: "lee", Email: "lee@example.com"}
	yes    = true
	no     = false
	member = persona.PortalAccess{Resources: persona.PortalOwn, Prompts: &yes}
)

func TestList_AsksForTheSignedInPerson(t *testing.T) {
	l := &lister{}
	w := get(t, l, lee, member, "?kind=prompt&kind=asset&unopened=true&limit=5")
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"items":[]}`, w.Body.String())
	assert.Equal(t, "lee@example.com", l.asked.Reach.Owner.Email)
	assert.False(t, l.asked.Reach.External)
	assert.Equal(t, "lee", l.asked.Key)
	assert.Equal(t, []string{kindAsset, kindPrompt}, l.asked.Kinds)
	assert.True(t, l.asked.Unopened)
	assert.Equal(t, 5, l.asked.Limit)
}

// A kind the person's portal does not have is not read, also when they ask.
func TestList_LeavesOutWhatTheirPortalDoesNotHave(t *testing.T) {
	for name, c := range map[string]struct {
		may   persona.PortalAccess
		query string
		want  []string
	}{
		"everything":             {member, "", Kinds},
		"from outside":           {persona.PortalAccess{External: true, Resources: persona.PortalOwn, Prompts: &yes}, "", []string{kindAsset, kindCollection, kindFile}},
		"from outside, by name":  {persona.PortalAccess{External: true, Prompts: &yes}, "?kind=prompt", []string{}},
		"no prompts, no files":   {persona.PortalAccess{Resources: persona.PortalNone, Prompts: &no}, "", []string{kindAsset, kindCollection}},
		"files are off, by name": {persona.PortalAccess{Resources: persona.PortalNone}, "?kind=file", []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			l := &lister{}
			require.Equal(t, http.StatusOK, get(t, l, lee, c.may, c.query).Code)
			assert.Equal(t, c.want, l.asked.Kinds)
			assert.Equal(t, c.may.External, l.asked.Reach.External)
		})
	}
}

func TestList_Refuses(t *testing.T) {
	l := &lister{}
	assert.Equal(t, http.StatusUnauthorized, get(t, l, nil, member, "").Code)
	assert.Equal(t, http.StatusBadRequest, get(t, l, lee, member, "?kind=site").Code)
	assert.Equal(t, http.StatusBadRequest, get(t, l, lee, member, "?unopened=maybe").Code)
	assert.Nil(t, l.asked, "nothing was read")

	l.err = errors.New("secret of the database")
	w := get(t, l, lee, member, "")
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.NotContains(t, w.Body.String(), "secret")
}
