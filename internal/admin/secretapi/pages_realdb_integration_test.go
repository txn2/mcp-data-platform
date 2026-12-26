//go:build integration

package secretapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/admin/secretneeds"
	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/botcheck"
	"github.com/txn2/mcp-data-platform/internal/connserved"
	"github.com/txn2/mcp-data-platform/internal/project/projectsecret"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform/fieldcrypt"
)

const planted = "planted-Value-3489"

// keptEvents collects what is written to the audit log.
type keptEvents struct{ events []middleware.AuditEvent }

func (k *keptEvents) Log(_ context.Context, e middleware.AuditEvent) error {
	k.events = append(k.events, e)
	return nil
}

func TestTheSecretsPages_RealDB(t *testing.T) {
	ctx, db := context.Background(), testdb.New(t)
	enc, err := fieldcrypt.NewFieldEncryptor([]byte("0123456789abcdef0123456789abcdef"))
	require.NoError(t, err)
	store := secretstore.NewStore(db, fieldcrypt.NewRestFieldEncryptor(enc))
	const script = "00000000-0000-0000-0000-0000000000a1"
	source := `r = platform.call("api_invoke_endpoint", {"connection": "shop", "method": "GET", "path": "/", "headers": {"X-Key": "{{secret:shop-key}}", "X-Other": "{{secret:nobody-saved}}"}})`
	for _, stmt := range []string{
		`INSERT INTO scripts (id, name, display_name, owner_email) VALUES ('` + script + `', 'nightly', 'Nightly orders', 'ann@example.com')`,
		`INSERT INTO connection_states (kind, name, state, found_at, answered_at) VALUES ('trino', 'warehouse', 'auth_failed', NOW() + INTERVAL '1 minute', NOW())`,
	} {
		_, err := db.ExecContext(ctx, stmt)
		require.NoError(t, err, stmt)
	}
	_, err = db.ExecContext(ctx, `INSERT INTO script_versions (script_id, version, source_code, status, author_roles) VALUES ($1, 1, $2, 'applied', '{analyst_role}')`, script, source)
	require.NoError(t, err)

	personas := persona.NewRegistry()
	for _, p := range []*persona.Persona{{Name: "admin", DisplayName: "Administrator", Roles: []string{"admin_role"}}, {Name: "analyst", DisplayName: "Analyst", Roles: []string{"analyst_role"}}, {Name: "finance", DisplayName: "Finance", Roles: []string{"finance_role"}}} {
		require.NoError(t, personas.Register(p))
	}
	log, steps := &keptEvents{}, undo.New(db)
	served := map[string]int{}
	mux := http.NewServeMux()
	Register(mux, func(h http.Handler) http.Handler { return h }, Config{
		Store: store, Author: func(*http.Request) string { return "sam@example.com" },
		Changed: func(_ context.Context, name string, _ bool) { served[name]++ },
		Trail:   adminchange.Trail{Audit: log, Steps: steps, DB: db},
		Pages: &Pages{
			Store: store, DB: db,
			Connections: func(context.Context) ([]connserved.Connection, error) {
				return []connserved.Connection{{Kind: "api", Name: "shop", Config: map[string]any{"base_url": "https://shop.example.com/v1"}}, {Kind: "trino", Name: "warehouse"}}, nil
			},
			Projects: func(context.Context, string) (map[string][]projectsecret.In, error) {
				return map[string][]projectsecret.In{"shop-key": {{ID: "prj_1", Name: "Spring sale"}}}, nil
			},
			Needs: secretneeds.Finder{DB: db, Personas: personas, Connections: func(context.Context) ([]secretneeds.Connection, error) {
				return []secretneeds.Connection{{Kind: "trino", Name: "warehouse", FilledFor: "warehouse", Names: []string{"wh-password"}}, {Kind: "api", Name: "shop", FilledFor: "shop", Names: []string{"other-key"}}}, nil
			}},
			Rules: secretneeds.Rules{Personas: personas, AdminPersona: "admin"},
		},
	})
	call := func(method, path, body, version string, into any) (int, string) {
		t.Helper()
		r := httptest.NewRequest(method, secretsPath+path, strings.NewReader(body))
		if version != "" {
			r = r.WithContext(basedon.With(ctx, version))
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, r)
		assert.NotContains(t, rec.Body.String(), planted, "no answer holds a value")
		if into != nil {
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), into), rec.Body.String())
		}
		return rec.Code, rec.Body.String()
	}
	put := func(name, rest string) {
		t.Helper()
		code, body := call("PUT", "/"+name, `{`+rest+`}`, "", nil)
		require.Equal(t, 201, code, body)
	}
	put("shop-key", `"description":"Orders of the shop","value":"`+planted+`","allow_connections":["shop"],"allow_personas":["analyst"]`)
	put("wh-password", `"value":"`+planted+`","allow_connections":["warehouse"]`)
	put("other-key", `"waiting":true,"allow_connections":["shop"]`)
	put("spare", `"value":"`+planted+`","allow_connections":["shop"],"value_ends_on":"`+time.Now().AddDate(0, 0, 9).Format(time.DateOnly)+`"`)

	var list Rows
	code, body := call("GET", "/list", "", "", &list)
	require.Equal(t, 200, code, body)
	states := map[string]string{}
	for _, r := range list.Secrets {
		states[r.Name] = r.State
	}
	assert.Equal(t, map[string]string{
		"nobody-saved": StateNotStored, "other-key": StateWaiting, "shop-key": StateWorks, "spare": StateEndsSoon, "wh-password": StateRefused,
	}, states)
	assert.True(t, list.CanStore)
	assert.Equal(t, []int{1, 1}, []int{list.Waiting, list.NotStored})
	assert.Equal(t, Named{Names: []string{"shop"}, Total: 1}, list.Stopped)
	for query, want := range map[string]int{
		"q=nightly": 2, "q=analyst": 1, "q=%7B%7Bsecret%3Ashop-key": 1, "f.state=waiting": 1, "f.sent_to=shop": 3, "f.persona=all": 3, "f.persona=analyst": 1,
		"f.persona=not_set": 1, "f.project=prj_1": 1, "f.project=none": 4, "f.last_used=never": 4, "f.last_used=7d": 1, "sort=-value": 5, "sort=last": 5, "sort=changed": 5,
	} {
		code, body := call("GET", "/list?"+query, "", "", &list)
		require.Equal(t, 200, code, body)
		assert.Equal(t, want, list.Total, query)
	}
	code, _ = call("GET", "/list?f.value=x", "", "", nil)
	assert.Equal(t, 400, code)

	var one Details
	code, body = call("GET", "/shop-key/details", "", "", &one)
	require.Equal(t, 200, code, body)
	require.Len(t, one.Uses, 1)
	assert.Equal(t, "Nightly orders", one.Uses[0].Name)
	assert.Empty(t, one.Uses[0].Cannot)
	assert.Equal(t, 3, one.Place.Position)
	require.Len(t, one.SentTo, 1)
	assert.Equal(t, StatusAutomations, one.SentTo[0].Status)
	assert.Equal(t, "shop.example.com/v1", one.SentTo[0].Address)
	assert.Equal(t, []string{"Analyst"}, one.PersonaNames)
	code, _ = call("GET", "/nobody-saved/details", "", "", nil)
	assert.Equal(t, 404, code)

	// Limited to another persona, the automation cannot use it, and undo
	// brings back exactly what was.
	var changed Details
	code, body = call("PATCH", "/shop-key", `{"allow_personas":["finance"]}`, one.Version, &changed)
	require.Equal(t, 200, code, body)
	assert.Equal(t, StateCannot, changed.State)
	assert.Equal(t, "acts as Analyst, which may not use it", changed.Uses[0].Cannot[0].Text)
	require.NotNil(t, changed.Undo)
	code, _ = call("PATCH", "/shop-key", `{"description":"late"}`, one.Version, nil)
	assert.Equal(t, 409, code, "changed since")
	assert.NotContains(t, stepText(t, db), planted)
	require.NoError(t, undotest.Take(steps, changed.Undo.ID, "sam@example.com"))
	_, _ = call("GET", "/shop-key/details", "", "", &one)
	assert.Equal(t, []string{"analyst"}, one.AllowPersonas)

	// A new value ends the refusal of the old one, and undo of an earlier
	// change does not touch it.
	code, body = call("PATCH", "/wh-password", `{"description":"Warehouse"}`, "", &changed)
	require.Equal(t, 200, code, body)
	before := served["wh-password"]
	_, err = db.ExecContext(ctx, `UPDATE connection_states SET found_at = NOW() - INTERVAL '1 hour'`)
	require.NoError(t, err)
	var entered Details
	code, body = call("PUT", "/wh-password/value", `{"value":"`+planted+`2","value_ends_on":"2099-01-31"}`, changed.Version, &entered)
	require.Equal(t, 200, code, body)
	assert.Equal(t, StateWorks, entered.State)
	assert.Equal(t, "Warehouse", entered.Description)
	assert.Equal(t, "2099-01-31", entered.ValueEndsOn)
	assert.Equal(t, before+1, served["wh-password"], "the connection holding the old value is served again")
	assert.Equal(t, []string{"warehouse"}, entered.CallsOn)
	require.ErrorIs(t, undotest.Take(steps, changed.Undo.ID, "sam@example.com"), undo.ErrChanged)

	for body, want := range map[string]string{
		`{"value":"abc"}`: "Value needs at least 6 characters.", `{"value":""}`: "Enter the value.",
		`{"value":"` + strings.Repeat("x", 64<<10+1) + `"}`:                       "The value is larger than 64 KB.",
		`{"value":"long enough","value_ends_on":"2001-01-01"}`:                    "Choose a date in the future.",
		`{"kind":"totp","value":"otpauth://` + planted + `/x?secret=ABCDEFGHIJ"}`: "",
	} {
		code, got := call("PUT", "/spare/value", body, "", nil)
		assert.Equal(t, 400, code, got)
		assert.Contains(t, got, want)
	}
	for body, want := range map[string]string{
		`{}`: "Choose what to change.", `{"allow_connections":[]}`: "Keep at least one use.", `{"allow_personas":["nobody"]}`: "was not found",
		`{"value":"` + planted + `"}`: "not valid", `{"allow_connections":["` + botcheck.SecretUse + `"],"allow_personas":["analyst"]}`: "cannot be limited",
	} {
		code, got := call("PATCH", "/shop-key", body, "", nil)
		assert.Equal(t, 400, code, got)
		assert.Contains(t, got, want)
	}
	code, body = call("PATCH", "/shop-key", `{"allow_connections":["shop","`+botcheck.SecretUse+`"]}`, "", &changed)
	require.Equal(t, 200, code, body)
	assert.Empty(t, changed.AllowPersonas, "every visitor needs it")
	assert.True(t, changed.Unlimited)

	for name, want := range map[string]string{
		"new-one": "", "shop-key": nameTaken, "Shop": "Use lowercase letters only.", "a b": "Names cannot contain spaces. Use - instead.", "-a": "Use only a to z", "list": nameReserved,
	} {
		var got Available
		_, _ = call("GET", "/name-available?name="+strings.ReplaceAll(name, " ", "%20"), "", "", &got)
		assert.Equal(t, want == "", got.Available, name)
		assert.Contains(t, got.Reason, want)
	}
	code, _ = call("PUT", "/list", `{"value":"long enough","allow_connections":["shop"]}`, "", nil)
	assert.Equal(t, 400, code)

	code, body = call("POST", "/bulk", `{"action":"delete","ids":["spare","nobody-saved"]}`, "", nil)
	require.Equal(t, 200, code, body)
	assert.Contains(t, body, `"applied":["spare"]`)
	assert.Contains(t, body, `"id":"nobody-saved"`)

	raw, err := json.Marshal(log.events)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), planted, "no change record holds a value")
	assert.Contains(t, string(raw), toolSave)
	assert.Contains(t, string(raw), toolChange)
	assert.Contains(t, string(raw), toolDelete)
}

func stepText(t *testing.T, db *sql.DB) string {
	t.Helper()
	var out string
	require.NoError(t, db.QueryRow(`SELECT string_agg(s::text, ' ') FROM undo_steps s`).Scan(&out))
	return out
}
