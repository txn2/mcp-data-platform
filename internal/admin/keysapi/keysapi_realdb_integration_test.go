//go:build integration

package keysapi_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/admin/keysapi"
	"github.com/txn2/mcp-data-platform/internal/admin/personaaccess"
	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/apikeyissue"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/platform/apikeystore"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
	"github.com/txn2/mcp-data-platform/pkg/auth"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

const admin = "admin@example.com"

type principals struct{}

func (principals) BoundPrincipal(_ context.Context, email string) (*auth.BoundPrincipal, error) {
	if email != "dana@example.com" {
		return nil, auth.ErrNoBoundPrincipal
	}
	return &auth.BoundPrincipal{Subject: "s-dana", Email: email, Roles: []string{"dp_analyst"}}, nil
}

type audited struct {
	mu   sync.Mutex
	rows []middleware.AuditEvent
}

func (a *audited) Log(_ context.Context, ev middleware.AuditEvent) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.rows = append(a.rows, ev)
	return nil
}

type page struct {
	t       *testing.T
	db      *sql.DB
	mux     *http.ServeMux
	steps   *undo.Steps
	manager *auth.APIKeyAuthenticator
	audit   *audited
	people  *people.Service
}

func newPage(t *testing.T) *page {
	t.Helper()
	db := testdb.New(t)
	ctx := context.Background()
	reg := persona.NewRegistry()
	for _, p := range []*persona.Persona{
		{Name: "admin", DisplayName: "Administrators", Roles: []string{"dp_admin"}, Priority: 100, Tools: persona.ToolRules{Allow: []string{"*"}}, Connections: persona.ConnectionRules{Allow: []string{"*"}}},
		{Name: "analyst", DisplayName: "Analysts", Roles: []string{"dp_analyst"}, Tools: persona.ToolRules{Allow: []string{"trino_*"}}, Connections: persona.ConnectionRules{Allow: []string{"warehouse"}}},
		{Name: "shadow", DisplayName: "Shadow", Roles: []string{"dp_analyst", "dp_admin"}},
		{Name: "vendors", DisplayName: "Vendors", Roles: []string{"dp_vendor"}, External: true},
	} {
		require.NoError(t, reg.Register(p))
	}
	resolver := people.NewResolver(people.NewStore(db))
	require.NoError(t, resolver.Reload(ctx))
	svc := &people.Service{Store: people.NewStore(db), Resolver: resolver, Registry: reg, AdminPersona: "admin"}
	store := apikeystore.NewPostgres(db)
	manager := auth.NewAPIKeyAuthenticator(auth.APIKeyConfig{Keys: []auth.APIKey{{Key: "file-secret", Name: "shop-sync", Roles: []string{"dp_analyst"}}}})
	manager.SetHashedKeySource(store)
	manager.SetPrincipalSource(principals{})
	log := &audited{}
	steps := undo.New(db)
	out := &page{t: t, db: db, mux: http.NewServeMux(), steps: steps, manager: manager, audit: log, people: svc}
	keysapi.Register(out.mux, func(h http.Handler) http.Handler { return h }, keysapi.Config{
		Held: manager.ListKeys, Store: store, People: svc, Personas: reg, AdminPersona: "admin",
		Issuer:  &apikeyissue.Issuer{Manager: manager, Store: store, Principals: principals{}},
		Changed: func(ctx context.Context) { _ = manager.SyncHashedKeys(ctx) },
		Inventory: func(context.Context) personaaccess.Inventory {
			return personaaccess.Inventory{
				Tools:       []personaaccess.Tool{{Name: "trino_query", Kind: "trino"}, {Name: "s3_list", Kind: "s3"}},
				Connections: []personaaccess.Connection{{Name: "warehouse", Kind: "trino"}, {Name: "files", Kind: "s3"}},
			}
		},
		Calls: store.CallsThisWeek, Author: func(*http.Request) string { return admin },
		Trail: adminchange.Trail{Audit: log, Steps: steps, DB: db},
	})
	return out
}

func (p *page) exec(query string, args ...any) {
	p.t.Helper()
	_, err := p.db.ExecContext(context.Background(), query, args...)
	require.NoError(p.t, err)
}

func (p *page) call(method, path, body, version string, into any) int {
	p.t.Helper()
	r := httptest.NewRequest(method, "/api/v1/admin/api-keys"+path, strings.NewReader(body))
	if version != "" {
		r = r.WithContext(basedon.With(r.Context(), version))
	}
	w := httptest.NewRecorder()
	p.mux.ServeHTTP(w, r)
	if into != nil {
		require.NoError(p.t, json.Unmarshal(w.Body.Bytes(), into), w.Body.String())
	}
	return w.Code
}

func (p *page) signsIn(key string) error {
	_, err := p.manager.Authenticate(auth.WithToken(context.Background(), key))
	return err
}

func TestAKeyIsMadeChangedReplacedAndDeleted_RealDB(t *testing.T) {
	p := newPage(t)
	var made keysapi.Made
	require.Equal(t, 201, p.call("POST", "", `{"name":" nightly-export ","description":"Writes the files","contact":"ops@example.com","persona":"vendors","ends":"90d"}`, "", &made))
	assert.Equal(t, []string{"dp_vendor"}, made.Key.Roles)
	assert.Equal(t, keysapi.StateNothing, made.Key.State)
	assert.Equal(t, keysapi.WhyExternal, made.Key.Access.Nothing)
	require.NoError(t, p.signsIn(made.Value))
	id := made.Key.ID
	require.NotEmpty(t, id)
	path := "/" + url.PathEscape("nightly-export")

	var changed keysapi.Changed
	require.Equal(t, 200, p.call("PATCH", path, `{"roles":["dp_admin"],"ends":"never","description":"More"}`, made.Key.Version, &changed))
	assert.True(t, changed.Key.Access.Administrator)
	assert.Nil(t, changed.Key.ExpiresAt)
	assert.Equal(t, "ops@example.com", changed.Key.Contact, "what was left out stays")
	require.NotNil(t, changed.Undo)
	require.Equal(t, 409, p.call("PATCH", path, `{"description":"Late"}`, made.Key.Version, nil), "somebody changed it since")

	require.NoError(t, undotest.Take(p.steps, changed.Undo.ID, admin))
	var back keysapi.Key
	require.Equal(t, 200, p.call("GET", path, "", "", &back))
	assert.Equal(t, []string{"dp_vendor"}, back.Roles)
	assert.Equal(t, "Writes the files", back.Description)
	assert.Equal(t, made.Key.ExpiresAt.Unix(), back.ExpiresAt.Unix())

	var again keysapi.Made
	require.Equal(t, 200, p.call("POST", path+"/replace", "", "", &again))
	assert.Equal(t, id, again.Key.ID, "what is open to the key stays open to it")
	assert.Nil(t, again.Key.LastUsedAt)
	require.Error(t, p.signsIn(made.Value), "the old value stops at once")
	require.NoError(t, p.signsIn(again.Value))

	require.Equal(t, 200, p.call("DELETE", path, "", "", nil))
	require.Error(t, p.signsIn(again.Value))
	require.Equal(t, 404, p.call("DELETE", path, "", "", nil))

	require.Equal(t, 201, p.call("POST", "", `{"name":"nightly-export","roles":["dp_analyst"],"ends":"never"}`, "", &again))
	assert.NotEqual(t, id, again.Key.ID, "a key made later under the name is another one")
	assert.Equal(t, "nightly-export@apikey.local", made.Key.Address)
	assert.Equal(t, "nightly-export~"+again.Key.ID[:8]+"@apikey.local", again.Key.Address)

	log, err := json.Marshal(p.audit.rows)
	require.NoError(t, err)
	assert.NotContains(t, string(log), made.Value)
	assert.NotContains(t, string(log), again.Value)
	var steps string
	require.NoError(t, p.db.QueryRowContext(context.Background(), `SELECT COALESCE(string_agg(before::text, ''), '') FROM undo_steps`).Scan(&steps))
	assert.NotContains(t, steps, "hash")
}

func TestAKeyIsRefusedInWords_RealDB(t *testing.T) {
	p := newPage(t)
	for body, says := range map[string]string{
		`{"name":"","roles":["dp_admin"],"ends":"never"}`:                                                   "Enter a name.",
		`{"name":"` + strings.Repeat("é", 101) + `","roles":["dp_admin"],"ends":"never"}`:                   "The name has more than 100 characters.",
		`{"name":"User:dana","roles":["dp_admin"],"ends":"never"}`:                                          "reserved for personal keys",
		`{"name":"user:dana@example.com:x","owner":"dana@example.com","ends":"never"}`:                      "reserved for personal keys",
		`{"name":"Größe","roles":["dp_admin"],"ends":"never"}`:                                              "numbers and the characters . _ -.",
		`{"name":"a","ends":"never"}`:                                                                       "at least one role",
		`{"name":"a","persona":"analyst","ends":"never"}`:                                                   "No role is assigned only to this persona",
		`{"name":"a","persona":"gone","ends":"never"}`:                                                      "no longer exists",
		`{"name":"a","roles":["platform-persona:admin"],"ends":"never"}`:                                    "is not a valid role",
		`{"name":"a","roles":["dp_admin"],"ends":"2020-01-01"}`:                                             "Choose a date in the future.",
		`{"name":"a","roles":["dp_admin"]}`:                                                                 "Choose an expiration date",
		`{"name":"a","roles":["dp_admin"],"contact":"nobody","ends":"never"}`:                               "not a valid email address",
		`{"name":"a","owner":"stranger@example.com","ends":"never"}`:                                        "Keys can only be created for people who have signed in",
		`{"name":"a","roles":["dp_admin"],"ends":"never","description":"` + strings.Repeat("x", 501) + `"}`: "has more than 500 characters.",
	} {
		var got struct {
			Detail string `json:"detail"`
		}
		assert.Equal(t, 400, p.call("POST", "", body, "", &got), body)
		assert.Contains(t, got.Detail, says)
	}
	assert.Equal(t, 409, p.call("POST", "", `{"name":"shop-sync","roles":["dp_admin"],"ends":"never"}`, "", nil), "a key of the file has the name")
	assert.Equal(t, 409, p.call("DELETE", "/shop-sync", "", "", nil), "a key of the file is not deleted here")
	assert.Equal(t, 409, p.call("PATCH", "/shop-sync", `{"description":"x"}`, "", nil))
	assert.Equal(t, 409, p.call("POST", "/shop-sync/replace", "", "", nil))
	var n int
	require.NoError(t, p.db.QueryRowContext(context.Background(), `SELECT count(*) FROM api_keys`).Scan(&n))
	assert.Zero(t, n)
}

func TestTheListSaysWhatEachKeyCanDo_RealDB(t *testing.T) {
	p := newPage(t)
	ctx := context.Background()
	p.exec(`INSERT INTO users (email, first_name, last_name, roles, confirmed, email_verified, last_seen_at) VALUES
		('dana@example.com', 'Dana', 'Scully', '["dp_analyst"]', true, true, NOW()), ('lee@example.com', 'Lee', 'Ray', '["dp_analyst"]', true, true, NOW())`)
	p.exec(`UPDATE users SET no_access = true WHERE email = 'lee@example.com'`)
	require.NoError(t, p.people.Resolver.Reload(ctx))
	p.exec(`INSERT INTO api_keys (name, key_hash, roles, user_email, created_by, expires_at, created_at, use_known_since) VALUES
		('user:dana@example.com:laptop', 'h1', '[]', 'dana@example.com', 'dana@example.com', NULL, NOW(), NOW()),
		('of-lee', 'h2', '[]', 'lee@example.com', 'admin@example.com', NULL, NOW(), NOW()),
		('old', 'h3', '["dp_admin"]', '', 'admin@example.com', NOW() - INTERVAL '1 day', NOW() - INTERVAL '2 years', NOW()),
		('user:nobody', 'h4', '["nothing_has_it"]', '', 'admin@example.com', NOW() + INTERVAL '3 days', NOW(), NOW())`)
	p.exec(`INSERT INTO audit_logs (id, timestamp, user_id, tool_name, success, api_key) VALUES
		('a1', NOW(), 'k', 'x', true, 'shop-sync'), ('a2', NOW(), 'k', 'x', true, 'shop-sync'), ('a3', NOW() - INTERVAL '1 hour', 'k', 'x', true, 'of-lee')`)
	require.NoError(t, p.manager.SyncHashedKeys(ctx))
	require.NoError(t, p.signsIn("file-secret"))

	var got keysapi.List
	require.Eventually(t, func() bool {
		require.Equal(t, 200, p.call("GET", "/list", "", "", &got))
		return slices.ContainsFunc(got.Keys, func(k keysapi.Key) bool { return k.Name == "shop-sync" && k.LastUsedAt != nil })
	}, 5*time.Second, 20*time.Millisecond, "the use of a key of the file is kept")
	require.Len(t, got.Keys, 5)
	assert.Equal(t, 3, got.Broken)
	by := map[string]keysapi.Key{}
	for _, k := range got.Keys {
		by[k.Label] = k
	}
	dana := by["laptop"]
	assert.True(t, dana.Self)
	assert.Equal(t, []keysapi.PersonaRef{{Name: "analyst", DisplayName: "Analysts"}}, dana.Access.Personas)
	assert.Equal(t, 1, dana.Access.Tools)
	assert.Equal(t, keysapi.StateNoAccess, by["of-lee"].State)
	assert.Zero(t, by["of-lee"].Calls, "a call before the key was made is not its own")
	assert.Equal(t, keysapi.StateEnded, by["old"].State)
	assert.NotNil(t, by["old"].UseKnownSince)
	assert.Equal(t, keysapi.WhyNoPersona, by["user:nobody"].Access.Nothing)
	assert.True(t, by["user:nobody"].Reserved)
	assert.Equal(t, 2, by["shop-sync"].Calls)
	assert.Equal(t, "file", by["shop-sync"].SetIn)

	for query, want := range map[string]int{
		"q=scully": 1, "f.state=ended&f.state=owner_no_access": 2, "f.belongs_to=program": 3, "f.persona=none": 2,
		"f.last_used=unknown": 1, "f.made_by=owner": 1, "f.made_by=file": 1, "f.last_used=7d": 1,
	} {
		require.Equal(t, 200, p.call("GET", "/list?"+query, "", "", &got), query)
		assert.Equal(t, want, got.Total, query)
	}
	require.Equal(t, 400, p.call("GET", "/list?f.nothing=1", "", "", nil))
	require.Equal(t, 200, p.call("GET", "/list?sort=end", "", "", &got))
	assert.Equal(t, "old", got.Keys[0].Name)

	var free keysapi.Available
	for name, want := range map[string]string{"shop-sync": "A key with this name already exists.", "Shop-Sync": "A key with this name already exists.", "User:x": "reserved for personal keys", "new one": "Names can contain only letters without accents", "new-one": ""} {
		require.Equal(t, 200, p.call("GET", "/name-available?name="+url.QueryEscape(name), "", "", &free))
		assert.Contains(t, free.Reason, want)
		assert.Equal(t, want == "", free.Available)
		free = keysapi.Available{}
	}
	var would keysapi.Preview
	require.Equal(t, 200, p.call("POST", "/preview", `{"owner":"lee@example.com"}`, "", &would))
	assert.True(t, would.Owner.NoAccess)

	var done struct {
		Applied []string `json:"applied"`
		Skipped []struct {
			ID, Reason string
		} `json:"skipped"`
	}
	require.Equal(t, 200, p.call("POST", "/bulk", `{"action":"delete","ids":["old","shop-sync"]}`, "", &done))
	assert.Equal(t, []string{"old"}, done.Applied)
	require.Len(t, done.Skipped, 1)
	assert.Contains(t, done.Skipped[0].Reason, "configuration file")
}

// A key that has to be looked at says so, in the list and on its page, until
// an administrator confirms it.
func TestAKeyIsConfirmed_RealDB(t *testing.T) {
	p := newPage(t)
	p.exec(`INSERT INTO users (email, roles, confirmed, email_verified, last_seen_at) VALUES ('dana@example.com', '["dp_analyst"]', true, true, NOW()), ('lee@example.com', '["dp_analyst"]', true, true, NOW())`)
	p.exec(`INSERT INTO identity_subjects (address, subject, from_person) VALUES ('dana@example.com', 's-dana', TRUE)`)
	p.exec(`INSERT INTO api_keys (name, key_hash, user_email, address_verified, user_subject) VALUES
		('not-known', 'h1', 'dana@example.com', FALSE, ''), ('of-another', 'h2', 'dana@example.com', FALSE, 's-x'), ('hers', 'h3', 'dana@example.com', FALSE, 's-dana'),
		('no-doubt', 'h4', 'dana@example.com', TRUE, ''), ('of-lee', 'h5', 'lee@example.com', FALSE, ''), ('own', 'h6', 'dana-1@unverified.local', FALSE, '')`)
	p.exec(`INSERT INTO api_keys (name, key_hash, email, roles) VALUES ('mail', 'h7', 'dana@example.com', '["dp_analyst"]')`)
	require.NoError(t, p.manager.SyncHashedKeys(context.Background()))
	names := func(query string) (out []string) {
		var got keysapi.List
		require.Equal(t, 200, p.call("GET", "/list?"+query, "", "", &got))
		for _, k := range got.Keys {
			out = append(out, k.Name)
		}
		return out
	}
	assert.Equal(t, []string{"not-known", "of-another", "of-lee"}, names("f.attention=unconfirmed"))
	assert.Equal(t, []string{"mail"}, names("f.attention=was_contact"))

	var k keysapi.Key
	require.Equal(t, 200, p.call("GET", "/not-known", "", "", &k))
	assert.Equal(t, []string{keysapi.StateNothing, keysapi.WhyUnconfirmed}, []string{k.State, k.Access.Nothing})
	for _, name := range []string{"not-known", "of-another", "mail", "hers"} {
		var done keysapi.Changed
		require.Equal(t, 200, p.call("POST", "/"+name+"/confirm", "", "", &done), name)
		assert.Empty(t, done.Key.Attention, name)
		assert.Equal(t, keysapi.StateWorks, done.Key.State, name)
	}
	var said struct {
		Detail string `json:"detail"`
	}
	assert.Equal(t, 409, p.call("POST", "/of-lee/confirm", "", "", &said))
	assert.Contains(t, said.Detail, "No user has signed in")
	assert.Equal(t, []string{"of-lee"}, names("f.attention=unconfirmed&f.attention=was_contact"))
	assert.Equal(t, 404, p.call("POST", "/none/confirm", "", "", nil))
	assert.Equal(t, 409, p.call("POST", "/shop-sync/confirm", "", "", nil), "a key of the configuration file")
	require.Len(t, p.audit.rows, 7)
	assert.Equal(t, "api_key_confirm", p.audit.rows[0].ToolName)
}
