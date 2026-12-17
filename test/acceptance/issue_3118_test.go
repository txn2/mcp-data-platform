//go:build integration

package acceptance

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// Acceptance for #3118: find (text) or pattern (RE2) on api_invoke_endpoint
// searches the response, after select and before the answer is cut to the
// context budget, and answers matches in place of the body: each with its
// field's JSON path, the character offset, the text matched and at most 300
// characters around it. At most 50 matches come back, with matches_total and a
// note when there were more. No match is an empty list.
//
// The threat model: the response is the upstream's, read by a caller who may
// read it; a search is only a narrower view of it. What it must not do is give
// a caller a transform covers the text around a field the transform masks, so
// a covered call is refused before anything is sent, and the refusal holds the
// masked value in no form. A refused search sends nothing upstream.
//
// The upstream is a server the test starts on this machine with an OpenAPI
// catalog, as #3090's criteria do. The platform is the real one, called through
// api_invoke_endpoint and the gateway's REST route, which the API reference's
// Try it calls in the portal.
//
// Wire forms: find and pattern are strings, the one form each schema admits;
// select is a string, paginate an object. The REST route's body is a JSON
// object.

const (
	purpose3118 = "Acceptance #3118: find the one value a long response field holds."
	needle3118  = "XK-4410"
	// filler3118 pads the long field past the 32 KiB context budget.
	filler3118 = "lorem ipsum dolor sit amet "
	card3118   = "4111 1111 1111 1111"
)

const spec3118 = `
openapi: 3.0.3
info: {title: Pages, version: "1"}
paths:
  /page:
    get: {operationId: getPage, responses: {"200": {description: ok}}}
  /items:
    get: {operationId: listItems, responses: {"200": {description: ok}}}
  /many:
    get: {operationId: listMany, responses: {"200": {description: ok}}}
  /text:
    get: {operationId: getText, responses: {"200": {description: ok}}}
  /card:
    get: {operationId: getCard, responses: {"200": {description: ok}}}
`

type pages3118 struct{ hits atomic.Int64 }

func (u *pages3118) serve(w http.ResponseWriter, r *http.Request) {
	u.hits.Add(1)
	answer := func(v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	pad := strings.Repeat(filler3118, 1500)
	switch r.URL.Path {
	case "/page":
		answer(map[string]any{"id": 4410, "title": "Parts", "content": pad + "the part numbered " + needle3118 + " ships in May. " + pad})
	case "/items":
		answer(map[string]any{"items": []any{
			map[string]any{"id": 1, "notes": "nothing here"},
			map[string]any{"id": 2, "notes": "reorder " + needle3118 + " soon"},
		}})
	case "/many":
		answer(map[string]any{"log": strings.Repeat("XK-1000 ", 120)})
	case "/text":
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte(pad + needle3118 + pad))
	case "/card":
		answer(map[string]any{"card": map[string]any{"number": card3118}})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func connect3118(t *testing.T, c *client) (*pages3118, string) {
	t.Helper()
	up := &pages3118{}
	srv := httptest.NewServer(http.HandlerFunc(up.serve))
	t.Cleanup(srv.Close)
	conn := "acc-3118-" + unique1579()
	catalog := "/api/v1/admin/api-catalogs"
	if status := c.restJSON(http.MethodPost, catalog, map[string]any{"id": conn, "name": conn, "display_name": "Acceptance 3118", "description": "A pages API."}); !succeeded(status) {
		t.Fatalf("create catalog: HTTP %d", status)
	}
	t.Cleanup(func() { c.rest(http.MethodDelete, catalog+"/"+conn, http.NoBody) })
	if status := c.restJSON(http.MethodPut, catalog+"/"+conn+"/specs/pages", map[string]any{"source_kind": "inline", "content": spec3118}); !succeeded(status) {
		t.Fatalf("add spec: HTTP %d", status)
	}
	cfg := fixtureConnectionConfig(conn, conn)
	cfg["base_url"] = srv.URL
	route := "/api/v1/admin/connection-instances/api/" + conn
	if status := c.restJSON(http.MethodPut, route, map[string]any{"config": cfg, "description": "Acceptance #3118"}); !succeeded(status) {
		t.Fatalf("register connection: HTTP %d", status)
	}
	t.Cleanup(func() { c.rest(http.MethodDelete, route, http.NoBody) })
	return up, conn
}

func get3118(conn, path string, more map[string]any) map[string]any {
	args := map[string]any{"connection": conn, "method": "GET", "path": path, "purpose": purpose3118}
	for k, v := range more {
		args[k] = v
	}
	return args
}

func invoke3118(t *testing.T, c *client, args map[string]any) map[string]any {
	t.Helper()
	res, text, err := c.callRaw("api_invoke_endpoint", args)
	if err != nil || res.IsError {
		t.Fatalf("api_invoke_endpoint %v: %v %.400s", args, err, text)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("the result is not JSON: %v", err)
	}
	return out
}

// assertMatch3118 holds one match to the path, the text and a context of at
// most 300 characters around it.
func assertMatch3118(t *testing.T, m map[string]any, path, text string) {
	t.Helper()
	ctx := asString(m["context"])
	if m["path"] != path || m["match"] != text || !strings.Contains(ctx, text) || len([]rune(ctx)) > 300+len(text) {
		t.Errorf("match = %v; want %s at %s with the text around it", m, text, path)
	}
}

// TestIssue3118_FindsTheValueInAFieldPastTheBudget is the ticket's case: an
// 80 KB field is searched whole, and the answer is the match, not the body.
func TestIssue3118_FindsTheValueInAFieldPastTheBudget(t *testing.T) {
	c := connect(t)
	_, conn := connect3118(t, c)
	out := invoke3118(t, c, get3118(conn, "/page", map[string]any{"find": needle3118}))
	matches := listOf(out, "matches")
	if len(matches) != 1 {
		t.Fatalf("matches = %v; want one", out["matches"])
	}
	assertMatch3118(t, matches[0], "$.content", needle3118)
	if issue1915Int(matches[0]["offset"]) < 40000 {
		t.Errorf("offset = %v; want the character offset in the field", matches[0]["offset"])
	}
	if _, ok := out["body"]; ok {
		t.Errorf("the body came back beside the matches")
	}
	if issue1915Int(out["body_bytes"]) < 80000 || issue1915Int(out["matches_total"]) != 1 || out["matches_note"] != nil {
		t.Errorf("body_bytes %v, matches_total %v, note %v", out["body_bytes"], out["matches_total"], out["matches_note"])
	}

	// The same by operation_id, with a pattern.
	out = invoke3118(t, c, map[string]any{"connection": conn, "operation_id": "getPage", "pattern": `XK-\d{4}`, "purpose": purpose3118})
	if m := listOf(out, "matches"); len(m) != 1 || m[0]["match"] != needle3118 {
		t.Errorf("pattern matches = %v", out["matches"])
	}
}

// TestIssue3118_NoMatchIsAnEmptyList: matches is [] and never null or absent.
func TestIssue3118_NoMatchIsAnEmptyList(t *testing.T) {
	c := connect(t)
	_, conn := connect3118(t, c)
	out := invoke3118(t, c, get3118(conn, "/page", map[string]any{"find": "ZZ-0000"}))
	if m, ok := out["matches"].([]any); !ok || len(m) != 0 {
		t.Errorf("no match answered matches %#v; want []", out["matches"])
	}
}

// TestIssue3118_SearchesWhatSelectLeaves: select runs first, and the path is
// in the selection.
func TestIssue3118_SearchesWhatSelectLeaves(t *testing.T) {
	c := connect(t)
	_, conn := connect3118(t, c)
	out := invoke3118(t, c, get3118(conn, "/items", map[string]any{"select": "items[].notes", "find": needle3118}))
	if m := listOf(out, "matches"); len(m) != 1 {
		t.Fatalf("matches = %v", out["matches"])
	} else {
		assertMatch3118(t, m[0], "$[1]", needle3118)
	}
	out = invoke3118(t, c, get3118(conn, "/items", map[string]any{"find": needle3118}))
	if m := listOf(out, "matches"); len(m) != 1 || m[0]["path"] != "$.items[1].notes" {
		t.Errorf("without select matches = %v; want $.items[1].notes", out["matches"])
	}
}

// TestIssue3118_ATextBodyIsOneField and the cap of 50 with the total.
func TestIssue3118_ATextBodyAndTheCap(t *testing.T) {
	c := connect(t)
	_, conn := connect3118(t, c)
	out := invoke3118(t, c, get3118(conn, "/text", map[string]any{"find": needle3118}))
	if m := listOf(out, "matches"); len(m) != 1 {
		t.Errorf("text matches = %v", out["matches"])
	} else {
		assertMatch3118(t, m[0], "$", needle3118)
	}
	out = invoke3118(t, c, get3118(conn, "/many", map[string]any{"find": "XK-1000"}))
	if m := listOf(out, "matches"); len(m) != 50 || issue1915Int(out["matches_total"]) != 120 {
		t.Errorf("%d matches of %v; want 50 of 120", len(m), out["matches_total"])
	}
	if !strings.Contains(asString(out["matches_note"]), "The first 50 of 120 matches") {
		t.Errorf("matches_note = %v", out["matches_note"])
	}
}

// TestIssue3118_ARefusedSearchSendsNothing: both at once, a pattern that does
// not compile and one matching empty text are refused before the call.
func TestIssue3118_ARefusedSearchSendsNothing(t *testing.T) {
	c := connect(t)
	up, conn := connect3118(t, c)
	before := up.hits.Load()
	for want, more := range map[string]map[string]any{
		"not both":           {"find": "a", "pattern": "a"},
		"does not compile":   {"pattern": "XK-("},
		"matches empty text": {"pattern": "x*"},
	} {
		res, text, err := c.callRaw("api_invoke_endpoint", get3118(conn, "/page", more))
		if err != nil || !res.IsError || !strings.Contains(text, want) {
			t.Errorf("%v answered %v %.300s; want refused with %q", more, err, text, want)
		}
	}
	if got := up.hits.Load(); got != before {
		t.Errorf("the upstream received %d requests for refused searches", got-before)
	}
}

// TestIssue3118_ACoveredCallerCannotSearch: a transform masks the card number
// for a persona; that persona's search is refused, sends nothing, and the
// refusal holds the number in no form.
func TestIssue3118_ACoveredCallerCannotSearch(t *testing.T) {
	admin := connect(t)
	up, conn := connect3118(t, admin)
	persona, covered, _ := tempPersona(t, admin, "acc-3118-mask", nil)
	name := handlerNonce("acc-3118-mask")
	saveHandlerScript(t, admin, name, maskTransform, "transform")
	bindHandler(t, admin, name, "", "transform", map[string]any{"connection": conn, "personas": []string{persona}, "protected": []string{"body.card.number"}})

	before := up.hits.Load()
	for _, more := range []map[string]any{{"find": "1111"}, {"pattern": `\d{4} \d{4}`}, {"find": "card"}} {
		res, text, err := covered.callRaw("api_invoke_endpoint", get3118(conn, "/card", more))
		if err != nil || !res.IsError || !strings.Contains(text, "a transform covers this call") {
			t.Errorf("%v answered %v %.300s; want refused", more, err, text)
		}
		for _, form := range issue2820Encodings(card3118) {
			if strings.Contains(text, form) {
				t.Errorf("the refusal holds the masked value as %q", form)
			}
		}
	}
	if got := up.hits.Load(); got != before {
		t.Errorf("the upstream received %d requests for refused searches", got-before)
	}
	out := invoke3118(t, admin, get3118(conn, "/card", map[string]any{"find": "1111"}))
	if len(listOf(out, "matches")) != 3 {
		t.Errorf("a caller no transform covers got %v", out["matches"])
	}
}

// TestIssue3118_TheRESTRouteSearches: the route Try it calls takes find and
// pattern, and answers a refused one 400.
func TestIssue3118_TheRESTRouteSearches(t *testing.T) {
	c := connect(t)
	_, conn := connect3118(t, c)
	status, out := c.rest(http.MethodPost, "/api/v1/gateway/"+conn+"/invoke", jsonBody(t, map[string]any{
		"method": "GET", "path": "/page", "find": needle3118,
	}))
	if m := listOf(out, "matches"); status != http.StatusOK || len(m) != 1 || m[0]["path"] != "$.content" {
		t.Errorf("HTTP %d: %v", status, out["matches"])
	}
	status, _ = c.rest(http.MethodPost, "/api/v1/gateway/"+conn+"/invoke", jsonBody(t, map[string]any{
		"method": "GET", "path": "/page", "pattern": "XK-(",
	}))
	if status != http.StatusBadRequest {
		t.Errorf("a pattern that does not compile answered HTTP %d; want 400", status)
	}
}
