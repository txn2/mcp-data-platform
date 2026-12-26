//go:build integration

package secretapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/admin/secretneeds"
	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/botcheck"
	"github.com/txn2/mcp-data-platform/internal/connserved"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform/fieldcrypt"
)

const admin = "sam@example.com"

// world is the pages over a database, with a warehouse and a shop.
type world struct {
	t     *testing.T
	db    *sql.DB
	mux   *http.ServeMux
	store *secretstore.Store
	steps *undo.Steps
	log   *keptEvents
	now   time.Time
	// names are what the connections name, and connsErr why they cannot be read.
	names    map[string][]string
	connsErr error
}

func newWorld(t *testing.T) *world {
	t.Helper()
	db := testdb.New(t)
	enc, err := fieldcrypt.NewFieldEncryptor([]byte("0123456789abcdef0123456789abcdef"))
	require.NoError(t, err)
	w := &world{t: t, db: db, mux: http.NewServeMux(), store: secretstore.NewStore(db, fieldcrypt.NewRestFieldEncryptor(enc)), steps: undo.New(db), log: &keptEvents{}, now: time.Now(), names: map[string][]string{}}
	personas := persona.NewRegistry()
	for _, name := range []string{"admin", "analyst", "finance"} {
		require.NoError(t, personas.Register(&persona.Persona{Name: name, Roles: []string{name + "_role"}}))
	}
	Register(w.mux, func(h http.Handler) http.Handler { return h }, Config{
		Store: w.store, Author: func(*http.Request) string { return admin }, Trail: adminchange.Trail{Audit: w.log, Steps: w.steps, DB: db},
		Pages: &Pages{
			Store: w.store, DB: db, Now: func() time.Time { return w.now },
			Connections: func(context.Context) ([]connserved.Connection, error) {
				return []connserved.Connection{{Kind: "api", Name: "shop"}, {Kind: "trino", Name: "warehouse"}}, w.connsErr
			},
			Needs: secretneeds.Finder{DB: db, Personas: personas, Connections: func(context.Context) ([]secretneeds.Connection, error) {
				return []secretneeds.Connection{{Kind: "api", Name: "shop", FilledFor: "shop", Names: w.names["shop"]}, {Kind: "trino", Name: "warehouse", FilledFor: "warehouse", Names: w.names["warehouse"]}}, nil
			}},
			Rules: secretneeds.Rules{Personas: personas, AdminPersona: "admin"},
		},
	})
	return w
}

func (w *world) exec(stmts ...string) {
	w.t.Helper()
	for _, stmt := range stmts {
		_, err := w.db.ExecContext(context.Background(), stmt)
		require.NoError(w.t, err, stmt)
	}
}

// automation is one that sends the secret in text to the shop, run as persona.
func (w *world) automation(id, name, persona, text string) {
	w.t.Helper()
	w.exec(`INSERT INTO scripts (id, name, display_name, owner_email) VALUES ('` + id + `', '` + strings.ToLower(name) + `', '` + name + `', 'ann@example.com')`)
	_, err := w.db.ExecContext(context.Background(), `INSERT INTO script_versions (script_id, version, source_code, status, author_roles) VALUES ($1, 1, $2, 'applied', ARRAY[$3])`,
		id, `r = platform.call("api_invoke_endpoint", {"connection": "shop", "method": "GET", "path": "/", "headers": {"X-Key": "`+text+`"}})`, persona+"_role")
	require.NoError(w.t, err)
}

func (w *world) call(method, path, body string) (int, string) {
	rec := httptest.NewRecorder()
	w.mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), method, secretsPath+path, strings.NewReader(body)))
	return rec.Code, rec.Body.String()
}

// answerOf answers a new T, so that nothing of an earlier answer stays in it.
func answerOf[T any](w *world, method, path, body string) T {
	w.t.Helper()
	var into T
	code, got := w.call(method, path, body)
	require.Less(w.t, code, 300, got)
	require.NoError(w.t, json.Unmarshal([]byte(got), &into))
	return into
}

func (w *world) row(name string) Row {
	w.t.Helper()
	for _, r := range answerOf[Rows](w, "GET", "/list", "").Secrets {
		if r.Name == name {
			return r
		}
	}
	require.Fail(w.t, "not in the list", name)
	return Row{}
}

// The secrets of applications are in the list by name, counted by the people
// who saved their own, and have no page here.
func TestSecretsOfApplications_RealDB(t *testing.T) {
	w := newWorld(t)
	w.exec(`INSERT INTO applications (id, name, owner_email, created_by, secret_connections) VALUES ('app_1', 'store-app', 'ann@example.com', 'ann@example.com', '{shop}')`,
		`INSERT INTO application_variables (application_id, name, value) VALUES ('app_1', 'KEY', 'Bearer {{secret:app/store-app/erp}}'), ('app_1', 'GONE', '{{secret:app/store-app/never-saved}}')`)
	for _, a := range []secretstore.AppWrite{
		{Application: "app_1", Secret: "erp"},
		{Application: "app_1", Secret: "mail", Person: "ann@example.com"},
		{Application: "app_1", Secret: "mail", Person: "bo@example.com"},
		{Application: "app_deleted", Secret: "left"},
	} {
		a.AppName, a.Value, a.Connections, a.Actor = "store-app", planted, []string{"shop"}, "ann@example.com"
		_, err := w.store.PutApp(t.Context(), a)
		require.NoError(t, err)
	}
	list := answerOf[Rows](w, "GET", "/list?q=store-app", "")
	require.Len(t, list.Secrets, 2, "neither one nobody saved nor one of an application that is gone")
	erp, mail := list.Secrets[0], list.Secrets[1]
	assert.Equal(t, "app/store-app/erp", erp.Name)
	assert.Equal(t, "{{secret:app/store-app/erp}}", erp.Placeholder)
	assert.Equal(t, "/portal/applications/store-app", erp.Href)
	assert.Equal(t, StateWorks, erp.State)
	assert.Equal(t, 1, erp.UsedBy.Applications)
	assert.Equal(t, []string{"shop"}, erp.AllowConnections)
	assert.Equal(t, []int{0, 2}, []int{erp.People, mail.People})
	assert.Zero(t, list.NotStored)
	for query, want := range map[string]int{"f.persona=own_runs": 2, "f.sent_to=shop": 2, "f.state=works": 2, "f.persona=all": 0} {
		assert.Equal(t, want, answerOf[Rows](w, "GET", "/list?"+query, "").Total, query)
	}
	assert.Equal(t, "Only runs of its automation", list.Filters["persona"][0].Label)
	code, _ := w.call("GET", "/app%2Fstore-app%2Ferp/details", "")
	assert.Equal(t, http.StatusNotFound, code)
}

// One place says what most matters there: its connection's own sign-in, else
// whether any automation can send the secret, whatever the others are called.
func TestWhatHappensAtADestination_RealDB(t *testing.T) {
	w := newWorld(t)
	const text = "{{secret:shop-key}}"
	w.exec(`INSERT INTO bot_checks (name, provider, secret_name, difficulty, max_difficulty, rate_threshold, challenge_ttl_seconds) VALUES ('visitors', 'turnstile', 'site-key', 1, 1, 1, 60)`)
	var one Details
	status := func(name string) string {
		t.Helper()
		one = answerOf[Details](w, "GET", "/"+name+"/details", "")
		require.Len(t, one.SentTo, 1)
		return one.SentTo[0].Status
	}
	answerOf[Saved](w, "PUT", "/shop-key", `{"value":"`+planted+`","allow_connections":["shop"],"allow_personas":["analyst"]}`)
	assert.Empty(t, status("shop-key"), "nothing there uses it")
	assert.True(t, one.SentTo[0].Exists)
	assert.Equal(t, "/portal/admin/connections/api/shop", one.SentTo[0].Href)

	w.automation("00000000-0000-0000-0000-0000000000a1", "Zebra", "finance", text)
	assert.Equal(t, StatusCannot, status("shop-key"))
	w.automation("00000000-0000-0000-0000-0000000000a2", "Orders", "analyst", text)
	assert.Equal(t, StatusAutomations, status("shop-key"), "Orders sends it, though Zebra may not")
	w.automation("00000000-0000-0000-0000-0000000000a3", "Aardvark", "finance", text)
	assert.Equal(t, StatusAutomations, status("shop-key"))
	assert.Equal(t, 2, one.CannotUse.Total)

	w.names["shop"] = []string{"shop-key"}
	assert.Equal(t, StatusCannot, status("shop-key"), "a connection serves everybody")
	answerOf[Details](w, "PATCH", "/shop-key", `{"allow_personas":[]}`)
	assert.Equal(t, StatusSignsIn, status("shop-key"))
	w.exec(`INSERT INTO connection_states (kind, name, state, found_at, answered_at) VALUES ('api', 'shop', 'auth_failed', NOW() + INTERVAL '1 minute', NOW())`)
	assert.Equal(t, StatusRefused, status("shop-key"))
	assert.Equal(t, StateRefused, one.State)

	w.names["warehouse"] = []string{"wh"}
	answerOf[Saved](w, "PUT", "/wh", `{"waiting":true,"allow_connections":["warehouse"]}`)
	assert.Equal(t, StatusWaits, status("wh"))
	answerOf[Saved](w, "PUT", "/site-key", `{"value":"`+planted+`","allow_connections":["`+botcheck.SecretUse+`"]}`)
	assert.Equal(t, StatusInUse, status("site-key"))
	assert.Equal(t, 1, one.UsedBy.BotChecks)
	assert.True(t, one.SentTo[0].Use)
	answerOf[Saved](w, "PUT", "/later", `{"value":"`+planted+`","allow_connections":["not-made-yet"]}`)
	assert.Empty(t, status("later"))
	assert.False(t, one.SentTo[0].Exists)
	assert.Empty(t, one.SentTo[0].Href)
	assert.Equal(t, []secretneeds.Use{}, one.Uses)
}

func TestStatesOverTime_RealDB(t *testing.T) {
	w := newWorld(t)
	w.automation("00000000-0000-0000-0000-0000000000a1", "Codes", "analyst", "{{totp:device}}")
	device := w.row("device")
	assert.Equal(t, []string{StateNotStored, secretstore.KindTOTP, "{{totp:device}}"}, []string{device.State, device.Kind, device.Placeholder}, "it asks for a code")

	end := w.now.UTC().AddDate(0, 0, 40).Format(time.DateOnly)
	answerOf[Saved](w, "PUT", "/spare", `{"value":"`+planted+`","allow_connections":["shop"],"value_ends_on":"`+end+`"}`)
	assert.Equal(t, StateNotUsed, w.row("spare").State)
	w.now = w.now.AddDate(0, 0, 40)
	assert.Equal(t, StateEndsSoon, w.row("spare").State, "it works on its last day")
	w.now = w.now.AddDate(0, 0, 1)
	assert.Equal(t, StateEnded, w.row("spare").State)
	assert.Equal(t, StateNotUsed, answerOf[Details](w, "PATCH", "/spare", `{"value_ends_on":""}`).State)

	// From before uses and values were recorded, neither is claimed.
	w.exec(`UPDATE gateway_secrets SET created_at = NOW() - INTERVAL '1 year', value_set_at = NULL, allow_personas = '{left}'`)
	assert.Equal(t, 1, answerOf[Rows](w, "GET", "/list?f.last_used=unknown", "").Total)
	assert.Equal(t, "device", answerOf[Rows](w, "GET", "/list?sort=value", "").Secrets[0].Name, "one with no value is first")
	assert.Equal(t, []string{"left"}, answerOf[Details](w, "GET", "/spare/details", "").PersonaNames, "a persona that is gone keeps its name")
	assert.Equal(t, []string{"left", "analyst"}, answerOf[Details](w, "PATCH", "/spare", `{"allow_personas":["left"," analyst ","analyst",""]}`).AllowPersonas)
}

func TestChangeRefusals_RealDB(t *testing.T) {
	w := newWorld(t)
	answerOf[Saved](w, "PUT", "/wh", `{"waiting":true,"allow_connections":["warehouse"]}`)
	answerOf[Saved](w, "PUT", "/spare", `{"value":"`+planted+`","allow_connections":["shop"]}`)
	for _, c := range []struct {
		method, path, body string
		status             int
		want               string
	}{
		{"PATCH", "/wh", `{"value_ends_on":"2099-01-01"}`, 400, "The secret has no value yet."},
		{"PATCH", "/spare", `{"value_ends_on":"soon"}`, 400, "Choose a date."},
		{"PATCH", "/none", `{"description":"x"}`, 404, "secret not found"},
		{"PUT", "/none/value", `{"value":"long enough"}`, 404, "secret not found"},
		{"PUT", "/spare/value", `{"value":"` + planted, 400, "The request is not valid"},
		{"PUT", "/spare/value", `{"kind":"other","value":"long enough"}`, 400, "is not value or totp"},
	} {
		code, got := w.call(c.method, c.path, c.body)
		assert.Equal(t, c.status, code, c.path+c.body)
		assert.Contains(t, got, c.want)
		assert.NotContains(t, got, planted)
	}
	for name, want := range map[string]string{"": "Enter a name.", strings.Repeat("a", 64): "A name can have up to 63 characters."} {
		assert.Equal(t, Available{Reason: want}, answerOf[Available](w, "GET", "/name-available?name="+name, ""))
	}

	// A change of a secret that waits can be taken back, and not once the
	// secret is gone.
	one := answerOf[Details](w, "PATCH", "/wh", `{"description":" Warehouse ","allow_connections":["warehouse","shop"]}`)
	assert.Equal(t, "Warehouse", one.Description)
	require.NotNil(t, one.Undo)
	require.NoError(t, undotest.Take(w.steps, one.Undo.ID, admin))
	was := w.row("wh")
	assert.Equal(t, StateWaiting, was.State)
	assert.Empty(t, was.Description)
	assert.Equal(t, []string{"warehouse"}, was.AllowConnections)
	one = answerOf[Details](w, "PATCH", "/wh", `{"description":"again"}`)
	code, _ := w.call("DELETE", "/wh", "")
	require.Equal(t, http.StatusNoContent, code)
	assert.ErrorIs(t, undotest.Take(w.steps, one.Undo.ID, admin), undo.ErrChanged)
}

// What cannot be read is said as that, without the database's words; a change
// that was saved is never said to have failed.
func TestSecretsCannotBeRead_RealDB(t *testing.T) {
	w := newWorld(t)
	answerOf[Saved](w, "PUT", "/spare", `{"value":"`+planted+`","allow_connections":["shop"]}`)
	refused := func(method, path, body, want string) {
		t.Helper()
		code, got := w.call(method, path, body)
		assert.Equal(t, http.StatusInternalServerError, code, path)
		assert.Contains(t, got, want, path)
		for _, inner := range []string{"pq:", "relation", "vault.internal", planted} {
			assert.NotContains(t, got, inner, path)
		}
	}
	w.connsErr = errors.New("vault.internal refused")
	const saved = "The change was saved, but the secret could not be loaded."
	refused("GET", "/spare/details", "", "the secret could not be read")
	refused("PATCH", "/spare", `{"description":"New words"}`, saved)
	refused("PUT", "/spare/value", `{"value":"another value"}`, saved)
	w.connsErr = nil
	assert.Equal(t, "New words", w.row("spare").Description)

	w.exec(`ALTER TABLE audit_logs RENAME TO audit_away`)
	refused("GET", "/spare/details", "", "the secret could not be read")
	w.exec(`ALTER TABLE audit_away RENAME TO audit_logs`, `ALTER TABLE applications RENAME TO apps_away`)
	refused("GET", "/list", "", "Could not load the secrets. Try again.")
	refused("GET", "/spare/details", "", "Could not load the secrets. Try again.")
	refused("PATCH", "/spare", `{"description":"Newer"}`, saved)
	w.exec(`ALTER TABLE apps_away RENAME TO applications`, `ALTER TABLE gateway_secrets RENAME TO secrets_away`)
	refused("GET", "/name-available?name=free", "", "the secret could not be read")
	refused("PATCH", "/spare", `{"description":"Lost"}`, "the secret could not be saved")
	refused("PUT", "/spare/value", `{"value":"another value"}`, "the secret could not be saved")
	w.exec(`ALTER TABLE secrets_away RENAME TO gateway_secrets`)
	assert.Equal(t, "Newer", w.row("spare").Description)
}
