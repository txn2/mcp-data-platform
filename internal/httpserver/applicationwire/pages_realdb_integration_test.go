//go:build integration

package applicationwire

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appidentity"
	"github.com/txn2/mcp-data-platform/internal/application/appsecret"
	"github.com/txn2/mcp-data-platform/internal/application/appstore"
	"github.com/txn2/mcp-data-platform/internal/application/appwire"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

const (
	dana     = "dana@example.com"
	sam      = "sam@example.com"
	theAdmin = "admin@example.com"
	scriptID = "11111111-1111-1111-1111-111111111111"
)

type page struct {
	t   *testing.T
	mux http.Handler
	// service is the address of a sign-in service.
	service string
}

// call makes a request as somebody and reads the answer's JSON.
func (p page) call(who, method, path, body string, header ...string) (int, map[string]any) {
	p.t.Helper()
	r := httptest.NewRequestWithContext(context.Background(), method, "/api/v1/portal/"+path, strings.NewReader(body))
	if who != "" {
		roles := []string{}
		if who == theAdmin {
			roles = []string{"admin"}
		}
		r = r.WithContext(portal.ContextWithUser(r.Context(), &portal.User{Email: who, UserID: who, Roles: roles}))
	}
	for i := 0; i+1 < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	p.mux.ServeHTTP(w, r)
	out := map[string]any{}
	require.NoError(p.t, json.Unmarshal(w.Body.Bytes(), &out), w.Body.String())
	return w.Code, out
}

// byTool is the answer to a request a tool makes for an administrator.
func (p page) byTool(method, path, body string) int {
	ctx := portal.ContextWithUser(selfcall.MarkTool(context.Background()), &portal.User{Email: theAdmin, UserID: theAdmin, Roles: []string{"admin"}})
	w := httptest.NewRecorder()
	p.mux.ServeHTTP(w, httptest.NewRequestWithContext(ctx, method, "/api/v1/portal/"+path, strings.NewReader(body)))
	return w.Code
}

func (p page) ok(who, method, path, body string, header ...string) map[string]any {
	p.t.Helper()
	code, out := p.call(who, method, path, body, header...)
	require.Equal(p.t, http.StatusOK, code, "%v", out)
	return out
}

func rowsIn(out map[string]any, key string) []map[string]any {
	rows := []map[string]any{}
	list, _ := out[key].([]any)
	for _, v := range list {
		row, _ := v.(map[string]any)
		rows = append(rows, row)
	}
	return rows
}

func seeded(t *testing.T) (page, *sql.DB) {
	t.Helper()
	db := testdb.New(t)
	for _, q := range []string{
		`INSERT INTO users (email, first_name, last_name) VALUES ('dana@example.com', 'Dana', 'Reyes')`,
		`INSERT INTO applications (id, name, description, owner_email, created_by, current_release) VALUES
			('app_shop', 'shop', 'Orders and deliveries', 'dana@example.com', 'dana@example.com', 0),
			('app_empty', 'empty', '', 'sam@example.com', 'sam@example.com', 0)`,
		`INSERT INTO scripts (id, name, display_name, owner_email, version) VALUES ('11111111-1111-1111-1111-111111111111', 'send-order', 'Send orders', 'dana@example.com', 1),
			('22222222-2222-2222-2222-222222222222', 'print', '', 'dana@example.com', 1), ('33333333-3333-3333-3333-333333333333', 'sams-secret', '', 'sam@example.com', 1)`,
		`INSERT INTO script_versions (script_id, version, source_code, author) VALUES ('11111111-1111-1111-1111-111111111111', 1, 'pass', 'dana@example.com')`,
		`UPDATE scripts SET source_code = E'base = platform.env("API_BASE")\nkey = platform.env(''SUPPLIER_KEY'')' WHERE name = 'send-order'`,
		`INSERT INTO application_parts (application_id, kind, part_id, added_by) VALUES ('app_shop', 'script', '11111111-1111-1111-1111-111111111111', 'dana@example.com')`,
		`INSERT INTO application_releases (application_id, number, action, note, created_by, changes) VALUES
			('app_shop', 1, 'release', 'First', 'dana@example.com', '{}'), ('app_shop', 2, 'release', 'Second', 'dana@example.com', '{}')`,
		`INSERT INTO application_release_pins (application_id, number, kind, part_id, version) VALUES ('app_shop', 1, 'script', '11111111-1111-1111-1111-111111111111', 1), ('app_shop', 2, 'script', '11111111-1111-1111-1111-111111111111', 1)`,
		`INSERT INTO application_environments (application_id, name, position, release, schema_name) VALUES ('app_shop', 'dev', 0, 2, ''), ('app_shop', 'prod', 1, 1, '')`,
		`UPDATE applications SET current_release = 1 WHERE id = 'app_shop'`,
	} {
		_, err := db.ExecContext(context.Background(), q)
		require.NoError(t, err, q)
	}
	mux := http.NewServeMux()
	service := httptest.NewTLSServer(http.HandlerFunc(signInService))
	t.Cleanup(service.Close)
	identity := appidentity.New(appidentity.NewPostgresStore(db), secretsOfTest{}, service.Client(), true)
	register(mux, func(h http.Handler) http.Handler { return h }, appwire.Deps{
		DB: db, Identity: identity, PersonaOf: func([]string) string { return "member" },
	}, routes{
		origins: func(context.Context, *application.Application, string) []string {
			return []string{"https://shop.pages.example.com"}
		},
		isAdmin: func(roles []string) bool { return len(roles) > 0 },
		reaches: func(context.Context, application.Actor) []string { return []string{"supplier-api", "warehouse"} },
		secrets: &appsecret.Service{Apps: appstore.New(db), Secrets: secretstore.NewStore(db, nil)}, personaOf: func([]string) string { return "member" },
	})
	return page{t: t, service: service.URL, mux: basedon.Guard("/api/v1/", mux)}, db
}

func TestPages_List_RealDB(t *testing.T) {
	p, _ := seeded(t)
	var out map[string]any
	require.Eventually(t, func() bool {
		out = p.ok(sam, "GET", "application-list?sort=name", "")
		return out["reading"].(float64) == 0
	}, 5*time.Second, 50*time.Millisecond)
	assert.InDelta(t, 2, out["total"], 0)
	rows := rowsIn(out, "items")
	require.Len(t, rows, 2)
	assert.Equal(t, "empty", rows[0]["name"])
	assert.Equal(t, []any{map[string]any{"kind": "nothing"}}, rows[0]["notes"])
	assert.Equal(t, []any{}, rows[1]["projects"])

	for query, want := range map[string]int{
		"q=reyes": 1, "q=deliver": 1, "f.owner=" + sam: 1, "f.project=none": 2, "f.status=nothing": 1,
		"f.attention=no&f.status=nothing": 1, "f.attr.x.y=z": 0, "f.updated=1h": 2, "f.schema=no": 2, "f.schema=yes": 0,
	} {
		assert.InDelta(t, want, p.ok(sam, "GET", "application-list?"+query, "")["total"], 0, query)
	}
	code, _ := p.call(sam, "GET", "application-list?f.secret=x", "")
	assert.Equal(t, http.StatusBadRequest, code)
	code, _ = p.call("", "GET", "application-list", "")
	assert.Equal(t, http.StatusUnauthorized, code)
}

// A migration that failed in an environment is the first thing its row says,
// to everyone, without the migration's name (#3366).
func TestPages_List_AFailedMigration_RealDB(t *testing.T) {
	p, db := seeded(t)
	for _, q := range []string{
		`UPDATE applications SET connection = 'orders', schema_name = 'shop' WHERE id = 'app_shop'`,
		`UPDATE application_environments SET schema_name = 'shop_dev' WHERE application_id = 'app_shop' AND name = 'dev'`,
		`INSERT INTO appdb_migrations (connection, schema_name, version, name, up_sql, checksum) VALUES ('orders', 'shop', 4, 'hidden name', 'SELECT 1', 'x')`,
		`INSERT INTO appdb_migration_events (connection, schema_name, version, event, actor, detail) VALUES ('orders', 'shop_dev', 4, 'applied', 'x', ''), ('orders', 'shop', 4, 'failed', 'x', 'hidden detail')`,
	} {
		_, err := db.ExecContext(context.Background(), q)
		require.NoError(t, err, q)
	}
	out := p.ok(sam, "GET", "application-list?f.status=failed_migration&f.attention=yes", "")
	rows := rowsIn(out, "items")
	require.Len(t, rows, 1, "%v", out)
	assert.Equal(t, map[string]any{"kind": "failed_migration", "environment": "prod", "version": 4.0}, rows[0]["notes"].([]any)[0])
	raw, err := json.Marshal(out)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "hidden")

	_, err = db.ExecContext(context.Background(), `INSERT INTO appdb_migration_events (connection, schema_name, version, event, actor) VALUES ('orders', 'shop', 4, 'applied', 'x')`)
	require.NoError(t, err)
	assert.InDelta(t, 0, p.ok(sam, "GET", "application-list?f.status=failed_migration", "")["total"], 0, "it applied since")
}

// The secrets an owner may name are those of their persona and connections;
// a member who does not manage the application is told of none (#3377).
func TestPages_UsableSecrets_RealDB(t *testing.T) {
	p, db := seeded(t)
	_, err := db.ExecContext(context.Background(), `INSERT INTO gateway_secrets (name, description, value, allow_connections, allow_personas) VALUES
		('supplier-key', 'told to nobody', 'sealed', '{supplier-api,finance}', '{}'),
		('for-members', '', 'sealed', '{warehouse}', '{member}'),
		('for-sellers', '', 'sealed', '{warehouse}', '{seller}'),
		('elsewhere', '', 'sealed', '{finance}', '{}')`)
	require.NoError(t, err)
	names := func(out map[string]any) []string {
		got := []string{}
		for _, r := range rowsIn(out, "items") {
			got = append(got, r["name"].(string))
		}
		return got
	}
	mine := p.ok(dana, "GET", "applications/shop/secrets/usable", "")
	assert.Equal(t, []string{"for-members", "supplier-key"}, names(mine))
	assert.InDelta(t, 2, mine["all"], 0)
	assert.Equal(t, []any{"supplier-api"}, rowsIn(mine, "items")[1]["connections"])
	raw, err := json.Marshal(mine)
	require.NoError(t, err)
	for _, never := range []string{"sealed", "told to nobody", "finance", "sellers"} {
		assert.NotContains(t, string(raw), never)
	}
	assert.Equal(t, []string{"for-members", "for-sellers", "supplier-key"}, names(p.ok(theAdmin, "GET", "applications/shop/secrets/usable", "")))
	code, out := p.call(sam, "GET", "applications/shop/secrets/usable", "")
	assert.Equal(t, http.StatusForbidden, code)
	assert.NotContains(t, out, "items")
	code, _ = p.call(dana, "GET", "applications/none/secrets/usable", "")
	assert.Equal(t, http.StatusNotFound, code)
}

func TestPages_NameAvailable_RealDB(t *testing.T) {
	p, db := seeded(t)
	_, err := db.ExecContext(context.Background(), `INSERT INTO sites (id, name, owner_email, created_by) VALUES ('s1', 'hidden-site', 'sam@example.com', 'sam@example.com')`)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"available": true}, p.ok(dana, "GET", "application-name-available?name=returns", ""))
	assert.Equal(t, "An application with this name exists. Choose another name.", p.ok(dana, "GET", "application-name-available?name=shop", "")["reason"])
	site := p.ok(dana, "GET", "application-name-available?name=hidden-site", "")
	assert.Equal(t, false, site["available"])
	assert.NotContains(t, site["reason"], "site", "what has the name is not told")
	for _, bad := range []string{"", "Shop", "a--b", strings.Repeat("a", 64)} {
		out := p.ok(dana, "GET", "application-name-available?name="+bad, "")
		assert.Equal(t, false, out["available"], bad)
		assert.NotEmpty(t, out["reason"], bad)
	}
}

func TestPages_Environments_RealDB(t *testing.T) {
	p, _ := seeded(t)
	p.ok(dana, "PUT", "applications/shop/variables/API_BASE/values", `{"values":{"":"warehouse","prod":"supplier-api"}}`)
	got := rowsIn(p.ok(dana, "GET", "applications/shop/environment-facts", ""), "environments")
	require.Len(t, got, 2)
	assert.Equal(t, []any{"warehouse"}, got[0]["connections"])
	assert.Equal(t, []any{"supplier-api"}, got[1]["connections"])
	assert.InDelta(t, 1, got[1]["behind"], 0)
	assert.InDelta(t, 2, got[1]["promote"], 0)
	assert.Equal(t, "dev", got[1]["before"])

	others := rowsIn(p.ok(sam, "GET", "applications/shop/environment-facts", ""), "environments")
	assert.Nil(t, others[0]["connections"], "a member who does not own it is not told what the variables name")

	code, _ := p.call(sam, "GET", "applications/shop/environments/dev/preview?action=promote", "")
	assert.Equal(t, http.StatusForbidden, code, "administrators promote, and the owner asks one to (#3753)")
	assert.Equal(t, "prod", p.ok(dana, "GET", "applications/shop/environments/dev/preview?action=promote", "")["environment"], "the owner reads what they ask for")
	move := p.ok(theAdmin, "GET", "applications/shop/environments/dev/preview?action=promote", "")
	assert.Equal(t, "prod", move["environment"])
	assert.Equal(t, true, move["same"], "both releases run the same version")
	code, out := p.call(theAdmin, "GET", "applications/shop/rollback-preview", "")
	assert.Equal(t, http.StatusUnprocessableEntity, code, "%v", out)
	for _, bad := range []string{"action=x", "action=rollback&release=x"} {
		code, _ = p.call(theAdmin, "GET", "applications/shop/environments/dev/preview?"+bad, "")
		assert.Equal(t, http.StatusBadRequest, code, bad)
	}
	back := p.ok(theAdmin, "GET", "applications/shop/environments/dev/preview?action=rollback", "")
	assert.InDelta(t, 1, back["release"], 0)
	assert.Nil(t, back["recorded_as"], "only the last environment records a rollback")

	next := p.ok(sam, "GET", "applications/shop/next-release", "")
	assert.InDelta(t, 3, next["number"], 0)
	assert.Equal(t, "dev", next["environment"])
	assert.InDelta(t, 2, p.ok(sam, "GET", "applications/shop/releases/list", "")["total"], 0)
}

func TestPages_Parts_RealDB(t *testing.T) {
	p, _ := seeded(t)
	code, _ := p.call(sam, "GET", "applications/shop/candidates/list", "")
	assert.Equal(t, http.StatusForbidden, code)
	got := rowsIn(p.ok(dana, "GET", "applications/shop/candidates/list", ""), "items")
	require.Len(t, got, 1, "not the one it has, nor another person's")
	id, _ := got[0]["id"].(string)

	out := p.ok(dana, "POST", "applications/shop/parts/bulk",
		`{"action":"add","ids":["script:`+id+`","script:33333333-3333-3333-3333-333333333333","asset:a1"]}`)
	assert.Len(t, out["applied"], 1, "%v", out)
	assert.Len(t, out["skipped"], 2)
	code, _ = p.call(dana, "POST", "applications/shop/parts/bulk", `{"action":"add","ids":["nonsense"]}`)
	assert.Equal(t, http.StatusBadRequest, code)
	out = p.ok(sam, "POST", "applications/shop/parts/bulk", `{"action":"remove","ids":["script:`+id+`"]}`)
	assert.Empty(t, out["applied"], "a member who does not own it removes nothing")
	out = p.ok(dana, "POST", "applications/shop/parts/bulk", `{"action":"remove","ids":["script:`+id+`"]}`)
	assert.Len(t, out["applied"], 1, "%v", out)
}

func TestPages_Variables_RealDB(t *testing.T) {
	p, db := seeded(t)
	_, err := db.ExecContext(context.Background(), `INSERT INTO gateway_secrets (name, value) VALUES ('supplier-key', 'sealed')`)
	require.NoError(t, err)
	const path = "applications/shop/variables/SUPPLIER_KEY/values"
	p.ok(dana, "PUT", path, `{"new":true,"values":{"":"{{secret:supplier-key}}","prod":"{{secret:gone}}"}}`)
	got := rowsIn(p.ok(dana, "GET", "applications/shop/variables/list", ""), "variables")
	require.Len(t, got, 1)
	values := rowsIn(got[0], "values")
	require.Len(t, values, 2)
	there := map[any]any{}
	for _, v := range values {
		s := rowsIn(v, "secrets")
		require.Len(t, s, 1)
		there[s[0]["name"]] = s[0]["exists"]
	}
	assert.Equal(t, map[any]any{"supplier-key": true, "gone": false}, there)
	assert.Equal(t, []any{map[string]any{"id": scriptID, "name": "Send orders"}}, got[0]["read_by"])

	code, out := p.call(dana, "PUT", path, `{"new":true,"values":{"":"x"}}`)
	assert.Equal(t, http.StatusConflict, code)
	assert.Contains(t, out["detail"], "already exists")

	// Another person saved first.
	first, _ := got[0]["version"].(string)
	p.ok(theAdmin, "PUT", path, `{"values":{"prod":"x"}}`)
	code, out = p.call(dana, "PUT", path, `{"values":{"":"mine"}}`, "If-Match", first)
	assert.Equal(t, http.StatusConflict, code)
	assert.Equal(t, theAdmin, out["changed_by"])
	got = rowsIn(p.ok(dana, "GET", "applications/shop/variables/list", ""), "variables")
	assert.Len(t, got[0]["values"], 1, "an environment left out has no value of its own afterwards")

	for _, who := range []string{sam} {
		for _, c := range [][3]string{{"GET", "applications/shop/variables/list", ""}, {"PUT", path, `{"values":{"":"x"}}`}, {"DELETE", path, ""}} {
			code, _ = p.call(who, c[0], c[1], c[2])
			assert.Equal(t, http.StatusForbidden, code, c[0])
		}
	}
	for _, bad := range []string{`{"values":{}}`, `{"values":{"test":"x"}}`, `{"values":{"":"` + strings.Repeat("a", 9000) + `"}}`} {
		code, _ = p.call(dana, "PUT", path, bad)
		assert.Equal(t, http.StatusUnprocessableEntity, code)
	}
	assert.Empty(t, rowsIn(p.ok(dana, "DELETE", path, ""), "variables"))
	code, _ = p.call(dana, "DELETE", path, "")
	assert.Equal(t, http.StatusUnprocessableEntity, code)
}

// A release sent with Prefer: respond-async is a job, whose answer only the
// one who started it reads.
func TestPages_Job_RealDB(t *testing.T) {
	p, _ := seeded(t)
	code, job := p.call(dana, "POST", "applications/shop/release", `{"note":"n"}`, "Prefer", "respond-async")
	require.Equal(t, http.StatusAccepted, code, "%v", job)
	id, _ := job["id"].(string)
	require.Eventually(t, func() bool {
		job = p.ok(dana, "GET", "application-jobs/"+id, "")
		return job["status"] != "running"
	}, 5*time.Second, 20*time.Millisecond)
	assert.Contains(t, []any{"done", "failed"}, job["status"])
	code, _ = p.call(sam, "GET", "application-jobs/"+id, "")
	assert.Equal(t, http.StatusNotFound, code)
	last, _ := p.ok(sam, "GET", "applications/app_shop/job", "")["job"].(map[string]any)
	assert.Equal(t, id, last["id"], "by the id as well as by the name")
	last, _ = p.ok(sam, "GET", "applications/shop/job", "")["job"].(map[string]any)
	assert.Equal(t, id, last["id"])
	assert.NotContains(t, last, "answer")
}

// secretsOfTest holds the client secret under its name.
type secretsOfTest struct{}

func (secretsOfTest) UseValue(_ context.Context, name, _, _ string, _ bool) (string, error) {
	return "value of " + name, nil
}

// signInService accepts the client "shop" with one secret.
func signInService(w http.ResponseWriter, r *http.Request) {
	base := "https://" + r.Host
	switch r.URL.Path {
	case "/.well-known/openid-configuration":
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": base, "authorization_endpoint": base + "/auth", "token_endpoint": base + "/token", "jwks_uri": base + "/keys",
		})
	case "/keys":
		key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		point, _ := key.PublicKey.Bytes()
		enc := base64.RawURLEncoding.EncodeToString
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]any{"kid": "k", "kty": "EC", "crv": "P-256", "x": enc(point[1:33]), "y": enc(point[33:])}}})
	case "/token":
		id, secret, _ := r.BasicAuth()
		w.WriteHeader(http.StatusBadRequest)
		if id == "shop" && secret == "value+of+good" {
			_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		_, _ = w.Write([]byte(`{"error":"invalid_client","error_description":"tell nobody"}`))
	default:
		http.NotFound(w, r)
	}
}

func TestPages_SignIn_RealDB(t *testing.T) {
	p, db := seeded(t)
	const at = "applications/shop/environments/prod/sign-in"
	for _, q := range []string{
		`INSERT INTO gateway_secrets (name, value, allow_connections, allow_personas) VALUES
			('good', 'sealed', '{application_identity}', '{}'), ('for-finance', 'sealed', '{application_identity}', '{finance}'), ('other', 'sealed', '{crm}', '{}')`,
		`INSERT INTO application_sessions (id_hash, public_id, application_id, environment, issuer, subject, email, email_verified, name, claims, created_at, last_seen_at, expires_at, idle_seconds) VALUES
			('h1', 's1', 'app_shop', 'prod', 'i', '8f2c', 'kim@supplier.example.com', TRUE, 'Kim Park', '{"secret_claim":"x"}', NOW(), NOW(), NOW() + INTERVAL '1 hour', 600),
			('h2', 's2', 'app_shop', 'prod', 'i', '9a1b', '', FALSE, '', '{}', NOW(), NOW() - INTERVAL '5 minutes', NOW() + INTERVAL '1 hour', 600),
			('h3', 's3', 'app_shop', 'prod', 'i', 'idle', '', FALSE, '', '{}', NOW(), NOW() - INTERVAL '20 minutes', NOW() + INTERVAL '1 hour', 600),
			('h4', 's4', 'app_shop', 'dev', 'i', 'dev', '', FALSE, '', '{}', NOW(), NOW(), NOW() + INTERVAL '1 hour', 600)`,
		`INSERT INTO approval_requests (id, subject_kind, purpose, application_id, target, source_sha256, requester_email, version) VALUES
			('apr_1', 'application_environment', 'application_identity', 'app_shop', 'prod', 'x', 'dana@example.com', 0)`,
	} {
		_, err := db.ExecContext(context.Background(), q)
		require.NoError(t, err, q)
	}
	got := p.ok(dana, "GET", at, "")
	assert.Equal(t, []any{"https://shop.pages.example.com/_auth/app/callback"}, got["callbacks"])
	assert.Equal(t, []any{"good"}, got["secrets"], "not the ones for something or somebody else")
	assert.InDelta(t, 2, got["signed_in"], 0)
	assert.Equal(t, false, got["may_check"])
	approval, _ := got["approval"].(map[string]any)
	assert.Equal(t, "apr_1", approval["id"])

	list := p.ok(dana, "GET", "applications/shop/environments/prod/sessions/list?sort=name", "")
	assert.InDelta(t, 2, list["total"], 0)
	names := []any{}
	for _, row := range rowsIn(list, "items") {
		names = append(names, row["name"])
		assert.NotContains(t, row, "claims")
	}
	assert.Equal(t, []any{"", "Kim Park"}, names, "a person without a name is ordered by the ID")
	assert.InDelta(t, 1, p.ok(dana, "GET", "applications/shop/environments/prod/sessions/list?q=9a1", "")["total"], 0)

	body := func(client, secret string) string {
		return `{"issuer":"` + p.service + `","client_id":"` + client + `","client_secret":"` + secret + `"}`
	}
	for _, who := range []string{dana, sam} {
		for _, path := range []string{at + "/check-address", at + "/test"} {
			code, _ := p.call(who, "POST", path, body("shop", "good"))
			assert.Equal(t, http.StatusForbidden, code, who+" "+path)
		}
	}
	code, _ := p.call(sam, "GET", at, "")
	assert.Equal(t, http.StatusForbidden, code)
	code, _ = p.call(sam, "GET", "applications/shop/environments/prod/sessions/list", "")
	assert.Equal(t, http.StatusForbidden, code)

	found := p.ok(theAdmin, "POST", at+"/check-address", body("", ""))
	assert.Equal(t, "found", found["outcome"])
	assert.Equal(t, strings.TrimPrefix(p.service, "https://"), found["host"])
	assert.Equal(t, "no_answer", p.ok(theAdmin, "POST", at+"/check-address", `{"issuer":"`+p.service+`/elsewhere"}`)["outcome"])
	unsaved := p.ok(theAdmin, "POST", at+"/test", body("shop", "good"))
	assert.Equal(t, "not_saved", unsaved["outcome"], "a stored secret goes to no service that is not saved here")
	assert.Contains(t, unsaved["detail"], "Save the settings first or enter the secret")
	typed := func(secret string) string {
		return `{"issuer":"` + p.service + `","client_id":"shop","typed_secret":"` + secret + `"}`
	}
	assert.Equal(t, "works", p.ok(theAdmin, "POST", at+"/test", typed("value of good"))["outcome"], "a typed one is the person's own")
	assert.Equal(t, "refused", p.ok(theAdmin, "POST", at+"/test", typed("wrong"))["outcome"])
	code, _ = p.call(theAdmin, "POST", at+"/test", typed(strings.Repeat("x", 5000)))
	assert.Equal(t, http.StatusUnprocessableEntity, code)
	for _, path := range []string{at + "/check-address", at + "/test"} {
		assert.Equal(t, http.StatusForbidden, p.byTool("POST", path, typed("value of good")), "a person checks it, whoever the tool works for")
	}
	code, _ = p.call(theAdmin, "POST", at+"/check-address", `{"issuer":"ftp://x"}`)
	assert.Equal(t, http.StatusUnprocessableEntity, code)

	// A sign-in service saved by one person is not replaced unseen by another.
	version, _ := got["version"].(string)
	const put = "applications/shop/environments/prod/identity"
	saved := p.ok(theAdmin, "PUT", put, body("shop", "good"), "If-Match", version)
	assert.Equal(t, "saved", saved["status"])
	code, out := p.call(dana, "PUT", put, body("shop2", "good"), "If-Match", version)
	assert.Equal(t, http.StatusConflict, code, "%v", out)
	assert.Equal(t, theAdmin, out["changed_by"])
	assert.Equal(t, "works", p.ok(theAdmin, "POST", at+"/test", body("shop", "good"))["outcome"])
	refused := p.ok(theAdmin, "POST", at+"/test", body("shop", "bad"))
	assert.Equal(t, "refused", refused["outcome"])
	assert.NotContains(t, refused["detail"], "tell nobody", "the service's own words are not repeated")
	provider, _ := saved["provider"].(map[string]any)
	assert.Equal(t, provider["version"], p.ok(dana, "GET", at, "")["version"])
	code, _ = p.call(theAdmin, "DELETE", put, "", "If-Match", version)
	assert.Equal(t, http.StatusConflict, code)
	p.ok(theAdmin, "DELETE", put, "")
	assert.InDelta(t, 0, p.ok(dana, "GET", at, "")["signed_in"], 0)
}
