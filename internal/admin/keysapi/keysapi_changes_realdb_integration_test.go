//go:build integration

package keysapi_test

import (
	"context"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/admin/keysapi"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
)

type detail struct {
	Detail string `json:"detail"`
}

func (p *page) names() []string {
	p.t.Helper()
	var got keysapi.List
	require.Equal(p.t, 200, p.call("GET", "/list", "", "", &got))
	out := []string{}
	for _, k := range got.Keys {
		out = append(out, k.Name)
	}
	return out
}

func TestAChangeThatCannotBeMadeChangesNothing_RealDB(t *testing.T) {
	p := newPage(t)
	p.exec(`INSERT INTO users (email, roles, confirmed, email_verified, last_seen_at) VALUES ('dana@example.com', '["dp_analyst"]', true, true, NOW())`)
	p.exec(`INSERT INTO api_keys (name, key_hash, roles, user_email, contact, expires_at) VALUES
		('shop', 'h1', '["dp_analyst"]', '', 'ops@example.com', NULL), ('hers', 'h2', '["dp_analyst"]', 'dana@example.com', '', NULL),
		('over', 'h3', '["dp_analyst"]', '', '', NOW() - INTERVAL '1 day')`)
	require.NoError(t, p.manager.SyncHashedKeys(context.Background()))
	var before keysapi.Key
	require.Equal(t, 200, p.call("GET", "/shop", "", "", &before))

	many := `"r"`
	for i := range 50 {
		many += `,"r` + strconv.Itoa(i) + `"`
	}
	for body, says := range map[string]string{
		`{"roles":[]}`:                                       "Choose at least one role.",
		`{"persona":"vendors","roles":["dp_x"]}`:             "Choose a persona or roles, not both.",
		`{"persona":"analyst"}`:                              "No role is assigned only to this persona",
		`{"roles":["not a role"]}`:                           "is not a valid role",
		`{"roles":[` + many + `]}`:                           "Choose at most",
		`{"contact":"nobody"}`:                               "not a valid email address",
		`{"ends":"soon"}`:                                    "Choose a date.",
		`{"ends":"2099-01-01","time_zone":"Mars/Base"}`:      "This time zone is not valid.",
		`{"description":"` + strings.Repeat("x", 501) + `"}`: "more than 500 characters",
		`{"description":`:                                    "invalid request body",
	} {
		var got detail
		assert.Equal(t, 400, p.call("PATCH", "/shop", body, "", &got), body)
		assert.Contains(t, got.Detail, says)
	}
	var after keysapi.Key
	require.Equal(t, 200, p.call("GET", "/shop", "", "", &after))
	assert.Equal(t, before, after)

	var got detail
	require.Equal(t, 409, p.call("POST", "/over/replace", "", "", &got))
	assert.Equal(t, "This key has expired. Create a new key.", got.Detail)
	assert.Equal(t, 404, p.call("GET", "/none", "", "", nil))
	assert.Equal(t, 404, p.call("PATCH", "/none", `{"description":"x"}`, "", nil))
	assert.Equal(t, 404, p.call("POST", "/none/replace", "", "", nil))
	assert.Equal(t, 400, p.call("GET", "/shop?f.nothing=1", "", "", nil))

	// Whom to ask about a person's own key is that person, and with no role of
	// its own the key can do what they can.
	var changed keysapi.Changed
	require.Equal(t, 200, p.call("PATCH", "/hers", `{"contact":"ops@example.com","roles":[],"ends":"2099-01-01","time_zone":"America/Los_Angeles"}`, "", &changed))
	assert.Empty(t, changed.Key.Contact)
	assert.Empty(t, changed.Key.Roles)
	assert.Equal(t, 1, changed.Key.Access.Tools)
	assert.Equal(t, "2099-01-02T07:59:59Z", changed.Key.ExpiresAt.UTC().Format("2006-01-02T15:04:05Z"), "the day counts to its end, where the administrator is")
	require.Equal(t, 200, p.call("PATCH", "/shop", `{"persona":"vendors","contact":"new@example.com"}`, "", &changed))
	assert.Equal(t, []string{"dp_vendor"}, changed.Key.Roles)
	assert.Equal(t, "new@example.com", changed.Key.Contact)
}

func TestAChangeIsTakenBackOnlyWhileNothingFollowed_RealDB(t *testing.T) {
	p := newPage(t)
	p.exec(`INSERT INTO api_keys (name, key_hash, roles) VALUES ('shop', 'h1', '["dp_analyst"]'), ('till', 'h2', '["dp_analyst"]')`)
	require.NoError(t, p.manager.SyncHashedKeys(context.Background()))
	change := func(name, text string) string {
		var out keysapi.Changed
		require.Equal(t, 200, p.call("PATCH", "/"+name, `{"description":"`+text+`"}`, "", &out))
		require.NotNil(t, out.Undo)
		return out.Undo.ID
	}
	first := change("shop", "one")
	change("shop", "two")
	require.ErrorIs(t, undotest.Take(p.steps, first, admin), undo.ErrChanged)
	var k keysapi.Key
	require.Equal(t, 200, p.call("GET", "/shop", "", "", &k))
	assert.Equal(t, "two", k.Description)

	step := change("till", "one")
	require.Equal(t, 200, p.call("DELETE", "/till", "", "", nil))
	require.Equal(t, 201, p.call("POST", "", `{"name":"till","roles":["dp_vendor"],"ends":"never","description":"another"}`, "", nil))
	require.ErrorIs(t, undotest.Take(p.steps, step, admin), undo.ErrChanged)
	require.Equal(t, 200, p.call("GET", "/till", "", "", &k))
	assert.Equal(t, []string{"dp_vendor"}, k.Roles, "a key made later under the name is not changed")
}

// The answer of a tool is kept in the conversation, so a key is not made for
// one there, and a tool cannot say for a person that a key is theirs.
func TestAToolIsNotGivenAKey_RealDB(t *testing.T) {
	p := newPage(t)
	p.exec(`INSERT INTO api_keys (name, key_hash, roles) VALUES ('shop', 'h1', '["dp_analyst"]')`)
	p.exec(`UPDATE api_keys SET was_contact = TRUE, contact = 'dana@example.com'`)
	require.NoError(t, p.manager.SyncHashedKeys(context.Background()))
	made, confirmed := `an administrator must create them in the portal, on Admin \u003e Keys`, `An administrator must confirm the key in the portal, on Admin \u003e Keys`
	for path, c := range map[string]struct{ body, says string }{
		"":              {`{"name":"a","roles":["dp_analyst"],"ends":"never"}`, made},
		"/shop/replace": {"", made},
		"/shop/confirm": {"", confirmed},
	} {
		r := httptest.NewRequest("POST", "/api/v1/admin/api-keys"+path, strings.NewReader(c.body))
		w := httptest.NewRecorder()
		p.mux.ServeHTTP(w, r.WithContext(selfcall.MarkTool(r.Context())))
		assert.Equal(t, 403, w.Code, path)
		assert.Contains(t, w.Body.String(), c.says, path)
	}
	assert.Equal(t, []string{"shop", "shop-sync"}, p.names())
	var hash string
	require.NoError(t, p.db.QueryRowContext(context.Background(), `SELECT key_hash FROM api_keys WHERE name = 'shop'`).Scan(&hash))
	assert.Equal(t, "h1", hash)
	var k keysapi.Key
	require.Equal(t, 200, p.call("GET", "/shop", "", "", &k))
	assert.Equal(t, keysapi.AttentionWasContact, k.Attention, "it still has to be looked at")
}

func TestThePersonasAKeyCanBeGiven_RealDB(t *testing.T) {
	p := newPage(t)
	var got []keysapi.PersonaChoice
	require.Equal(t, 200, p.call("GET", "/personas", "", "", &got))
	roles := map[string]string{}
	for _, c := range got {
		roles[c.DisplayName] = c.Role
	}
	assert.Equal(t, map[string]string{"Administrators": "", "Analysts": "", "Shadow": "", "Vendors": "dp_vendor"}, roles,
		"a role that gives a second persona is not one for it")
	assert.Equal(t, "Administrators", got[0].DisplayName)
	assert.Equal(t, keysapi.WhyExternal, got[3].Access.Nothing)
}

// Nothing that the database says reaches the answer.
func TestTheKeysCannotBeReadOrChanged_RealDB(t *testing.T) {
	p := newPage(t)
	p.exec(`ALTER TABLE api_keys RENAME TO api_keys_away`)
	for _, c := range [][3]string{
		{"GET", "/list", ""},
		{"GET", "/shop-sync", ""},
		{"GET", "/name-available?name=new", ""},
		{"POST", "/preview", `{"roles":["dp_admin"]}`},
		{"PATCH", "/shop", `{"description":"x"}`},
		{"DELETE", "/shop", ""},
		{"POST", "/shop/replace", ""},
		{"POST", "/shop/confirm", ""},
	} {
		var got detail
		assert.Equal(t, 500, p.call(c[0], c[1], c[2], "", &got), c)
		assert.NotEmpty(t, got.Detail)
		assert.NotContains(t, got.Detail, "api_keys", c)
	}
}
