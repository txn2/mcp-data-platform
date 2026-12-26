//go:build integration

package promptapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/portal/portalstore"
	"github.com/txn2/mcp-data-platform/internal/prompts/promptedit"
	"github.com/txn2/mcp-data-platform/internal/prompts/promptlist"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/prompt/postgres"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

const (
	sam    = "sam@example.com"
	jordan = "jordan@example.com"
	alex   = "alex@example.com"
	blair  = "blair@example.com"
	whoIs  = "X-Test-Who"
)

type server struct {
	t   *testing.T
	db  *sql.DB
	mux http.Handler
}

func newServer(t *testing.T) *server {
	t.Helper()
	db := testdb.New(t)
	exec(t, db, `INSERT INTO users (email, first_name, last_name, no_access) VALUES
		('sam@example.com', 'Sam', 'One', FALSE), ('jordan@example.com', 'Jordan', 'Two', FALSE),
		('alex@example.com', 'Alex', 'Admin', FALSE), ('blair@example.com', 'Blair', 'Admin', FALSE), ('pat@example.com', 'Pat', 'Gone', TRUE)`)
	exec(t, db, `INSERT INTO prompts (name, display_name, content, scope, source, status) VALUES ('portal-help', 'Help', 'x', 'global', 'system', 'approved')`)
	store, steps := postgres.New(db), undo.New(db)
	admins := map[string]bool{alex: true, blair: true}
	actor := func(r *http.Request) (promptedit.Actor, bool) {
		email := r.Header.Get(whoIs)
		return promptedit.Actor{
			UserID: "sub-" + email, Email: email, Persona: "store", Admin: admins[email],
			Claims: resource.Claims{Sub: "sub-" + email, Email: email, Personas: []string{"store"}, IsAdmin: admins[email]},
		}, email != ""
	}
	edits := &promptedit.Service{
		DB: db, Store: store, Collections: store, Attachments: store, Files: resource.NewPostgresStore(db),
		Shares: portalstore.NewPostgresShareStore(db), PersonaExists: func(n string) bool { return n == "store" || n == "finance" },
		IsAdmin: func(ctx context.Context) bool { return admins[ctx.Value(ctxKey{}).(string)] },
	}
	edits.Register(steps)
	mux := http.NewServeMux()
	api := &API{
		Lists: &promptlist.Store{DB: db, Runs: true}, Edits: edits, Caller: actor, Admin: actor, Routes: mux,
		PersonaName: func(n string) string { return map[string]string{"store": "Store managers"}[n] },
	}
	wrap := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			who := r.Header.Get(whoIs)
			// The gate of the portal says what a person's personas open.
			ctx := portalperm.WithAccess(r.Context(), persona.PortalAccess{Automations: new(who != jordan), Prompts: new(true)})
			h.ServeHTTP(w, r.WithContext(context.WithValue(ctx, ctxKey{}, who)))
		})
	}
	api.Mount(mux, wrap, wrap)
	steps.Mount(mux, undo.Portal{SignedIn: wrap, Gate: undotest.Open, Who: func(r *http.Request) string { return r.Header.Get(whoIs) }})
	return &server{t: t, db: db, mux: basedon.Guard("/api/", mux)}
}

type ctxKey struct{}

func exec(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	_, err := db.ExecContext(context.Background(), q, args...)
	require.NoError(t, err, q)
}

type obj = map[string]any

func (s *server) call(who, method, path, body string, header ...string) (int, obj) {
	s.t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set(whoIs, who)
	for i := 0; i+1 < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, r)
	out := obj{}
	if w.Body.Len() > 0 {
		require.NoError(s.t, json.Unmarshal(w.Body.Bytes(), &out), w.Body.String())
	}
	return w.Code, out
}

func (s *server) ok(who, method, path, body string, header ...string) obj {
	s.t.Helper()
	code, out := s.call(who, method, path, body, header...)
	require.Equal(s.t, http.StatusOK, code, "%s %s: %v", method, path, out)
	return out
}

func (s *server) write(who, name string) string {
	s.t.Helper()
	out := s.ok(who, "POST", portal+"/create", `{"name":"`+name+`","display_name":"`+name+`","content":"Read {{store}}","arguments":[{"name":"store","description":"Which","required":true}]}`)
	return out["id"].(string)
}

func TestWritingAndChangingOnesOwnPrompt_RealDB(t *testing.T) {
	s := newServer(t)
	code, out := s.call(sam, "POST", portal+"/create", `{"name":"Bad Name","display_name":"x","content":"y"}`)
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Equal(t, "name", out["field"])

	id := s.write(sam, "weekly")
	assert.Equal(t, obj{"available": false, "reason": "You already have a prompt with this name. Enter another name."}, s.ok(sam, "GET", portal+"/name-available?name=weekly", ""))
	assert.Equal(t, obj{"available": true}, s.ok(sam, "GET", portal+"/name-available?name=weekly&id="+id, ""))
	assert.Equal(t, obj{"available": true}, s.ok(jordan, "GET", portal+"/name-available?name=weekly", ""), "another person's name is not told")

	page := s.ok(sam, "GET", portal+"/"+id+"/detail", "")
	assert.Equal(t, "Read {{store}}", page["content"])
	assert.Equal(t, true, page["can"].(obj)["edit"])
	base := page["base_version"].(string)

	changed := s.ok(sam, "PATCH", portal+"/"+id, `{"content":"Read all of {{store}}","note":"All of it"}`, "If-Match", base)
	assert.Equal(t, "Read all of {{store}}", changed["content"])
	assert.NotContains(t, changed, "pending_version")
	code, out = s.call(sam, "PATCH", portal+"/"+id, `{"description":"x"}`, "If-Match", base)
	assert.Equal(t, http.StatusConflict, code)
	assert.Contains(t, out["type"], "changed-since")

	versions := s.ok(sam, "GET", portal+"/"+id+"/history", "")["items"].([]any)
	require.Len(t, versions, 2)
	assert.Equal(t, "in_use", versions[0].(obj)["state"])
	assert.Equal(t, "All of it", versions[0].(obj)["note"])
	assert.Equal(t, "Read {{store}}", s.ok(sam, "GET", portal+"/"+id+"/history/1", "")["content"])
	again := s.ok(sam, "POST", portal+"/"+id+"/history/1/use", "")
	assert.Equal(t, "Read {{store}}", again["content"])

	// Another person learns nothing of it, by any route.
	for _, c := range [][2]string{
		{"GET", "/detail"}, {"GET", "/history"}, {"GET", "/history/1"}, {"PATCH", ""}, {"POST", "/offer"}, {"DELETE", "/offer"}, {"POST", "/history/1/use"},
	} {
		code, mine := s.call(jordan, c[0], portal+"/"+id+c[1], `{}`)
		_, none := s.call(jordan, c[0], portal+"/00000000-0000-0000-0000-000000000099"+c[1], `{}`)
		assert.Equal(t, http.StatusNotFound, code, c)
		assert.Equal(t, none, mine, c)
	}
	skipped := s.ok(jordan, "POST", portal+"/bulk", `{"action":"delete","ids":["`+id+`"]}`)["skipped"].([]any)
	require.Len(t, skipped, 1)
	code, _ = s.call("", "GET", portal+"/list", "")
	assert.Equal(t, http.StatusUnauthorized, code)
	code, _ = s.call(sam, "GET", portal+"/not-an-id/detail", "")
	assert.Equal(t, http.StatusNotFound, code)
}

func TestOfferingAPromptAndItsAnswer_RealDB(t *testing.T) {
	s := newServer(t)
	id := s.write(sam, "weekly")
	code, out := s.call(sam, "POST", portal+"/"+id+"/offer", `{"scope":"persona","personas":["nobody"]}`)
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Equal(t, "personas", out["field"])
	page := s.ok(sam, "POST", portal+"/"+id+"/offer", `{"scope":"persona","personas":["store"],"message":"All ask me"}`)
	assert.Equal(t, "All ask me", page["request"].(obj)["message"])
	assert.Equal(t, true, page["can"].(obj)["take_back"])

	waiting := s.ok(alex, "GET", admin+"/list?show=requests", "")
	assert.Equal(t, float64(1), waiting["total"])
	code, _ = s.call(alex, "POST", admin+"/"+id+"/decide", `{"approve":false}`)
	assert.Equal(t, http.StatusBadRequest, code)
	s.ok(alex, "POST", admin+"/"+id+"/decide", `{"approve":false,"reason":"Name the table"}`)
	page = s.ok(sam, "GET", portal+"/"+id+"/detail", "")
	assert.Equal(t, "Name the table", page["refusal"].(obj)["reason"])

	s.ok(sam, "POST", portal+"/"+id+"/offer", `{"scope":"persona","personas":["store"]}`)
	s.decide(alex, id, `{"approve":true}`)
	code, out = s.call(blair, "POST", admin+"/"+id+"/decide", `{"approve":true}`)
	assert.Equal(t, http.StatusConflict, code)
	assert.Equal(t, alex, out["changed_by"])
	assert.Equal(t, true, out["approved"])

	page = s.ok(jordan, "GET", portal+"/"+id+"/detail", "")
	assert.Equal(t, "persona", page["scope"])
	assert.NotContains(t, page, "refusal")
	code, _ = s.call(sam, "PATCH", portal+"/"+id, `{"content":"new"}`)
	assert.Equal(t, http.StatusForbidden, code, "a prompt of the library is an administrator's to change")

	saved := s.ok(alex, "PATCH", admin+"/"+id, `{"content":"A new text","description":"At once","note":"Shorter"}`)
	assert.Equal(t, float64(3), saved["pending_version"])
	assert.Equal(t, []any{"text"}, saved["waits"])
	assert.Equal(t, "At once", saved["description"])
	assert.Equal(t, "Read {{store}}", saved["content"])
	seen := s.ok(jordan, "GET", portal+"/"+id+"/detail", "")["waiting"].(obj)
	assert.NotContains(t, seen, "content", "a text that waits is not everybody's")
	assert.NotContains(t, seen, "note")
	code, _ = s.call(jordan, "GET", portal+"/"+id+"/history/3", "")
	assert.Equal(t, http.StatusNotFound, code)
	s.ok(blair, "POST", admin+"/"+id+"/decide", `{"approve":true,"version":3}`)
	assert.Equal(t, "A new text", s.ok(jordan, "GET", portal+"/"+id+"/detail", "")["content"])
	saved = s.ok(alex, "PATCH", admin+"/"+id, `{"content":"Newer","approve_text":true}`)
	assert.Equal(t, true, saved["approved"])
	assert.Equal(t, "Newer", saved["content"])
}

// version is the base_version of a prompt as an administrator reads it now.
func (s *server) version(id string) string {
	s.t.Helper()
	return s.ok(alex, "GET", admin+"/"+id+"/detail", "")["base_version"].(string)
}

// decide answers a request for the prompt as it is now.
func (s *server) decide(who, id, answer string) obj {
	s.t.Helper()
	return s.ok(who, "POST", admin+"/"+id+"/decide", answer, "If-Match", `"`+s.version(id)+`"`)
}

// bulk does something to prompts by somebody who has read them as they are now.
func (s *server) bulk(who, prefix, action string, args string, ids ...string) obj {
	s.t.Helper()
	with := obj{}
	require.NoError(s.t, json.Unmarshal([]byte(args), &with))
	if action == "approve" || action == "again" || action == "people" {
		versions := obj{}
		for _, id := range ids {
			versions[id] = s.version(id)
		}
		with["versions"] = versions
	}
	body, err := json.Marshal(obj{"action": action, "ids": ids, "args": with})
	require.NoError(s.t, err)
	return s.ok(who, "POST", prefix+"/bulk", string(body))
}

func (s *server) takeBack(who string, out obj) int {
	s.t.Helper()
	code, _ := s.call(who, "POST", "/api/v1/portal/undo/"+out["undo"].(obj)["id"].(string), "")
	return code
}

func TestChangingSeveralPrompts_RealDB(t *testing.T) {
	s := newServer(t)
	one, two, taken := s.write(sam, "weekly"), s.write(sam, "stock"), s.write(jordan, "stock")
	var system string
	require.NoError(t, s.db.QueryRowContext(context.Background(), `SELECT id FROM prompts WHERE source = 'system' LIMIT 1`).Scan(&system))

	out := s.bulk(alex, admin, "owner", `{"owner":"jordan@example.com","keep_access":true}`, one, two, taken, system)
	assert.Equal(t, []any{one}, out["applied"])
	reasons := map[string]string{}
	for _, v := range out["skipped"].([]any) {
		reasons[v.(obj)["id"].(string)] = v.(obj)["reason"].(string)
	}
	assert.Equal(t, map[string]string{
		two:    "This person already has a prompt with the same name. Rename one of them first.",
		taken:  "This person is already the owner.",
		system: "This prompt is defined in the server configuration and cannot be edited here.",
	}, reasons)
	assert.Equal(t, true, s.ok(jordan, "GET", portal+"/"+one+"/detail", "")["mine"])
	assert.Equal(t, false, s.ok(sam, "GET", portal+"/"+one+"/detail", "")["mine"], "shared with the owner it had")

	assert.Equal(t, http.StatusNotFound, s.takeBack(jordan, out), "a step is its maker's")
	assert.Equal(t, http.StatusOK, s.takeBack(alex, out))
	assert.Equal(t, true, s.ok(sam, "GET", portal+"/"+one+"/detail", "")["mine"])
	code, _ := s.call(jordan, "GET", portal+"/"+one+"/detail", "")
	assert.Equal(t, http.StatusNotFound, code)

	out = s.bulk(alex, admin, "off", `{}`, one)
	s.ok(sam, "PATCH", portal+"/"+one, `{"description":"changed since"}`)
	assert.Equal(t, http.StatusConflict, s.takeBack(alex, out))

	assert.Equal(t, []any{one}, s.bulk(alex, admin, "approve", `{}`, one)["applied"])
	assert.Equal(t, []any{one}, s.bulk(alex, admin, "people", `{"scope":"global"}`, one)["applied"])
	assert.Equal(t, []any{}, s.bulk(alex, admin, "people", `{"scope":"global"}`, two, taken)["applied"], "drafts are read first")
	s.bulk(alex, admin, "people", `{"scope":"global"}`, two)
	out = s.bulk(alex, admin, "replace", `{"by":"`+two+`"}`, one)
	assert.Equal(t, []any{one}, out["applied"], out)
	page := s.ok(alex, "GET", admin+"/"+one+"/detail", "")
	assert.Equal(t, "stock", page["replacement"].(obj)["name"])
	assert.Equal(t, []any{one}, s.bulk(alex, admin, "again", `{}`, one)["applied"])
	assert.Equal(t, []any{one}, s.bulk(alex, admin, "outdated", `{}`, one)["applied"])

	code, _ = s.call(sam, "POST", portal+"/bulk", `{"action":"owner","ids":["`+taken+`"],"args":{"owner":"sam@example.com"}}`)
	assert.Equal(t, http.StatusForbidden, code)
	col := "10000000-0000-0000-0000-000000000001"
	exec(t, s.db, `INSERT INTO prompt_collections (id, name, description, created_by) VALUES ($1, 'Weekly', '', 'sam@example.com')`, col)
	out = s.bulk(jordan, portal, "collection", `{"collection_id":"`+col+`"}`, taken, one)
	assert.Equal(t, []any{taken}, out["applied"])
	assert.Equal(t, http.StatusOK, s.takeBack(jordan, out))
	assert.Equal(t, "", s.ok(jordan, "GET", portal+"/"+taken+"/detail", "")["collection_id"])
	assert.Equal(t, []any{taken}, s.bulk(jordan, portal, "delete", `{}`, taken)["applied"])
}

func TestThePageOfAPrompt_RealDB(t *testing.T) {
	s := newServer(t)
	id := s.write(sam, "weekly")
	exec(t, s.db, `INSERT INTO scripts (id, name, display_name) VALUES ('30000000-0000-0000-0000-000000000001', 'nightly', 'Nightly report')`)
	exec(t, s.db, `UPDATE scripts SET status = 'active', enabled = TRUE`)
	exec(t, s.db, `INSERT INTO script_schedules (script_id, cron_spec, timezone, next_run_at) VALUES
		('30000000-0000-0000-0000-000000000001', '0 2 * * *', 'America/Los_Angeles', NOW()),
		('30000000-0000-0000-0000-000000000001', '0 3 * * *', 'America/Los_Angeles', NULL)`)
	exec(t, s.db, `INSERT INTO prompt_script_attachments (prompt_id, script_ref, position) VALUES
		($1, 'mcp:script:30000000-0000-0000-0000-000000000001', 0), ($1, 'mcp:script:30000000-0000-0000-0000-000000000009', 1)`, id)
	page := s.ok(sam, "GET", portal+"/"+id+"/detail", "")
	autos := page["automations"].([]any)
	require.Len(t, autos, 2)
	assert.Equal(t, float64(0), page["hidden_automations"])
	assert.Equal(t, []any{obj{"cron": "0 2 * * *", "timezone": "America/Los_Angeles", "text": "Every day at 2:00 AM, Los Angeles time"}},
		autos[0].(obj)["schedules"], "one without a next run is over")
	assert.Equal(t, "Nightly report", autos[0].(obj)["name"])
	assert.Equal(t, true, autos[1].(obj)["missing"])
	s.bulk(alex, admin, "approve", `{}`, id)
	s.bulk(alex, admin, "people", `{"scope":"persona","personas":["store"]}`, id)
	page = s.ok(jordan, "GET", portal+"/"+id+"/detail", "")
	assert.Equal(t, float64(1), page["hidden_automations"], "without that section it is a number")
	assert.NotContains(t, fmt.Sprint(page["automations"]), "Nightly")
	assert.Equal(t, obj{"store": "Store managers"}, page["persona_titles"])
	list := s.ok(sam, "GET", portal+"/list?show=mine", "")
	assert.Equal(t, float64(1), list["total"])
	assert.Equal(t, obj{"store": "Store managers"}, list["items"].([]any)[0].(obj)["persona_titles"])
	assert.Equal(t, float64(0), s.ok(jordan, "GET", portal+"/list?show=mine", "")["total"])
}

// A request to offer a prompt is answered for the text that was read (#3584):
// one saved since, or at the same moment, is not offered in its place.
func TestARequestIsAnsweredForWhatWasRead_RealDB(t *testing.T) {
	s := newServer(t)
	id := s.write(sam, "weekly")
	s.ok(sam, "POST", portal+"/"+id+"/offer", `{"scope":"persona","personas":["store"]}`)
	read := s.version(id)
	var out obj
	require.NoError(t, testdb.Meanwhile(t, s.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(t.Context(), `UPDATE prompts SET content = 'Another text', updated_at = NOW() WHERE id = $1`, id)
		return err
	}, func() error {
		var code int
		code, out = s.call(alex, "POST", admin+"/"+id+"/decide", `{"approve":true}`, "If-Match", `"`+read+`"`)
		if code != http.StatusConflict {
			return fmt.Errorf("status %d: %v", code, out)
		}
		return nil
	}))
	assert.Contains(t, out["type"], "changed-since")
	assert.Equal(t, "personal", s.ok(sam, "GET", portal+"/"+id+"/detail", "")["scope"], "it was not offered")
	s.decide(alex, id, `{"approve":true}`)
	assert.Equal(t, "persona", s.ok(sam, "GET", portal+"/"+id+"/detail", "")["scope"])
}

// Whatever way gives a prompt with a waiting request to others needs the version
// that was read: the answer to the request, the change of who can use it, for
// one prompt and for several, and the change of the prompt (#3451).
func TestEveryWayToApproveNeedsWhatWasRead_RealDB(t *testing.T) {
	s := newServer(t)
	id, other := s.write(sam, "weekly"), s.write(sam, "stock")
	for _, p := range []string{id, other} {
		s.ok(sam, "POST", portal+"/"+p+"/offer", `{"scope":"persona","personas":["store"]}`)
	}
	opened := s.version(id)
	const toStore = `"scope":"persona","personas":["store"]`
	ways := map[string]func(header ...string) (int, obj){
		"answering": func(h ...string) (int, obj) {
			return s.call(alex, "POST", admin+"/"+id+"/decide", `{"approve":true}`, h...)
		},
		"changing": func(h ...string) (int, obj) { return s.call(alex, "PATCH", admin+"/"+id, `{`+toStore+`}`, h...) },
		"who can use it": func(h ...string) (int, obj) {
			versions := ""
			if len(h) > 0 {
				versions = `,"versions":{"` + strings.ToUpper(id) + `":` + h[1] + `}`
			}
			return s.call(alex, "POST", admin+"/bulk", `{"action":"people","ids":["`+id+`"],"args":{`+toStore+versions+`}}`)
		},
	}
	refused := func(kind, says string, header ...string) {
		t.Helper()
		for name, way := range ways {
			code, out := way(header...)
			assert.Equal(t, http.StatusConflict, code, "%s: %v", name, out)
			assert.Contains(t, out["type"], kind, name)
			assert.Contains(t, out["detail"], says, name)
			assert.Equal(t, "personal", s.ok(sam, "GET", portal+"/"+id+"/detail", "")["scope"], name)
		}
	}
	refused("newer-version", "Read the prompt first and send the version you read with your answer.")
	s.ok(sam, "PATCH", portal+"/"+id, `{"content":"A newer text"}`)
	refused("newer-version", "The prompt was changed after it was offered.")
	refused("changed-since", "changed", "If-Match", `"`+opened+`"`)

	// Of several, the ones that were not read as they are stay, with a reason.
	out := s.ok(alex, "POST", admin+"/bulk", `{"action":"people","ids":["`+id+`","`+other+`"],"args":{"scope":"personal"}}`)
	assert.Empty(t, out["applied"])
	reasons := func(out obj) map[any]any {
		assert.Empty(t, out["applied"])
		all := map[any]any{}
		for _, v := range out["skipped"].([]any) {
			all[v.(obj)["id"]] = v.(obj)["reason"]
		}
		return all
	}
	exec(t, s.db, `UPDATE prompts SET status = 'deprecated' WHERE name IN ('weekly', 'stock')`)
	why := reasons(s.ok(alex, "POST", admin+"/bulk", `{"action":"again","ids":["`+id+`","`+other+`"],"args":{"versions":{"`+id+`":"`+opened+`"}}}`))
	assert.Contains(t, why[id], "since you opened it. Reload and review it first.")
	assert.Equal(t, "Review it first.", why[other])
	// A list shows no text, so one that only its owner has goes to others alone.
	exec(t, s.db, `UPDATE prompts SET status = 'approved' WHERE name IN ('weekly', 'stock')`)
	const alone = "Only the owner has access. Review it first."
	assert.Equal(t, map[any]any{id: alone, other: alone}, reasons(s.bulk(alex, admin, "people", `{`+toStore+`}`, id, other)))

	// Read as it is now, each way approves.
	for name, way := range ways {
		code, out := way("If-Match", `"`+s.version(id)+`"`)
		assert.Equal(t, http.StatusOK, code, "%s: %v", name, out)
		now := s.ok(alex, "GET", admin+"/"+id+"/detail", "")
		assert.Equal(t, "persona", now["scope"], name)
		assert.NotContains(t, now, "request", name)
		exec(t, s.db, `UPDATE prompts SET scope = 'personal', personas = '{}', review_requested = TRUE, requested_scope = 'persona', requested_personas = '{store}' WHERE id = $1`, id)
	}
}

// What the owner saves while an administrator changes who has a prompt stays,
// and an undo puts the request back with the version that was offered.
func TestAChangeKeepsWhatWasSavedMeanwhile_RealDB(t *testing.T) {
	s := newServer(t)
	id := s.write(sam, "weekly")
	save := func(tx *sql.Tx) error {
		_, err := tx.ExecContext(t.Context(), `UPDATE prompts SET content = content || ' and more', updated_at = clock_timestamp() WHERE id = $1`, id)
		return err
	}
	for name, change := range map[string]string{
		"/bulk":  `{"action":"off","ids":["` + id + `"],"args":{}}`,
		"/" + id: `{"description":"By the administrator"}`,
	} {
		method := map[bool]string{true: "POST", false: "PATCH"}[name == "/bulk"]
		require.NoError(t, testdb.Meanwhile(t, s.db, save, func() error {
			if code, out := s.call(alex, method, admin+name, change); code != http.StatusOK || out["skipped"] != nil && len(out["skipped"].([]any)) > 0 {
				return fmt.Errorf("status %d: %v", code, out)
			}
			return nil
		}))
	}
	now := s.ok(alex, "GET", admin+"/"+id+"/detail", "")
	assert.Equal(t, "Read {{store}} and more and more", now["content"])
	assert.Equal(t, "By the administrator", now["description"])

	s.ok(sam, "POST", portal+"/"+id+"/offer", `{"scope":"persona","personas":["store"]}`)
	offered := func() (n int) {
		require.NoError(t, s.db.QueryRow(`SELECT requested_version FROM prompts WHERE id = $1`, id).Scan(&n))
		return n
	}
	first := offered()
	s.ok(sam, "PATCH", portal+"/"+id, `{"content":"A newer text"}`)
	out := s.bulk(alex, admin, "people", `{"scope":"persona","personas":["store"]}`, id)
	require.Equal(t, []any{id}, out["applied"], out)
	assert.Zero(t, offered())
	require.Equal(t, http.StatusOK, s.takeBack(alex, out))
	assert.Equal(t, first, offered(), "the request is for the text that was offered, not for the one there is")
	code, _ := s.call(alex, "POST", admin+"/"+id+"/decide", `{"approve":true}`)
	assert.Equal(t, http.StatusConflict, code)
}
