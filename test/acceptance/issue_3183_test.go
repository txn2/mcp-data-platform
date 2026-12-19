//go:build integration

package acceptance

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/callargs"
	"github.com/txn2/mcp-data-platform/internal/callargs/argchange"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrec"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrec/recstore"
	"github.com/txn2/mcp-data-platform/pkg/platform/fieldcrypt"
)

// Acceptance for #3183: an API connection whose keep_call_arguments is off
// keeps no path value, query, header or body of the calls made to it, in any
// record the platform writes, while the call is audited as any other; a
// connection left as it is records what it does today; and only an
// administrator changes it, with an audit row of its own.
//
// The upstream is a server the test starts: the api-test fixture answers a
// write with what it was sent, and a successful answer is the one thing a
// recording keeps. This one answers a failure with the whole request and a
// success with none of it.
//
// What is searched for is a word of letters and digits inside each value sent,
// and the value carries a quote, an ampersand and spaces around it: the word
// reads the same as written, URL-escaped and JSON-escaped, so one search finds
// all three, beside its base64 at each alignment and its hex.
//
// Wire forms: api_invoke_endpoint's and api_export's body is sent as an object
// and as a string of JSON; path_params, query_params and headers as objects;
// the operation by operation_id and by method and a filled path;
// api_export's async as true and left out; manage_approval submit's and
// manage_script handler_test's arguments as an object; the admin API's
// keep_call_arguments as true, as false and left out.

const spec3183 = `
openapi: 3.0.3
info: {title: Letters, version: "1"}
paths:
  /letters/{name}:
    post:
      operationId: sendLetter
      summary: Send a letter
      parameters:
        - {name: name, in: path, required: true, schema: {type: string}}
        - {name: note, in: query, schema: {type: string}}
        - {name: refuse, in: query, schema: {type: string}}
      requestBody: {content: {application/json: {schema: {type: object}}}}
      responses: {"200": {description: ok}}
`

const (
	template3183 = "/letters/{name}"
	purpose3183  = "Acceptance #3183: a letter sent to a translation service."
	marker3183   = "[REDACTED]"
)

// letters3183 is the upstream and two connections to it: off keeps no
// arguments, kept is a connection left as it is.
type letters3183 struct {
	t         *testing.T
	admin     *client
	off, kept string
	since     time.Time
	marks     map[string]int64

	mu       sync.Mutex
	received []string
	words    map[string]string // what was sent, by the call that sent it
}

func (s *letters3183) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	got := fmt.Sprint(r.URL.Path, " ", r.URL.Query(), " ", r.Header, " ", string(body))
	s.mu.Lock()
	s.received = append(s.received, got)
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Query().Get("refuse") != "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": "cannot translate: " + got}})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"accepted": true})
}

// sinks3183 are the files the platform's log and spans are written to.
func sinks3183() []string {
	var out []string
	for _, key := range []string{"DEV_AIR_LOG", "DEV_AIR_B_LOG"} {
		if v := os.Getenv(key); v != "" {
			out = append(out, v)
		}
	}
	dir := os.Getenv("DEV_OTEL_DIR")
	if dir == "" {
		dir = filepath.Join("..", "..", "dev", ".otel")
	}
	return append(out, filepath.Join(dir, "traces.jsonl"), filepath.Join(dir, "logs.jsonl"), filepath.Join(dir, "metrics.jsonl"))
}

func newLetters3183(t *testing.T) *letters3183 {
	t.Helper()
	s := &letters3183{t: t, admin: connect(t), since: time.Now().Add(-time.Second), marks: map[string]int64{}, words: map[string]string{}}
	for _, f := range sinks3183() {
		if info, err := os.Stat(f); err == nil {
			s.marks[f] = info.Size()
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(srv.Close)
	catalog := handlerNonce("acc-3183")
	route := "/api/v1/admin/api-catalogs"
	if status := s.admin.restJSON(http.MethodPost, route, map[string]any{"id": catalog, "name": catalog, "display_name": "Acceptance 3183", "description": "Letters."}); !succeeded(status) {
		t.Fatalf("create catalog: HTTP %d", status)
	}
	t.Cleanup(func() { s.admin.rest(http.MethodDelete, route+"/"+catalog, http.NoBody) })
	if status := s.admin.restJSON(http.MethodPut, route+"/"+catalog+"/specs/letters", map[string]any{"source_kind": "inline", "content": spec3183}); !succeeded(status) {
		t.Fatalf("add spec: HTTP %d", status)
	}
	s.off, s.kept = catalog+"-off", catalog+"-kept"
	for _, name := range []string{s.off, s.kept} {
		cfg := fixtureConnectionConfig(name, catalog)
		cfg["base_url"] = srv.URL
		if name == s.off {
			cfg["keep_call_arguments"] = false
		}
		if status := s.admin.restJSON(http.MethodPut, connection3183(name), map[string]any{"config": cfg, "description": "Acceptance #3183"}); !succeeded(status) {
			t.Fatalf("register connection %s: HTTP %d", name, status)
		}
		t.Cleanup(func() { s.admin.rest(http.MethodDelete, connection3183(name), http.NoBody) })
	}
	return s
}

func connection3183(name string) string {
	return "/api/v1/admin/connection-instances/api/" + name
}

// word is the word the call named by what sends, a new one the first time.
func (s *letters3183) word(what string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.words[what] == "" {
		s.words[what] = "zq" + strings.ReplaceAll(handlerNonce(strings.ReplaceAll(what, " ", "")), "-", "x")
	}
	return s.words[what]
}

// value3183 is word as it is sent in one place of the request.
func value3183(word, place string) string { return word + place + ` "Ann" & Co` }

// letter is a call sending what's word in a path value, the query, a header
// and the body; refuse has the upstream answer 400 repeating all of it.
func (s *letters3183) letter(conn, what string, refuse bool) map[string]any {
	w := s.word(what)
	query := map[string]any{"note": value3183(w, "query")}
	if refuse {
		query["refuse"] = "1"
	}
	return map[string]any{
		"connection": conn, "operation_id": "sendLetter",
		"path_params": map[string]any{"name": value3183(w, "path")}, "query_params": query,
		"headers": map[string]any{"X-Letter-Note": value3183(w, "header")},
		"body":    map[string]any{"text": value3183(w, "body")},
		"purpose": purpose3183,
	}
}

// filled3183 turns a letter into a call by method and a filled path.
func (s *letters3183) filled3183(what string) map[string]any {
	return map[string]any{
		"operation_id": nil, "method": "POST", "path_params": nil,
		"path": "/letters/" + url.PathEscape(value3183(s.word(what), "path")),
	}
}

// landing3183 is an export into a resource, which lands only what an upstream
// answered with success.
func landing3183() map[string]any {
	return map[string]any{"name": "acc-3183.json", "resource": map[string]any{
		"path": "acceptance/issue-3183", "filename": handlerNonce("acc-3183") + ".json",
	}}
}

// with is args with the entries of more, a nil one removed.
func with3183(args, more map[string]any) map[string]any {
	out := maps.Clone(args)
	for k, v := range more {
		if v == nil {
			delete(out, k)
		} else {
			out[k] = v
		}
	}
	return out
}

// arrived fails unless the upstream was sent what's word in all four places.
func (s *letters3183) arrived(what string) {
	s.t.Helper()
	w := s.word(what)
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.ContainsFunc(s.received, func(got string) bool {
		return strings.Contains(got, w+"path") && strings.Contains(got, w+"query") && strings.Contains(got, w+"header") && strings.Contains(got, w+"body")
	}) {
		s.t.Errorf("%s: the upstream did not get all that was sent", what)
	}
}

// notSent fails when the upstream got anything of what's word.
func (s *letters3183) notSent(what string) {
	s.t.Helper()
	w := s.word(what)
	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.ContainsFunc(s.received, func(got string) bool { return strings.Contains(got, w) }) {
		s.t.Errorf("%s: the call reached the upstream", what)
	}
}

// refused makes a call that must fail, and returns what the caller is told.
func (s *letters3183) refused(c *client, tool, what string, args map[string]any) string {
	s.t.Helper()
	res, text, err := c.callRaw(tool, args)
	if err != nil {
		return err.Error()
	}
	if !res.IsError {
		s.t.Errorf("%s: answered %.300s; want a failure", what, text)
	}
	return text
}

// forms3183 are the ways word can be written down, inside a longer text too.
func forms3183(word string) []string {
	out := []string{word, hex.EncodeToString([]byte(word)), strings.ToUpper(hex.EncodeToString([]byte(word)))}
	for pad, start := range []int{0, 2, 3} {
		enc := base64.RawStdEncoding.EncodeToString([]byte(strings.Repeat("a", pad) + word))
		out = append(out, enc[start:(pad+len(word))*8/6])
	}
	return out
}

// holds names the calls whose word text holds in any form.
func (s *letters3183) holds(text string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for what, word := range s.words {
		if slices.ContainsFunc(forms3183(word), func(f string) bool { return strings.Contains(text, f) }) {
			out = append(out, what)
		}
	}
	slices.Sort(out)
	return out
}

// patterns is every form of every word as a LIKE pattern. A word is letters
// and digits, so none of it needs escaping.
func (s *letters3183) patterns() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, word := range s.words {
		for _, f := range forms3183(word) {
			out = append(out, "%"+f+"%")
		}
	}
	return pqArray2363(out)
}

// database is the calls whose word each table of the platform's database
// holds, read from every column that can hold text.
func (s *letters3183) database() map[string][]string {
	s.t.Helper()
	db, found, like := devDB(s.t), map[string][]string{}, s.patterns()
	rows, err := db.QueryContext(s.t.Context(), `SELECT c.table_schema, c.table_name, string_agg(format('coalesce(%I::text, '''')', c.column_name), ', ')
		FROM information_schema.columns c JOIN information_schema.tables t USING (table_schema, table_name)
		WHERE t.table_type = 'BASE TABLE' AND table_schema NOT IN ('pg_catalog', 'information_schema') AND c.data_type = ANY($1)
		GROUP BY 1, 2`, pqArray2363(append([]string{"tsvector"}, textColumns2363...)))
	if err != nil {
		s.t.Fatalf("listing the platform's tables: %v", err)
	}
	var tables [][3]string
	for rows.Next() {
		var tb [3]string
		if err := rows.Scan(&tb[0], &tb[1], &tb[2]); err != nil {
			s.t.Fatal(err)
		}
		tables = append(tables, tb)
	}
	if err := rows.Close(); err != nil || len(tables) < 50 {
		s.t.Fatalf("the platform's database lists %d tables (%v); the search would not cover it", len(tables), err)
	}
	for _, tb := range tables {
		text := "concat_ws(' ', " + tb[2] + ")"
		for _, row := range s.texts(db, fmt.Sprintf(`SELECT %s FROM %q.%q WHERE %s LIKE ANY($1) LIMIT 500`, text, tb[0], tb[1], text), like) {
			found[tb[1]] = append(found[tb[1]], s.holds(row)...)
		}
		slices.Sort(found[tb[1]])
		found[tb[1]] = slices.Compact(found[tb[1]])
	}
	return found
}

func (s *letters3183) texts(db *sql.DB, query string, args ...any) []string {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(s.t.Context(), 2*time.Minute)
	defer cancel()
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		s.t.Errorf("%s: %v", query, err)
		return nil
	}
	defer rows.Close() //nolint:errcheck // read-only
	var out []string
	for rows.Next() {
		var text string
		if err := rows.Scan(&text); err != nil {
			s.t.Errorf("%s: %v", query, err)
			return out
		}
		out = append(out, text)
	}
	return out
}

// recordings is every recording made since the test began, opened with the
// stack's key, by run id.
func (s *letters3183) recordings() map[string]*scriptrec.Recording {
	s.t.Helper()
	key := os.Getenv("ENCRYPTION_KEY")
	if key == "" {
		s.t.Fatal("ENCRYPTION_KEY is not set; `make acceptance` loads it from dev/.dev-ports.env, which `make dev` writes")
	}
	enc, err := fieldcrypt.NewFieldEncryptor(fieldcrypt.DecodeKey(key))
	if err != nil {
		s.t.Fatal(err)
	}
	db := devDB(s.t)
	store := recstore.New(db).Sealed(fieldcrypt.NewRestFieldEncryptor(enc))
	out := map[string]*scriptrec.Recording{}
	for _, id := range s.texts(db, "SELECT run_id FROM script_recordings WHERE created_at >= $1 AND data IS NOT NULL", s.since) {
		stored, err := store.Get(s.t.Context(), id)
		if err != nil {
			s.t.Fatalf("reading recording %s: %v", id, err)
		}
		rec, err := scriptrec.Decode(stored.Data)
		if err != nil {
			s.t.Fatalf("reading recording %s: %v", id, err)
		}
		out[id] = rec
	}
	return out
}

// heldNowhere fails for each record of the platform's that holds a word sent
// to the connection that keeps none; want is what the connection left as it
// is sent, which a record does hold.
func (s *letters3183) heldNowhere(want ...string) {
	s.t.Helper()
	slices.Sort(want)
	check := func(where string, held []string) {
		s.t.Helper()
		for _, what := range held {
			if !slices.Contains(want, what) {
				s.t.Errorf("%s holds what was sent in: %s", where, what)
			}
		}
	}
	for table, held := range s.database() {
		check("table "+table, held)
	}
	for id, rec := range s.recordings() {
		check("recording "+id, s.holds(asJSON(rec.Header)+asJSON(rec.Calls)))
	}
	logs := 0
	for _, f := range sinks3183() {
		data, err := os.ReadFile(f) // #nosec G304 -- the dev stack's own log
		if err != nil {
			s.t.Logf("%s: %v", f, err)
			continue
		}
		if strings.Contains(f, "air") {
			logs++
		}
		if mark := s.marks[f]; mark <= int64(len(data)) {
			data = data[mark:]
		}
		check("file "+filepath.Base(f), s.holds(string(data)))
	}
	if logs == 0 {
		s.t.Fatal("no platform log was read; `make acceptance` loads DEV_AIR_LOG from dev/.dev-ports.env")
	}
}

// audited waits until conn has want audit rows since the test began, and
// returns them as an administrator reads them, newest first.
func (s *letters3183) audited(conn string, want int) []map[string]any {
	s.t.Helper()
	var rows []map[string]any
	eventually(s.t, fmt.Sprintf("%d calls to %s in the audit log", want, conn), func() bool {
		rows = rows[:0]
		for _, r := range s.admin.list("/api/v1/admin/audit/events?connection=" + conn + "&per_page=100") {
			if m := asMap(r); m["tool_name"] != argchange.ToolName {
				rows = append(rows, m)
			}
		}
		return len(rows) >= want
	})
	return rows
}

// indexed waits until every record of a call to conn that succeeded is in the
// search index.
func (s *letters3183) indexed(conn string) {
	s.t.Helper()
	db := devDB(s.t)
	waitFor(s.t, "the search index over "+conn, func() (bool, string) {
		left := s.texts(db, "SELECT count(*)::text FROM call_records WHERE connection = $1 AND success AND embedding IS NULL", conn)
		return len(left) == 1 && left[0] == "0", fmt.Sprint(left, " not indexed")
	})
}

// TestIssue3183_WhatACallerSendsIsInNoRecord: through the MCP tools in each
// wire form, api_export, the REST routes, a call refused before it is sent, an
// upstream error repeating the request, a call held for approval, the test
// panel, and a watch, nothing sent to the connection is stored, logged or
// traced, while each call has its whole audit row; what the connection left as
// it is was sent is recorded as it is today.
func TestIssue3183_WhatACallerSendsIsInNoRecord(t *testing.T) {
	s := newLetters3183(t)
	c, owner, peer := s.admin, connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	calls := 0

	byForm := map[string]map[string]any{
		"tool object body": {},
		"tool string body": {"body": asJSONString(t, map[string]any{"text": value3183(s.word("tool string body"), "body")})},
		"tool filled path": s.filled3183("tool filled path"),
	}
	for what, more := range byForm {
		if out := c.call("api_invoke_endpoint", with3183(s.letter(s.off, what, false), more)); asMap(out["body"])["accepted"] != true {
			t.Errorf("%s: answered %v", what, out)
		}
		calls++
		s.arrived(what)
	}

	// The caller reads the whole failure; what is stored is its status.
	_, text, err := c.callRaw("api_invoke_endpoint", s.letter(s.off, "upstream error", true))
	if err != nil || !strings.Contains(text, s.word("upstream error")+"body") {
		t.Errorf("the caller was not given the upstream's whole error (%v): %.300s", err, text)
	}
	s.arrived("upstream error")

	out := c.call("api_export", with3183(s.letter(s.off, "export", false), map[string]any{"name": "acc-3183.json"}))
	if out["asset_id"] == nil {
		t.Errorf("api_export answered %v", out)
	}
	s.arrived("export")
	if out := c.call("api_export", with3183(s.letter(s.off, "export refused upstream", true), landing3183())); number(t, out, "upstream_status") != http.StatusBadRequest {
		t.Errorf("a refused export does not say what the upstream answered: %v", out)
	}
	s.arrived("export refused upstream")

	unnamed := map[string]any{"connection": nil, "purpose": nil}
	raw := with3183(with3183(s.letter(s.off, "rest raw", false), s.filled3183("rest raw")), unnamed)
	rest := with3183(with3183(s.letter(s.off, "rest", false), s.filled3183("rest")), unnamed)
	for what, route := range map[string]string{"rest": "invoke", "rest raw": "invoke-raw"} {
		body := rest
		if route == "invoke-raw" {
			body = raw
		}
		if status, out := c.rest(http.MethodPost, "/api/v1/gateway/"+s.off+"/"+route, jsonBody(t, body)); status != http.StatusOK {
			t.Errorf("%s answered %d %v", route, status, out)
		}
		s.arrived(what)
	}
	calls += 5

	// Refused before it is sent: the path names a parameter nothing fills.
	s.refused(c, "api_invoke_endpoint", "refused before it is sent", with3183(s.letter(s.off, "refused before it is sent", false),
		map[string]any{"path_params": map[string]any{"other": value3183(s.word("refused before it is sent"), "path")}}))
	s.notSent("refused before it is sent")
	// An argument of the wrong type, whose refusal can quote it.
	s.refused(c, "api_invoke_endpoint", "argument of the wrong type", with3183(s.letter(s.off, "argument of the wrong type", false),
		map[string]any{"query_params": value3183(s.word("argument of the wrong type"), "query")}))
	s.notSent("argument of the wrong type")
	// A path no operation of the catalog matches.
	unmatched := s.word("path with no operation")
	if _, _, err := c.callRaw("api_invoke_endpoint", with3183(s.letter(s.off, "path with no operation", false),
		map[string]any{"operation_id": nil, "method": "POST", "path": "/nothing/" + unmatched + "path", "path_params": nil})); err != nil {
		t.Errorf("a path with no operation: %v", err)
	}

	s.background(c)
	s.held(peer)
	s.watched(owner)
	if out := handlerTest(t, c, map[string]any{
		"connection": s.off, "as_user": devOwnerEmail, "tool": "api_invoke_endpoint",
		"arguments": with3183(s.letter(s.off, "test panel", false), map[string]any{"connection": nil}),
	}); out["outcome"] == nil {
		t.Errorf("the test panel answered %v", out)
	}

	// A connection left as it is.
	c.call("api_invoke_endpoint", s.letter(s.kept, "kept", false))
	s.arrived("kept")
	keptRow := s.audited(s.kept, 1)[0]
	if args := asJSON(keptRow["parameters"]); keptRow["arguments_not_kept"] == true || !strings.Contains(args, s.word("kept")+"body") || !strings.Contains(args, s.word("kept")+"path") {
		t.Errorf("the connection left as it is was recorded without what was sent: %v", keptRow)
	}

	// The rows above, the path no operation matches, two background exports, the
	// held call twice and the watched one.
	s.auditRows(s.audited(s.off, calls+6))
	s.indexed(s.off)
	found := s.database()
	for _, table := range []string{"audit_logs", "call_records"} {
		if !slices.Contains(found[table], "kept") {
			t.Errorf("the search of %s does not find what the connection left as it is was sent, so it proves nothing: %v", table, found[table])
		}
	}
	records := c.list("/api/v1/admin/calls?per_page=50&connection=" + s.off)
	if len(records) == 0 {
		t.Error("no call to the connection is in the call catalog")
	}
	for _, r := range records {
		if m := asMap(r); m["arguments_not_kept"] != true || len(s.holds(asJSON(m))) > 0 {
			t.Errorf("a call's record: %v", m)
		}
	}
	s.heldNowhere("kept")
}

// auditRows holds every row of the connection to what an audit row says, and
// the row of the path no operation matches to its method alone.
func (s *letters3183) auditRows(rows []map[string]any) {
	s.t.Helper()
	unmatched, failures := 0, 0
	for _, r := range rows {
		if !callargs.Sends(asString(r["tool_name"])) {
			continue // a call carrying one, such as manage_script's test panel
		}
		params := asMap(r["parameters"])
		if r["arguments_not_kept"] != true || params["connection"] != s.off {
			s.t.Errorf("a row does not say its arguments were not kept: %v", r)
		}
		for _, field := range []string{"id", "timestamp", "user_id", "tool_name", "connection"} {
			if r[field] == nil || r[field] == "" {
				s.t.Errorf("a row has no %s: %v", field, r)
			}
		}
		if _, ok := r["duration_ms"]; !ok {
			s.t.Errorf("a row has no duration: %v", r)
		}
		switch {
		case params["path"] == marker3183 && params["method"] == "POST":
			unmatched++
		case params["path"] == template3183:
			if params["operation_id"] != "sendLetter" || params["body"] != marker3183 {
				s.t.Errorf("a call to the operation is recorded as %v", params)
			}
		case params["path"] != nil:
			s.t.Errorf("a row's path is %v, which is neither the operation's nor the marker", params["path"])
		}
		if text := asString(r["error_message"]); strings.Contains(text, "answered 400") {
			failures++
		}
		if r["success"] == true && params["path"] == template3183 {
			if number(s.t, r, "request_chars") == 0 || number(s.t, r, "response_chars") == 0 {
				s.t.Errorf("a call's row has no sizes: %v", r)
			}
		}
	}
	if unmatched == 0 {
		s.t.Error("no row holds the path no operation matches as its method alone")
	}
	if failures == 0 {
		s.t.Error("no row says the upstream answered 400")
	}
}

// background exports in the background, once answered and once refused
// upstream, and reads each export's answer by its key.
func (s *letters3183) background(c *client) {
	s.t.Helper()
	for what, refuse := range map[string]bool{"background export": false, "background export refused upstream": true} {
		key := handlerNonce("acc-3183-key")
		args := with3183(s.letter(s.off, what, refuse), map[string]any{"name": "acc-3183-background.json", "async": true, "idempotency_key": key})
		started := c.call("api_export", args)
		if started["status"] != "running" && started["asset_id"] == nil {
			s.t.Errorf("%s did not start: %v", what, started)
		}
		waitFor(s.t, what, func() (bool, string) {
			res, text, err := c.callRaw("api_export", maps.Clone(args))
			if err != nil {
				return false, err.Error()
			}
			return !res.IsError && strings.Contains(text, "asset_id") && strings.Contains(text, `"upstream_status": 400`) == refuse, text
		})
		s.arrived(what)
	}
}

// held holds the peer's letters for an administrator, and approves one: the
// request and its rendering name the operation and nothing sent.
func (s *letters3183) held(peer *client) {
	s.t.Helper()
	policy := handlerNonce("acc-3183-held")
	saveHandlerScript(s.t, s.admin, policy, approvalPolicy, "decide")
	bindHandler(s.t, s.admin, policy, "", "policy", map[string]any{
		"connection": s.off, "operations": []string{"POST /letters/*"}, "users": []string{devPeerEmailAddr},
	})
	args := s.letter(s.off, "held call", false)
	res, text, err := peer.callRaw("api_invoke_endpoint", maps.Clone(args))
	if err != nil || codeOf(res) != "APPROVAL_REQUIRED" {
		s.t.Fatalf("the call was not held (%v): %s", err, text)
	}
	s.notSent("held call")
	filed := peer.call("manage_approval", map[string]any{
		"command": "submit", "kind": "call", "tool": "api_invoke_endpoint", "calls": 1, "reason": "One letter.",
		"arguments": with3183(args, map[string]any{"purpose": nil}),
	})
	if filed["status"] != "pending" || len(s.holds(asString(filed["rendering"]))) > 0 || !strings.Contains(asString(filed["rendering"]), "POST "+template3183) || filed["connection"] != s.off {
		s.t.Errorf("the request filed reads %v", filed)
	}
	seen := s.admin.call("manage_approval", map[string]any{"command": "get", "id": filed["id"]})
	if held := s.holds(asJSON(seen)); len(held) > 0 {
		s.t.Errorf("the approver is shown what was sent: %v", seen)
	}
	s.admin.call("manage_approval", map[string]any{
		"command": "decide", "id": filed["id"], "decision": "approve", "calls": 1,
		"until": time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
	})
	if res, text, err := peer.callRaw("api_invoke_endpoint", maps.Clone(args)); err != nil || res.IsError {
		s.t.Errorf("the approved call was refused (%v): %s", err, text)
	}
	s.arrived("held call")
}

// watched has a watch read the owner's letter: it is run with the operation
// and not what was sent.
func (s *letters3183) watched(owner *client) {
	s.t.Helper()
	watch := handlerNonce("acc-3183-watch")
	s.admin.saveScript(map[string]any{"command": "create", "name": watch, "source": countingWatch}, nil)
	bindHandler(s.t, s.admin, watch, "", "watch", map[string]any{
		"connection": s.off, "operations": []string{"sendLetter"}, "users": []string{devOwnerEmail},
	})
	owner.call("api_invoke_endpoint", s.letter(s.off, "watched call", false))
	s.arrived("watched call")
	for _, run := range awaitWatchRuns(s.t, s.admin, watch, 1) {
		if run["status"] != "succeeded" {
			s.t.Errorf("the watch's run: %v", run)
		}
	}
}

// source3183 is a script that sends what's word to conn. The word is written
// in two halves, so the script's own source is not a copy of it.
func (s *letters3183) source(conn, what, entry string) string {
	w := s.word(what)
	return fmt.Sprintf(`def letter():
    """One letter, sent in every part of a request."""
    word = "".join([%q, %q])
    return {
        "connection": %q, "operation_id": "sendLetter",
        "path_params": {"name": word + "path"},
        "query_params": {"note": word + "query"},
        "headers": {"X-Letter-Note": word + "header"},
        "body": {"text": word + "body"},
        "purpose": "Acceptance #3183: a letter a script sends.",
    }

%s`, w[:len(w)/2], w[len(w)/2:], conn, entry)
}

const main3183 = `def main():
    """Sends a letter; asked to, two the service refuses and one refused before it is sent, which ends the run."""
    answered = platform.call("api_invoke_endpoint", letter())
    if run.params["refuse"]:
        sent = letter()
        sent["query_params"]["refuse"] = "1"
        platform.call("api_invoke_endpoint", sent)
        export = {"name": "acc-3183-script.json", "resource": {"path": "acceptance/issue-3183", "filename": "script.json"}}
        platform.call("api_export", sent | export)
        platform.call("api_invoke_endpoint", sent | {"query_params": sent["query_params"]["note"]})
    platform.result(answered["status"])
`

const handle3183 = `def handle(_req):
    """Sends a letter for whoever asks."""
    return {"json": {"status": platform.call("api_invoke_endpoint", letter())["status"]}}
`

var params3183 = []any{map[string]any{"name": "refuse", "type": "bool", "required": true, "description": "Whether to send a letter that is refused."}}

// TestIssue3183_AScriptsCallsAreKeptWithoutTheirArguments: a draft, a run, a
// run that fails on a refusal that can quote what was sent, an export and an
// endpoint script leave nothing they sent in the run, its recording or its
// error; the run's page says what its recording leaves out; a script on a
// connection left as it is records what it does today.
func TestIssue3183_AScriptsCallsAreKeptWithoutTheirArguments(t *testing.T) {
	s := newLetters3183(t)
	c := s.admin
	name := handlerNonce("acc-3183-run")
	created := c.saveScriptCovering(map[string]any{"command": "create", "name": name, "source": s.source(s.off, "script", main3183), "params": params3183},
		map[string]any{"refuse": false}, map[string]any{"refuse": true})
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	s.arrived("script")
	runs, page := map[bool]map[string]any{}, ""
	for _, refuse := range []bool{false, true} {
		_, text, err := c.callRaw("run_script", map[string]any{"name": name, "args": map[string]any{"refuse": refuse}, "wait_seconds": 60})
		var run map[string]any
		if err != nil || json.Unmarshal([]byte(text), &run) != nil {
			t.Fatalf("running it with refuse %t (%v): %s", refuse, err, text)
		}
		if !refuse {
			page = "/api/v1/portal/scripts/" + asString(created["id"]) + "/runs/" + asString(run["run_id"])
		}
		runs[refuse] = c.call("manage_script", map[string]any{"command": "get_run", "run_id": run["run_id"]})
		if held := s.holds(asJSON(runs[refuse])); len(held) > 0 {
			t.Errorf("the run reads back what it sent: %v", runs[refuse])
		}
	}
	if runs[false]["status"] != "succeeded" || runs[true]["status"] != "failed" || !strings.Contains(asString(runs[true]["error"]), "Its message is not kept") {
		t.Errorf("the run ended %v, and the one refused %v with %v", runs[false]["status"], runs[true]["status"], runs[true]["error"])
	}
	status, shown := c.rest(http.MethodGet, page, http.NoBody)
	if status != http.StatusOK || asJSON(shown["arguments_not_kept_on"]) != asJSON([]string{s.off}) {
		t.Errorf("the run's page (%d) says its recording leaves out %v, want %s", status, shown["arguments_not_kept_on"], s.off)
	}

	endpoint := endpointName("acc-3183")
	saveEndpointScript(t, c, endpoint, s.source(s.off, "endpoint script", handle3183), `{"method": "POST"}`)
	bindEndpoint(t, c, endpoint, "", map[string]any{"endpoint": endpoint, "methods": []string{"POST"}, "auth_mode": "authenticated", "callers": []string{"*"}})
	if got := endpointRequest(t, c.base, http.MethodPost, "/endpoints/"+endpoint, bearer(c.apiKey), "{}"); got.status != http.StatusOK || !strings.Contains(got.body, "200") {
		t.Errorf("the endpoint answered %d %s", got.status, got.body)
	}
	s.arrived("endpoint script")

	kept := handlerNonce("acc-3183-kept")
	c.saveScriptCovering(map[string]any{"command": "create", "name": kept, "source": s.source(s.kept, "kept script", main3183), "params": params3183},
		map[string]any{"refuse": false}, map[string]any{"refuse": true})
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": kept}) })

	s.audited(s.off, 6)
	whole, without := 0, 0
	for _, rec := range s.recordings() {
		for _, call := range rec.Calls {
			switch asString(call.Args["connection"]) {
			case s.kept:
				if call.ArgumentsNotKept || !slices.Contains(s.holds(asJSON(call.Args)), "kept script") {
					t.Errorf("a call to the connection left as it is was recorded as %v", call)
				}
				whole++
			case s.off:
				if !call.ArgumentsNotKept || call.Args["body"] != marker3183 || call.Args["path"] != template3183 {
					t.Errorf("a call to the connection was recorded as %v", call)
				}
				without++
			}
		}
	}
	if whole == 0 || without == 0 {
		t.Fatalf("the recordings hold %d calls to one connection and %d to the other", whole, without)
	}
	s.heldNowhere("kept script")
}

// TestIssue3183_ATestMatchesThoseCallsByTheirOrder: a test replaying such a
// recording answers a call whatever it sends, and one call too many is refused
// saying why it cannot be matched by its arguments.
func TestIssue3183_ATestMatchesThoseCallsByTheirOrder(t *testing.T) {
	s := newLetters3183(t)
	c, name := s.admin, handlerNonce("acc-3183-test")
	source := func(what string, letters int) string {
		return s.source(s.off, what, fmt.Sprintf(`def main():
    """Sends the letters."""
    platform.result([platform.call("api_invoke_endpoint", letter())["status"] for _ in range(%d)])
`, letters))
	}
	ran := c.call("manage_script", map[string]any{"command": "run_draft", "name": name, "source": source("drafted", 1), "allow_writes": true})
	recording := asString(ran["recording"])
	if ran["status"] != "succeeded" || recording == "" {
		t.Fatalf("the draft: %v", ran)
	}
	test := func(letters int) map[string]any {
		return c.call("manage_script", map[string]any{"command": "test", "name": name, "source": source("replayed", letters) + fmt.Sprintf(`
def test_letters():
    """The letters are answered from the draft."""
    testing.replay(%q)
    main()
    assert.eq(testing.outputs().result, [200])
`, recording)})
	}
	if out := test(1); out["ok"] != true {
		t.Errorf("a letter with other words was not answered by its order: %v", out)
	}
	want := "api_invoke_endpoint on " + s.off + ": the recording has 1 call to this connection and the test made 2. " +
		"Its arguments are not kept, so calls are matched by their order."
	if out := test(2); out["ok"] != false || !strings.Contains(asJSON(out), want) {
		t.Errorf("one call too many does not say %q: %v", want, out)
	}
	s.notSent("replayed")
}

// TestIssue3183_OnlyAnAdministratorChangesIt: the setting is on until an
// administrator turns it off; each change has an audit row naming who made it;
// the connection says when it changed; a save that leaves the setting out does
// not turn it back on; what was recorded before a change is not rewritten; and
// nobody else reaches it.
func TestIssue3183_OnlyAnAdministratorChangesIt(t *testing.T) {
	s := newLetters3183(t)
	c, route := s.admin, connection3183(s.kept)
	state := func() map[string]any {
		for _, r := range effective3183(t, c) {
			if m := asMap(r); m["name"] == s.kept && m["kind"] == "api" {
				return asMap(m["call_arguments"])
			}
		}
		t.Fatalf("%s is not among the connections", s.kept)
		return nil
	}
	changes := func() []map[string]any {
		var out []map[string]any
		for _, r := range c.list("/api/v1/admin/audit/events?per_page=50&connection=" + s.kept) {
			if m := asMap(r); m["tool_name"] == argchange.ToolName {
				out = append(out, m)
			}
		}
		return out
	}
	if got := state(); got["kept"] != true || len(listOf(got, "changes")) != 0 || len(changes()) != 0 {
		t.Errorf("a connection left as it is reads %v", got)
	}
	c.call("api_invoke_endpoint", s.letter(s.kept, "before the change", false))
	s.audited(s.kept, 1)

	_, stored := c.rest(http.MethodGet, route, http.NoBody)
	save := func(by *client, kept any) int {
		cfg := maps.Clone(asMap(stored["config"]))
		delete(cfg, "keep_call_arguments")
		if kept != nil {
			cfg["keep_call_arguments"] = kept
		}
		return by.restJSON(http.MethodPut, route, map[string]any{"config": cfg, "description": "Acceptance #3183"})
	}
	for who, key := range map[string]string{"an owner": devOwnerAPIKey, "an analyst": viewerKey2947} {
		if status := save(connectAs(t, key), false); status != http.StatusForbidden && status != http.StatusUnauthorized {
			t.Errorf("%s saved the connection: %d", who, status)
		}
	}
	if got := state(); got["kept"] != true {
		t.Fatalf("somebody who is no administrator changed it: %v", got)
	}

	if status := save(c, false); !succeeded(status) {
		t.Fatalf("turning it off: %d", status)
	}
	// A client that does not know the setting saves without it.
	if status := save(c, nil); !succeeded(status) {
		t.Fatalf("saving without it: %d", status)
	}
	got := state()
	if made := listOf(got, "changes"); got["kept"] != false || len(made) != 1 || made[0]["kept"] != false || made[0]["by"] == "" || made[0]["at"] == nil {
		t.Errorf("after it is turned off the connection reads %v", got)
	}
	eventually(t, "the change is in the audit log", func() bool { return len(changes()) == 1 })
	if row := changes()[0]; row["user_email"] == "" || row["purpose"] != s.kept+": Keep call arguments turned off" || asMap(row["parameters"])["keep_call_arguments"] != false {
		t.Errorf("the change's audit row: %v", row)
	}

	eventually(t, "a call after the change is kept without its arguments on each replica", func() bool {
		c.call("api_invoke_endpoint", with3183(s.letter(s.kept, "kept", false), map[string]any{"body": map[string]any{"n": 1}, "query_params": nil, "headers": nil, "path_params": map[string]any{"name": "x"}}))
		rows := s.audited(s.kept, 1)
		return rows[0]["arguments_not_kept"] == true
	})
	before := s.audited(s.kept, 2)
	if first := before[len(before)-1]; first["arguments_not_kept"] == true || !strings.Contains(asJSON(first["parameters"]), s.word("before the change")) {
		t.Errorf("the row recorded before the change was rewritten: %v", first)
	}

	if status := save(c, true); !succeeded(status) {
		t.Fatalf("turning it on: %d", status)
	}
	if got := state(); got["kept"] != true || len(listOf(got, "changes")) != 2 {
		t.Errorf("after it is turned on again the connection reads %v", got)
	}
	eventually(t, "both changes are in the audit log", func() bool { return len(changes()) == 2 })
}

// effective3183 is every connection as the Connections page lists them.
func effective3183(t *testing.T, c *client) []any {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, c.base+"/api/v1/admin/connection-instances/effective", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close() //nolint:errcheck // best-effort close after read
	var out []any
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("the connections: %d %v", res.StatusCode, err)
	}
	return out
}
