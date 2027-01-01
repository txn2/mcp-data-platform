//go:build integration

package httpserver

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// signIns are the people of the tests by the token they sign in with, as an
// identity provider describes them.
type signIns map[string]middleware.UserInfo

// tokens starts an identity provider and gives each of them its token.
func (s signIns) tokens(t *testing.T) (issuer string, tokens map[string]string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	mux := http.NewServeMux()
	provider := httptest.NewServer(mux)
	t.Cleanup(provider.Close)
	answer := func(path string, v any) {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, _ *http.Request) { _ = json.NewEncoder(w).Encode(v) })
	}
	answer("/.well-known/openid-configuration", map[string]any{
		"issuer": provider.URL, "jwks_uri": provider.URL + "/keys", "authorization_endpoint": provider.URL + "/auth", "token_endpoint": provider.URL + "/token",
	})
	answer("/keys", map[string]any{"keys": []any{map[string]any{
		"kty": "RSA", "use": "sig", "kid": "k", "e": "AQAB", "n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
	}}})
	tokens = map[string]string{}
	for name, info := range s {
		claims := jwt.MapClaims{"iss": provider.URL, "aud": "platform", "iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix(), "roles": info.Roles}
		maps.Copy(claims, info.Claims)
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
		token.Header["kid"] = "k"
		tokens[name], err = token.SignedString(key)
		require.NoError(t, err)
	}
	return provider.URL, tokens
}

func signedIn(sub, email, role string, verified any) middleware.UserInfo {
	claims := map[string]any{"sub": sub, "email": email}
	if verified != nil {
		claims["email_verified"] = verified
	}
	return middleware.UserInfo{UserID: sub, Email: email, Roles: []string{role}, Claims: claims}
}

// served is the whole platform on a listener of its own.
type served struct {
	t    *testing.T
	db   *sql.DB
	addr string
	// tokens are the sign-ins' by name; a key is its own.
	tokens map[string]string
}

func serve(t *testing.T, keys []platform.APIKeyDef, people signIns, change ...func(*platform.Config)) *served {
	t.Helper()
	db, dsn := testdb.NewWithDSN(t)
	cfg := &platform.Config{
		Server: platform.ServerConfig{Name: "test", SlowRequestThreshold: time.Hour}, Semantic: platform.SemanticConfig{Provider: "noop"},
		Query: platform.QueryConfig{Provider: "noop"}, Database: platform.DatabaseConfig{DSN: dsn},
		Portal: platform.PortalConfig{Enabled: ptr(true), S3Connection: "files", S3Bucket: "b"},
		// Sites are served with a bucket; nothing here reads one.
		Toolkits: map[string]any{"s3": map[string]any{"enabled": true, "instances": map[string]any{"files": map[string]any{
			"region": "us-east-1", "access_key_id": "a", "secret_access_key": "b", "endpoint": "http://127.0.0.1:1", "use_path_style": true,
		}}}, "api": map[string]any{"enabled": true}},
		Admin: platform.AdminConfig{Enabled: ptr(true), Persona: "admin"},
		Auth:  platform.AuthConfig{APIKeys: platform.APIKeyAuthConfig{Enabled: true, Keys: keys}},
		Personas: platform.PersonasConfig{Definitions: map[string]platform.PersonaDef{
			"admin":  {DisplayName: "Administrators", Roles: []string{"admins"}, Tools: platform.ToolRulesDef{Allow: []string{"*"}}},
			"reader": {DisplayName: "Readers", Roles: []string{"readers"}, Tools: platform.ToolRulesDef{Allow: []string{"search"}}},
			// Shut has every tool and no area of the portal.
			"shut": {DisplayName: "Shut", Roles: []string{"shut"}, Tools: platform.ToolRulesDef{Allow: []string{"*"}}, Portal: &persona.PortalAccess{
				Assets: "shared", Resources: "none", Knowledge: "none", Catalog: "none", APIs: "none", ScratchTables: "none", Feedback: ptr(false),
				Prompts: ptr(false), Automations: ptr(false), Sites: ptr(false), Search: ptr(false), Memory: ptr(false),
			}},
			"staff": {DisplayName: "Staff", Roles: []string{"staff"}, Tools: platform.ToolRulesDef{Allow: []string{"*"}}},
		}},
	}
	var tokens map[string]string
	if people != nil {
		cfg.Auth.OIDC = platform.OIDCAuthConfig{Enabled: true, ClientID: "platform", Audience: "platform", RoleClaimPath: "roles"}
		cfg.Auth.OIDC.Issuer, tokens = people.tokens(t)
	}
	for _, c := range change {
		c(cfg)
	}
	p, err := platform.New(platform.WithConfig(cfg))
	require.NoError(t, err)
	p.WireGatewayIntegrations()
	t.Cleanup(func() { _ = p.Close() })
	require.NoError(t, p.Start(context.Background()))
	s := &served{t: t, db: db, addr: freeAddr(t), tokens: tokens}
	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		errCh <- Serve(ctx, mcp.NewServer(&mcp.Implementation{Name: "test", Version: "0.1.0"}, nil), p, s.addr)
	}()
	t.Cleanup(func() { cancel(); require.NoError(t, <-errCh) })
	awaitListener(t, "http://"+s.addr+"/healthz")
	return s
}

func (s *served) call(token, method, path, body string) (int, string) {
	s.t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), method, "http://"+s.addr+path, strings.NewReader(body))
	require.NoError(s.t, err)
	req.Header.Set("Authorization", "Bearer "+cmp.Or(s.tokens[token], token))
	res, err := http.DefaultClient.Do(req)
	require.NoError(s.t, err)
	defer func() { _ = res.Body.Close() }()
	out, err := io.ReadAll(res.Body)
	require.NoError(s.t, err)
	return res.StatusCode, string(out)
}

func (s *served) exec(statements ...string) {
	s.t.Helper()
	for _, q := range statements {
		_, err := s.db.ExecContext(context.Background(), q)
		require.NoError(s.t, err, q)
	}
}

func (s *served) read(query string) string {
	s.t.Helper()
	var out string
	require.NoError(s.t, s.db.QueryRowContext(context.Background(), query).Scan(&out), query)
	return out
}

// Of two sign-ins of one address, the one that may do now what a step does
// takes it back (#3584).
func TestUndoAsksWhoMayDoItNow_RealDB(t *testing.T) {
	s := serve(t, nil, signIns{
		"ada-admin": signedIn("sub-ada", "ada@example.com", "admins", true),
		"ada-staff": signedIn("sub-ada", "ada@example.com", "staff", true),
		"bo":        signedIn("sub-bo", "bo@example.com", "admins", true),
	})
	s.exec(`INSERT INTO users (email, roles, confirmed, email_verified) VALUES
		('ada@example.com', '["admins"]', true, true), ('cy@example.com', '["staff"]', true, true)`)
	s.call("ada-admin", http.MethodGet, "/api/v1/portal/me", "")
	s.call("bo", http.MethodGet, "/api/v1/portal/me", "") // stays an administrator throughout
	require.Eventually(t, func() bool {
		return s.read(`SELECT count(*) FROM users WHERE email = 'bo@example.com' AND roles = '["admins"]'`) == "1"
	}, 10*time.Second, 50*time.Millisecond)
	for _, c := range []struct{ method, path, body, now string }{
		{http.MethodPost, "/api/v1/admin/people/access", `{"people":["cy@example.com"],"add_personas":["admin"]}`, `SELECT count(*) FROM user_personas`},
		{http.MethodPatch, "/api/v1/admin/personas/staff", `{"about":{"display_name":"Crew","description":"","for":"internal"}}`, `SELECT display_name FROM persona_definitions WHERE name = 'staff'`},
	} {
		status, body := s.call("ada-admin", c.method, c.path, c.body)
		require.Equal(t, http.StatusOK, status, body)
		var done struct {
			Undo struct {
				ID string `json:"id"`
			} `json:"undo"`
		}
		require.NoError(t, json.Unmarshal([]byte(body), &done))
		require.NotEmpty(t, done.Undo.ID, body)
		changed := s.read(c.now)

		status, body = s.call("ada-staff", http.MethodPost, "/api/v1/portal/undo/"+done.Undo.ID, "")
		assert.Equal(t, http.StatusForbidden, status, body)
		assert.Contains(t, body, "not allowed to do this any more")
		assert.Equal(t, changed, s.read(c.now), "nothing changed")
		status, body = s.call("ada-admin", http.MethodPost, "/api/v1/portal/undo/"+done.Undo.ID, "")
		assert.Equal(t, http.StatusOK, status, "the step is still there: %s", body)
	}
}

// kindsOf reads from the log which kinds the server registered.
type kindsOf struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (k *kindsOf) Write(b []byte) (int, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if bytes.Contains(b, []byte("changes that can be taken back")) {
		k.buf.Write(b)
	}
	return len(b), nil
}

// taken is what a kind keeps of a change to a thing of Lee's and of the same
// change to one of Ada's, who is an administrator.
type taken struct {
	subject      string
	lees, adas   string
	leesSubject  string
	area         bool // the change is made in an area a persona can be without
	admin        bool // only administrators make the change
	each         bool // each item's own route refuses it, and the step is over
	noPersonaYet bool // whoever signs in can make the change
}

// everyKind is every kind of change that can be taken back. A new kind fails
// the test below until it is here.
func everyKind() map[string]taken {
	bulk := func(kind, lee, ada string) taken {
		one := func(id string) string {
			return `[{"id":"` + id + `","calls":[{"method":"DELETE","path":"/api/v1/` + kind + `/` + id + `"}]}]`
		}
		return taken{subject: ada, leesSubject: lee, lees: one(lee), adas: one(ada), each: true}
	}
	record := func(id string) string { return `[{"was":{"id":"` + id + `"},"version":"1"}]` }
	project := func(id string) string { return `{"project":"` + id + `","kind":"asset","ids":[],"versions":[]}` }
	inProject := taken{subject: "as_ada", leesSubject: "as_lee", lees: project("prj_lee"), adas: project("prj_ada")}
	thread := func(asset string) string {
		return `{"thread":"th_` + asset + `","event":"ev_` + asset + `","target_type":"asset","target_id":"` + asset + `"}`
	}
	feedback := taken{subject: "x", leesSubject: "x", lees: thread("as_lee"), adas: thread("as_ada"), area: true}
	admins := taken{subject: "x", leesSubject: "x", lees: `{}`, adas: `{}`, admin: true}
	list := admins
	list.lees, list.adas = `[]`, `[]`
	client, persona := admins, admins
	client.adas = `{"name":"Gemini","redirect_uris":["https://app.example.com/callback"],"after":"1"}`
	persona.adas = `[{"name":"nobody","after":"1"}]`
	entry := func(id string) string {
		return `{"project":"` + id + `","person":"bo@example.com","row":{"log_id":"x","item_kind":"work_item","item_id":"x"},"values":[],"versions":[]}`
	}
	report := func(who string) string {
		return `{"id":"rep_` + who + `","owner":"` + who + `@example.com","name":"Hours","look":{},"shared":"","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}`
	}
	topic := func(who string) string {
		return `{"project":"prj_` + who + `","topic":"tp_` + who + `","was":{"pinned":false},"now":{"pinned":true}}`
	}
	archived := inProject
	archived.subject, archived.leesSubject = "prj_ada", "prj_lee"
	return map[string]taken{
		"api_key": admins, "api_description_replaced": admins, "oauth_client": client, "persona": persona, "persona_people": admins, "platform_feedback_status": list,
		"secret": admins, "user_access": admins, "users_added": list, "assettags.change": list, "owner.asset": list, "owner.collection": list,
		"application-domain": {subject: "shop.example.com", leesSubject: "shop.example.com", lees: `{}`, adas: `{}`, admin: true},
		"bulk.asset":         bulk("portal/assets", "as_lee", "as_ada"), "bulk.added.asset": bulk("portal/assets", "as_lee", "as_ada"),
		"bulk.added.collection": bulk("portal/collections", "co_lee", "co_ada"),
		"bulk.resource":         bulk("resources", "res_lee", "res_ada"), "bulk.added.resource": bulk("resources", "res_lee", "res_ada"),
		"record-own":       {subject: "mem_ada", leesSubject: "mem_lee", lees: record("mem_lee"), adas: record("mem_ada"), area: true},
		"insight-decision": {subject: "mem_ada", leesSubject: "mem_lee", lees: record("mem_lee"), adas: record("mem_ada"), area: true},
		"feedback-thread":  feedback, "feedback-message": feedback, "feedback-change": feedback,
		"project-topic": {subject: "tp_ada", leesSubject: "tp_lee", lees: topic("lee"), adas: topic("ada"), area: true},
		"site":          {subject: "st_ada", leesSubject: "st_lee", lees: `{}`, adas: `{}`, area: true},
		"site-domains":  {subject: "st_ada", leesSubject: "st_lee", lees: `{}`, adas: `{}`, area: true},
		"prompts": {
			subject: "x", leesSubject: "x", area: true, lees: `{"prompts":[{"id":"22222222-2222-2222-2222-222222222222"}]}`,
			adas: `{"prompts":[{"id":"33333333-3333-3333-3333-333333333333"}]}`,
		},
		"knowledge_page_confirmed": {subject: "x", leesSubject: "x", lees: `{}`, adas: `{}`, area: true},
		"catalog-definition":       {subject: "urn:li:tag:x", leesSubject: "urn:li:tag:x", lees: `{}`, adas: `{}`, area: true},
		"project_item_taken_out":   inProject, "project_work_created": inProject, "project_page_deleted": inProject, "project_work_archived": archived,
		"project_date_added": inProject, "project_date_changed": inProject, "project_date_removed": inProject,
		"log_entry_removed":         {subject: "ent_ada", leesSubject: "ent_lee", lees: entry("prj_lee"), adas: entry("prj_ada")},
		"report_removed":            {subject: "rep_ada", leesSubject: "rep_lee", lees: report("lee"), adas: report("ada")},
		"access-request-answer":     {subject: "ar_ada", leesSubject: "ar_lee", lees: `{}`, adas: `{}`},
		"access-request-withdrawal": {subject: "x", leesSubject: "x", lees: `{}`, adas: `{}`, noPersonaYet: true},
		"notifications-read":        {subject: "x", leesSubject: "x", lees: `"2026-01-01T00:00:00Z"`, adas: `"2026-01-01T00:00:00Z"`},
	}
}

// Whoever may not make a change now cannot take one back, of any kind: a person
// who never could, and the one who made it and has no persona any more, or none
// with the area it is in. The step stays, and who may again takes it back. A
// new kind fails here until it is in everyKind.
func TestNoKindIsTakenBackWithoutTheRight_RealDB(t *testing.T) {
	log := &kindsOf{}
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(was) })
	s := serve(t, []platform.APIKeyDef{{Key: "some-key", Name: "some", Roles: []string{"staff"}}}, signIns{
		"cy":        signedIn("sub-cy", "cy@example.com", "readers", true),
		"ada":       signedIn("sub-ada", "ada@example.com", "admins", true),
		"ada-none":  signedIn("sub-ada", "ada@example.com", "nothing", true),
		"ada-shut":  signedIn("sub-ada", "ada@example.com", "shut", true),
		"ada-staff": signedIn("sub-ada", "ada@example.com", "staff", true),
	})
	var line struct {
		Kinds []string `json:"kinds"`
	}
	log.mu.Lock()
	require.NoError(t, json.Unmarshal(log.buf.Bytes(), &line))
	log.mu.Unlock()
	kinds := everyKind()
	require.ElementsMatch(t, slices.Collect(maps.Keys(kinds)), line.Kinds, "the kinds of the server and of this test")

	for who, id := range map[string]string{"lee": "22222222-2222-2222-2222-222222222222", "ada": "33333333-3333-3333-3333-333333333333"} {
		mail := who + "@example.com"
		s.exec(`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key) VALUES ('as_`+who+`', 'sub-`+who+`', '`+mail+`', 'a', 'text/plain', 'b', 'k`+who+`')`,
			`INSERT INTO prompts (id, name, content, scope, owner_email) VALUES ('`+id+`', '`+who+`s', 'Hello', 'personal', '`+mail+`')`,
			`INSERT INTO sites (id, name, owner_email, created_by) VALUES ('st_`+who+`', '`+who+`s', '`+mail+`', '`+mail+`')`,
			`INSERT INTO memory_records (id, created_by, content) VALUES ('mem_`+who+`', '`+mail+`', 'Stores open at nine')`,
			`INSERT INTO projects (id, name, created_by) VALUES ('prj_`+who+`', '`+who+`s', '`+mail+`')`,
			`INSERT INTO project_members (project_id, email, role, added_by) VALUES ('prj_`+who+`', '`+mail+`', 'lead', '`+mail+`')`,
			`INSERT INTO portal_threads (id, kind, target_type, asset_id, author_id, author_email) VALUES ('th_as_`+who+`', 'question', 'asset', 'as_`+who+`', 'sub-bo', 'bo@example.com')`,
			`INSERT INTO portal_threads (id, kind, target_type, project_id, title, pinned, author_id, author_email) VALUES ('tp_`+who+`', 'comment', 'project', 'prj_`+who+`', 'Which slate', TRUE, 'sub-bo', 'bo@example.com')`,
			`INSERT INTO access_requests (id, target_type, target_id, requester_id, requester_email, owner_email, message, status, expires_at)
				VALUES ('ar_`+who+`', 'asset', 'as_`+who+`', 'sub-bo', 'bo@example.com', '`+mail+`', 'please', 'declined', NOW() + INTERVAL '1 day')`)
	}
	s.exec(`INSERT INTO portal_knowledge_pages (id, slug, title, body, created_by, created_email, updated_by) VALUES ('x', 'x', 'X', 'x', 'sub-lee', 'lee@example.com', 'lee@example.com')`,
		`DELETE FROM undo_steps`)
	take := func(token, step string) (int, string) {
		return s.call(token, http.MethodPost, "/api/v1/portal/undo/"+step, "")
	}
	kept := func(step string) string {
		return s.read(`SELECT (used_at IS NULL)::text FROM undo_steps WHERE id = '` + step + `'`)
	}
	step := func(id, kind, subject, by, before string) {
		_, err := s.db.ExecContext(context.Background(), `INSERT INTO undo_steps (id, kind, subject, made_by, before, expires_at)
			VALUES ($1, $2, $3, $4, $5, NOW() + INTERVAL '5 minutes')`, id, kind, subject, by, before)
		require.NoError(t, err)
	}
	refused := func(token, id, kind string) {
		t.Helper()
		status, body := take(token, id)
		assert.Equal(t, http.StatusForbidden, status, "%s as %s: %s", kind, token, body)
		assert.Equal(t, "true", kept(id), "%s as %s", kind, token)
	}
	// Taking back what was added deletes it, which the others need.
	names := slices.SortedFunc(maps.Keys(kinds), func(a, b string) int {
		if kinds[a].each != kinds[b].each {
			return map[bool]int{true: 1, false: -1}[kinds[a].each]
		}
		return strings.Compare(a, b)
	})
	for _, kind := range names {
		k := kinds[kind]
		// Cy could never make the change.
		theirs := "cy-" + kind
		step(theirs, kind, k.leesSubject, "cy@example.com", k.lees)
		switch {
		case k.noPersonaYet || kind == "notifications-read": // only what is Cy's own
		case k.each:
			status, body := take("cy", theirs)
			// A route that says no is a 403; one that finds nothing may mean that
			// it was changed since.
			assert.Contains(t, []int{http.StatusForbidden, http.StatusConflict}, status, "%s: %s", kind, body)
		default:
			refused("cy", theirs, kind)
		}
		// Ada made it, and lost what it takes.
		mine := "ada-" + kind
		step(mine, kind, k.subject, "ada@example.com", k.adas)
		if !k.noPersonaYet {
			refused("ada-none", mine, kind)
		}
		if k.area || k.admin {
			refused("ada-shut", mine, kind)
		}
		if k.admin {
			refused("ada-staff", mine, kind)
		}
		token := "ada"
		if k.noPersonaYet {
			token = "ada-none"
		}
		status, body := take(token, mine)
		assert.NotContains(t, []int{http.StatusUnauthorized, http.StatusForbidden}, status, "%s, who may again: %s", kind, body)
		if kind != "catalog-definition" { // an empty one is no definition; curate's own test brings a real one back
			assert.Less(t, status, http.StatusInternalServerError, "%s: %s", kind, body)
		}
	}
	assert.Equal(t, "1", s.read(`SELECT count(*) FROM portal_assets WHERE id = 'as_lee' AND deleted_at IS NULL`))
}

// Somebody set to No access keeps what they changed as they left it, and the
// audit log has that they tried.
func TestNoAccessEndsTheWayBack_RealDB(t *testing.T) {
	s := serve(t, nil, signIns{
		"lee": signedIn("sub-lee", "lee@example.com", "staff", true),
		"bo":  signedIn("sub-bo", "bo@example.com", "admins", true),
	})
	s.exec(`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key) VALUES ('as_lee', 'sub-lee', 'lee@example.com', 'a', 'text/plain', 'b', 'k')`)
	s.call("lee", http.MethodGet, "/api/v1/portal/me", "")
	s.call("bo", http.MethodGet, "/api/v1/portal/me", "")
	require.Eventually(t, func() bool { return s.read(`SELECT count(*) FROM users`) == "2" }, 10*time.Second, 50*time.Millisecond)
	step := s.changes
	tagged := step("lee", http.MethodPost, "/api/v1/portal/assets/bulk", `{"action":"add_tags","asset_ids":["as_lee"],"tags":["weekly"]}`)
	closed := step("bo", http.MethodPost, "/api/v1/admin/people/access", `{"people":["lee@example.com"],"no_access":true}`)
	try := func(token, id string) (int, string) {
		return s.call(token, http.MethodPost, "/api/v1/portal/undo/"+id, "")
	}
	status, body := try("lee", tagged)
	assert.Contains(t, []int{http.StatusUnauthorized, http.StatusForbidden}, status, body)
	assert.Equal(t, `["weekly"]`, s.read(`SELECT tags::text FROM portal_assets`))
	status, body = try("bo", closed)
	require.Equal(t, http.StatusOK, status, body)
	status, body = try("lee", tagged)
	require.Equal(t, http.StatusOK, status, "with access again: %s", body)
	assert.Equal(t, `[]`, s.read(`SELECT tags::text FROM portal_assets`))

	given := step("bo", http.MethodPost, "/api/v1/admin/assets/owner", `{"ids":["as_lee"],"email":"bo@example.com"}`)
	status, body = try("bo", given)
	require.Equal(t, http.StatusOK, status, body)
	require.Eventually(t, func() bool {
		return s.read(`SELECT count(*) FROM audit_logs WHERE tool_name = 'undo' AND user_email = 'bo@example.com' AND success AND parameters->>'kind' = 'owner.asset' AND parameters->>'subject' = 'as_lee'`) == "1"
	}, 10*time.Second, 50*time.Millisecond, "the change of owner taken back")
	assert.Equal(t, "1", s.read(`SELECT count(*) FROM audit_logs WHERE tool_name = 'undo' AND user_email = 'lee@example.com' AND success`))
	assert.Equal(t, "0", s.read(`SELECT count(*) FROM audit_logs WHERE tool_name = 'undo' AND parameters->>'kind' = 'user_access'`), "it has an entry of its own")
}

// changes makes a change and answers the step that takes it back.
func (s *served) changes(token, method, path, body string) string {
	s.t.Helper()
	status, answer := s.call(token, method, path, body)
	require.Equal(s.t, http.StatusOK, status, answer)
	var done struct {
		Undo struct {
			ID string `json:"id"`
		} `json:"undo"`
	}
	require.NoError(s.t, json.Unmarshal([]byte(answer), &done))
	require.NotEmpty(s.t, done.Undo.ID, answer)
	return done.Undo.ID
}

// What is shared with a persona is changed, and changed back, by those who
// have the persona.
func TestAPersonasShareGoesBackToo_RealDB(t *testing.T) {
	s := serve(t, nil, signIns{"cy": signedIn("sub-cy", "cy@example.com", "staff", true)})
	s.exec(`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key) VALUES ('as_lee', 'sub-lee', 'lee@example.com', 'a', 'text/plain', 'b', 'k')`,
		`INSERT INTO portal_collections (id, owner_id, owner_email, name) VALUES ('co_lee', 'sub-lee', 'lee@example.com', 'Pack')`,
		`INSERT INTO portal_shares (id, asset_id, token, created_by, shared_with_persona, permission) VALUES ('s1', 'as_lee', 't1', 'lee@example.com', 'staff', 'editor')`,
		`INSERT INTO portal_shares (id, collection_id, token, created_by, shared_with_persona, permission) VALUES ('s2', 'co_lee', 't2', 'lee@example.com', 'staff', 'editor')`,
		`INSERT INTO projects (id, name, created_by) VALUES ('prj_cy', 'Cys', 'cy@example.com')`,
		`INSERT INTO project_members (project_id, email, role, added_by) VALUES ('prj_cy', 'cy@example.com', 'lead', 'cy@example.com')`)
	for _, c := range []struct{ path, body, now, was, is string }{
		{"assets", `{"action":"add_tags","asset_ids":["as_lee"],"tags":["weekly"]}`, `SELECT tags::text FROM portal_assets`, `[]`, `["weekly"]`},
		{"collections", `{"action":"add_to_project","ids":["co_lee"],"args":{"project_ids":["prj_cy"]}}`, `SELECT count(*) FROM project_links`, "0", "1"},
	} {
		id := s.changes("cy", http.MethodPost, "/api/v1/portal/"+c.path+"/bulk", c.body)
		assert.Equal(t, c.is, s.read(c.now), c.path)
		if c.path == "assets" {
			s.exec(`UPDATE portal_shares SET revoked = TRUE WHERE id = 's1'`)
			status, body := s.call("cy", http.MethodPost, "/api/v1/portal/undo/"+id, "")
			assert.Equal(t, http.StatusForbidden, status, "no longer shared: %s", body)
			assert.Equal(t, c.is, s.read(c.now))
			s.exec(`UPDATE portal_shares SET revoked = FALSE WHERE id = 's1'`)
		}
		status, body := s.call("cy", http.MethodPost, "/api/v1/portal/undo/"+id, "")
		assert.Equal(t, http.StatusOK, status, "%s: %s", c.path, body)
		assert.Equal(t, c.was, s.read(c.now), c.path)
	}
}

// danas are things of dana@example.com that hold her address, and what lists
// them.
func (s *served) danas(ownerID string) {
	s.exec(`INSERT INTO users (email, roles, confirmed, email_verified, roles_seen_at, last_seen_at) VALUES ('dana@example.com', '["staff"]', true, true, NOW(), NOW()) ON CONFLICT DO NOTHING`,
		`INSERT INTO identity_subjects (address, subject, from_person) VALUES ('dana@example.com', '`+ownerID+`', TRUE)`,
		`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key) VALUES
			('as_dana', '`+ownerID+`', 'dana@example.com', 'danas-asset', 'text/plain', 'b', 'k'),
			('as_lent', 'sub-lee', 'lee@example.com', 'danas-lent', 'text/plain', 'b', 'k2')`,
		`INSERT INTO portal_shares (id, asset_id, token, created_by, shared_with_email, permission) VALUES ('sh_1', 'as_lent', 'tok-1', 'lee@example.com', 'dana@example.com', 'editor')`,
		`INSERT INTO prompts (id, name, content, scope, owner_email) VALUES ('11111111-1111-1111-1111-111111111111', 'danas-prompt', 'Hello', 'personal', 'dana@example.com')`,
		`INSERT INTO projects (id, name, created_by) VALUES ('prj_dana', 'danas-project', 'dana@example.com')`,
		`INSERT INTO project_members (project_id, email, role, added_by) VALUES ('prj_dana', 'dana@example.com', 'lead', 'dana@example.com')`,
		`INSERT INTO sites (id, name, owner_email, created_by) VALUES ('st_dana', 'danas-site', 'dana@example.com', 'dana@example.com')`,
		`INSERT INTO memory_records (id, created_by, content) VALUES ('mem_dana', 'dana@example.com', 'danas-memory is long enough to be kept')`,
		`INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub, uploader_email)
			VALUES ('res_dana', 'user', '`+ownerID+`', '', 'danas-file.txt', 'danas-file', 'A file', 'text/plain', 1, 'k3', 'mcp://user/`+ownerID+`/danas-file.txt', '`+ownerID+`', 'dana@example.com')`,
		`INSERT INTO access_requests (id, target_type, target_id, requester_id, requester_email, owner_email, message, expires_at)
			VALUES ('ar_dana', 'asset', 'as_dana', 'sub-lee', 'lee@example.com', 'dana@example.com', 'danas-request', NOW() + INTERVAL '1 day')`,
		`INSERT INTO audit_sessions (session_id, user_id, user_email, started_at, last_active_at, call_count, purpose, purpose_at)
			VALUES ('danas-session', '`+ownerID+`', 'dana@example.com', NOW(), NOW(), 1, 'danas-purpose', NOW())`,
	)
}

var danasLists = []string{
	"/api/v1/portal/assets", "/api/v1/portal/shared-with-me", "/api/v1/portal/prompts", "/api/v1/portal/projects", "/api/v1/portal/sites",
	"/api/v1/portal/memory/records", "/api/v1/resources", "/api/v1/portal/access-requests", "/api/v1/portal/sessions/list",
}

// danasRequests open, answer and delete what is hers, in an order in which she
// can do all of it.
var danasRequests = [][3]string{
	{http.MethodGet, "/api/v1/portal/assets/as_dana"},
	{http.MethodGet, "/api/v1/portal/assets/as_lent"},
	{http.MethodGet, "/api/v1/portal/projects/prj_dana"},
	{http.MethodGet, "/api/v1/resources/res_dana"},
	{http.MethodPost, "/api/v1/portal/access-requests/ar_dana/approve", `{"permission":"viewer"}`},
	{http.MethodDelete, "/api/v1/portal/assets/as_dana"},
	{http.MethodDelete, "/api/v1/portal/prompts/11111111-1111-1111-1111-111111111111"},
	{http.MethodDelete, "/api/v1/resources/res_dana"},
	{http.MethodPost, "/api/v1/portal/memory/records/mem_dana/forget"},
	{http.MethodDelete, "/api/v1/portal/memory/records/mem_dana"},
	{http.MethodDelete, "/api/v1/portal/projects/prj_dana"},
	{http.MethodPatch, "/api/v1/portal/sites/danas-site", `{"description":"Changed"}`},
}

// notDanas checks that token sees, reads and deletes nothing of hers.
func (s *served) notDanas(token string) {
	s.t.Helper()
	for _, path := range danasLists {
		status, body := s.call(token, http.MethodGet, path, "")
		assert.Less(s.t, status, 500, "%s: %s", path, body)
		assert.NotContains(s.t, body, "danas-", path)
	}
	for _, c := range danasRequests {
		status, body := s.call(token, c[0], c[1], c[2])
		assert.GreaterOrEqual(s.t, status, 400, "%v: %s", c, body)
		assert.Less(s.t, status, 500, "%v: %s", c, body)
		assert.NotContains(s.t, body, "danas-", "%v", c)
	}
	assert.Equal(s.t, "2 1 1 1 1 1 pending", s.read(`SELECT concat_ws(' ', (SELECT count(*) FROM portal_assets WHERE deleted_at IS NULL),
		(SELECT count(*) FROM prompts WHERE owner_email = 'dana@example.com'), (SELECT count(*) FROM projects), (SELECT count(*) FROM sites),
		(SELECT count(*) FROM resources WHERE deleted_at IS NULL), (SELECT count(*) FROM memory_records WHERE status = 'active'),
		(SELECT status FROM access_requests))`))
}

// An address that the identity provider states as not verified gives nobody
// what belongs to it, anywhere; what a person has under their own id stays.
func TestAnAddressNotVerifiedStandsForNobody_RealDB(t *testing.T) {
	s := serve(t, nil, signIns{
		"dana":     signedIn("sub-dana", "dana@example.com", "staff", true),
		"no-claim": signedIn("sub-dana", "dana@example.com", "staff", nil),
		"other":    signedIn("sub-other", "dana@example.com", "staff", false),
		"text":     signedIn("sub-other", "Dana@Example.com", "staff", "false"),
	})
	s.danas("sub-dana")
	for _, token := range []string{"dana", "no-claim"} {
		for _, path := range danasLists {
			status, body := s.call(token, http.MethodGet, path, "")
			require.Equal(t, http.StatusOK, status, "%s: %s", path, body)
			assert.Contains(t, body, "danas-", "%s as %s", path, token)
		}
	}
	s.exec(`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key) VALUES
		('as_other', 'sub-other', 'dana@example.com', 'made-before', 'text/plain', 'b', 'k9')`)
	_, body := s.call("other", http.MethodGet, "/api/v1/portal/assets", "")
	assert.Contains(t, body, "made-before", "what is held by the user id stays theirs")
	s.exec(`DELETE FROM portal_assets WHERE id = 'as_other'`)
	s.notDanas("other")
	s.notDanas("text")
	status, body := s.call("other", http.MethodGet, "/api/v1/portal/me", "")
	require.Equal(t, http.StatusOK, status, body)
	assert.Contains(t, body, `"unverified_email":"dana@example.com"`)
	// Each of those requests is one that she can make, so their refusal is
	// for who asked.
	for _, c := range danasRequests {
		status, body := s.call("dana", c[0], c[1], c[2])
		assert.Less(t, status, 400, "%v as herself: %s", c, body)
	}
}

// Where the provider's addresses are trusted, a sign-in that says the address is
// not verified, as an app connected long ago keeps saying, is the person's like
// any other. An address of the platform's own domain stays nobody's to state.
func TestATrustedProvidersAddressIsThePerson_RealDB(t *testing.T) {
	s := serve(t, nil, signIns{
		"false":    signedIn("sub-dana", "dana@example.com", "staff", false),
		"text":     signedIn("sub-dana", "dana@example.com", "staff", "false"),
		"no-claim": signedIn("sub-dana", "dana@example.com", "staff", nil),
		"made":     signedIn("sub-other", "dana@unverified.local", "staff", true),
	}, func(cfg *platform.Config) { cfg.Auth.OIDC.TrustEmail = true })
	s.danas("sub-dana")
	s.exec(`UPDATE users SET email_verified = FALSE; UPDATE identity_subjects SET doubted = TRUE`)
	for _, token := range []string{"false", "text", "no-claim"} {
		for _, path := range danasLists {
			status, body := s.call(token, http.MethodGet, path, "")
			require.Equal(t, http.StatusOK, status, "%s: %s", path, body)
			assert.Contains(t, body, "danas-", "%s as %s", path, token)
		}
		_, body := s.call(token, http.MethodGet, "/api/v1/portal/me", "")
		assert.NotContains(t, body, "unverified", token)
	}
	s.becomes("true", `SELECT email_verified::text FROM users WHERE email = 'dana@example.com'`)
	_, body := s.call("made", http.MethodGet, "/api/v1/portal/me", "")
	assert.Contains(t, body, `"unverified_email":"dana@unverified.local"`)
	s.notDanas("made")
	for _, c := range danasRequests {
		status, body := s.call("false", c[0], c[1], c[2])
		assert.Less(t, status, 400, "%v: %s", c, body)
	}
}

// becomes waits for what a sign-in writes in the background.
func (s *served) becomes(want, query string) {
	s.t.Helper()
	require.Eventually(s.t, func() bool { return s.read(query) == want }, 10*time.Second, 50*time.Millisecond, query)
}

// The address of a person is taken back when it is stated as not verified: the
// pair ends, their own key follows them, and one made for nobody known acts for
// nobody until it is confirmed.
func TestAKeyFollowsWhoItWasMadeFor_RealDB(t *testing.T) {
	s := serve(t, []platform.APIKeyDef{{Key: "admin-key", Name: "boss", Roles: []string{"admins"}}}, signIns{
		"other": signedIn("sub-other", "dana@example.com", "staff", false),
		"again": signedIn("sub-other", "dana@example.com", "staff", true),
	})
	s.danas("sub-dana")
	s.exec(`UPDATE identity_subjects SET subject = 'sub-other' WHERE address = 'dana@example.com'`)
	key := func(name string) string {
		status, body := s.call("admin-key", http.MethodPost, "/api/v1/admin/auth/keys", `{"name":"`+name+`","user_email":"dana@example.com"}`)
		require.Equal(t, http.StatusCreated, status, body)
		var made struct {
			Key string `json:"key"`
		}
		require.NoError(t, json.Unmarshal([]byte(body), &made))
		return made.Key
	}
	own, unknown := key("own"), key("unknown")
	s.exec(`UPDATE api_keys SET address_verified = FALSE, user_subject = CASE name WHEN 'own' THEN 'sub-other' ELSE '' END`)
	s.call("other", http.MethodGet, "/api/v1/portal/me", "")
	s.becomes("0", `SELECT count(*) FROM identity_subjects WHERE subject = 'sub-other' AND address = 'dana@example.com'`)
	s.becomes("own", `SELECT COALESCE(string_agg(name, ','), '') FROM api_keys WHERE user_email LIKE '%@unverified.local'`)
	s.exec(`UPDATE identity_subjects SET subject = 'sub-dana' WHERE address = 'dana@example.com'`,
		`INSERT INTO identity_subjects (address, subject, from_person) VALUES ('dana@example.com', 'sub-dana', TRUE) ON CONFLICT DO NOTHING`)
	require.Eventually(t, func() bool {
		status, _ := s.call(own, http.MethodGet, "/api/v1/portal/me", "")
		return status == http.StatusOK
	}, 10*time.Second, 50*time.Millisecond, "every replica reads the keys again")
	s.notDanas(own)
	status, body := s.call(unknown, http.MethodGet, "/api/v1/portal/me", "")
	assert.Equal(t, http.StatusUnauthorized, status, body)

	// Confirmed by an administrator, it is the key of who has the address.
	status, body = s.call("admin-key", http.MethodPost, "/api/v1/admin/api-keys/unknown/confirm", "")
	require.Equal(t, http.StatusOK, status, body)
	_, body = s.call(unknown, http.MethodGet, "/api/v1/portal/prompts", "")
	assert.Contains(t, body, "danas-prompt")

	// No access given to the address the person has now holds for their key, and
	// when their address is verified.
	s.exec(`UPDATE users SET no_access = TRUE WHERE email LIKE '%@unverified.local'`)
	for _, token := range []string{own, "other", "again"} {
		require.Eventually(t, func() bool {
			status, _ := s.call(token, http.MethodGet, "/api/v1/portal/assets", "")
			return status == http.StatusForbidden || status == http.StatusUnauthorized
		}, 10*time.Second, 50*time.Millisecond, token)
	}
	assert.Equal(t, "dana@example.com", s.read(`SELECT email FROM users WHERE email = 'dana@example.com' AND NOT no_access`))
}

// No access given to a person's address holds for a key bound to the address
// they have while theirs is not verified, and so does deleting the person.
func TestNoAccessHoldsForAKeyOfAnUnverifiedAddress_RealDB(t *testing.T) {
	s := serve(t, []platform.APIKeyDef{{Key: "admin-key", Name: "boss", Roles: []string{"admins"}}}, signIns{
		"pat": signedIn("sub-pat", "pat@example.com", "staff", false),
	})
	s.exec(`INSERT INTO users (email, roles, confirmed) VALUES ('pat@example.com', '["staff"]', true)`)
	s.call("pat", http.MethodGet, "/api/v1/portal/me", "")
	s.becomes("1", `SELECT count(*) FROM identity_subjects i JOIN users u ON u.email = i.address WHERE i.subject = 'sub-pat' AND i.stated = 'pat@example.com'`)
	address := s.read(`SELECT address FROM identity_subjects WHERE subject = 'sub-pat'`)
	status, body := s.call("admin-key", http.MethodPost, "/api/v1/admin/auth/keys", `{"name":"pats","user_email":"`+address+`"}`)
	require.Equal(t, http.StatusCreated, status, body)
	var made struct {
		Key string `json:"key"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &made))
	works := func() bool {
		status, _ := s.call(made.Key, http.MethodGet, "/api/v1/portal/assets", "")
		return status == http.StatusOK
	}
	require.True(t, works())
	s.exec(`UPDATE users SET no_access = TRUE WHERE email = 'pat@example.com'`)
	require.Eventually(t, func() bool { return !works() }, 10*time.Second, 50*time.Millisecond)
	s.exec(`UPDATE users SET no_access = FALSE WHERE email = 'pat@example.com'`)
	require.Eventually(t, works, 10*time.Second, 50*time.Millisecond)
	require.NoError(t, user.NewPostgresStore(s.db).Delete(context.Background(), "pat@example.com"))
	assert.False(t, works())
}

// A key acts as itself, whoever its contact is (#3421).
func TestAKeyIsNotItsContact_RealDB(t *testing.T) {
	s := serve(t, []platform.APIKeyDef{
		{Key: "reports-key", Name: "reports", Email: "dana@example.com", Roles: []string{"staff"}},
		{Key: "admin-key", Name: "boss", Roles: []string{"admins"}},
	}, nil)
	s.danas("sub-dana")
	s.notDanas("reports-key")
	_, body := s.call("reports-key", http.MethodGet, "/api/v1/portal/me", "")
	assert.Contains(t, body, "reports@apikey.local")

	status, body := s.call("admin-key", http.MethodPost, "/api/v1/admin/auth/keys", `{"name":"nightly","email":"dana@example.com","roles":["staff"]}`)
	require.Equal(t, http.StatusCreated, status, body)
	var made struct {
		Key   string `json:"key"`
		Email string `json:"email"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &made))
	assert.Equal(t, "dana@example.com", made.Email, "whom to ask")
	assert.Equal(t, "dana@example.com|", s.read(`SELECT contact || '|' || email FROM api_keys WHERE name = 'nightly'`))
	s.notDanas(made.Key)

	// A key with the name of a deleted one is another one.
	first := made.Key
	_, body = s.call(first, http.MethodGet, "/api/v1/portal/me", "")
	require.Contains(t, body, "nightly@apikey.local")
	s.exec(`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key) VALUES ('as_key', 'apikey:nightly', 'nightly@apikey.local', 'keys-asset', 'text/plain', 'b', 'k5')`,
		`INSERT INTO portal_shares (id, asset_id, token, created_by, shared_with_email, permission) VALUES ('sh_key', 'as_lent', 'tok-9', 'lee@example.com', 'nightly@apikey.local', 'viewer')`,
		`INSERT INTO prompts (name, content, scope, owner_email) VALUES ('keys-prompt', 'Hello', 'personal', 'nightly@apikey.local')`,
		`INSERT INTO project_members (project_id, email, role, added_by) VALUES ('prj_dana', 'nightly@apikey.local', 'member', 'dana@example.com')`,
		`INSERT INTO memory_records (id, created_by, content) VALUES ('mem_key', 'nightly@apikey.local', 'keys-memory is long enough to be kept')`)
	lists := func(token string) string {
		var out strings.Builder
		for _, path := range danasLists {
			_, body := s.call(token, http.MethodGet, path, "")
			out.WriteString(body)
		}
		return out.String()
	}
	had := lists(first)
	for _, name := range []string{"keys-asset", "danas-lent", "keys-prompt", "danas-project", "keys-memory"} {
		assert.Contains(t, had, name)
	}
	status, body = s.call("admin-key", http.MethodDelete, "/api/v1/admin/auth/keys/nightly", "")
	require.Equal(t, http.StatusOK, status, body)
	status, body = s.call("admin-key", http.MethodPost, "/api/v1/admin/auth/keys", `{"name":"nightly","roles":["staff"]}`)
	require.Equal(t, http.StatusCreated, status, body)
	require.NoError(t, json.Unmarshal([]byte(body), &made))
	assert.Regexp(t, `^nightly~[0-9a-f]{8}@apikey\.local$`, made.Email)
	has := lists(made.Key)
	assert.NotContains(t, has, "keys-")
	assert.NotContains(t, has, "danas-")
	s.exec(`DELETE FROM portal_assets WHERE id = 'as_key'`, `DELETE FROM prompts WHERE name = 'keys-prompt'`)

	// A key a person made for themselves acts for that person.
	status, body = s.call("admin-key", http.MethodPost, "/api/v1/admin/auth/keys", `{"name":"danas-own","user_email":"dana@example.com"}`)
	require.Equal(t, http.StatusCreated, status, body)
	require.NoError(t, json.Unmarshal([]byte(body), &made))
	_, body = s.call(made.Key, http.MethodGet, "/api/v1/portal/prompts", "")
	assert.Contains(t, body, "danas-prompt")
}
