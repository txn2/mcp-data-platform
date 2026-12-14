//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

// Acceptance for #3014: select, a JMESPath expression api_invoke_endpoint and
// api_export apply to the parsed response before the result is cut, merged or
// written.
//
// The upstream is a server the test starts on this machine, with an OpenAPI
// catalog: the api-test fixture has no list of 600-byte entries, and what it
// was sent has to be counted. The platform is the real one, called through its
// MCP tools and its REST route.
//
// There is nothing to see in the portal beyond what is there: select is an
// argument of one call, and the audit row and the asset's provenance show it
// as they show every argument.
//
// Wire forms: select is a string, the one form its schema admits; a number, a
// list and an object are refused by it. decode is a string. paginate is an
// object.

const (
	purpose3014 = "Acceptance #3014: read only the fields a task needs."
	total3014   = 200
	// value3014 is in the upstream's answers, and in no error.
	value3014 = "hunter2-upstream-value"
	card3014  = "4111 1111 1111 1111"
)

const spec3014 = `
openapi: 3.0.3
info: {title: Files, version: "1"}
paths:
  /entries:
    get:
      operationId: listEntries
      summary: List entries
      parameters:
        - {name: offset, in: query, schema: {type: integer, default: 0}}
        - {name: limit, in: query, schema: {type: integer, default: 200}}
      responses: {"200": {description: ok}}
`

// files3014 is the upstream: how many requests it got, and 200 entries of at
// least 600 bytes each.
type files3014 struct {
	mu       sync.Mutex
	requests int
}

func (f *files3014) sent() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests
}

func entry3014(i int) map[string]any {
	return map[string]any{".tag": "file", "name": fmt.Sprintf("report-%03d.pdf", i), "id": i, "rev": strings.Repeat("a", 560)}
}

func (f *files3014) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.requests++
	f.mu.Unlock()
	answer := func(status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	switch r.URL.Path {
	case "/entries":
		at, size := issue1915Int(r.URL.Query().Get("offset")), issue1915Int(r.URL.Query().Get("limit"))
		if size == 0 {
			size = total3014
		}
		entries := []map[string]any{}
		for i := at; i < min(at+size, total3014); i++ {
			entries = append(entries, entry3014(i))
		}
		answer(http.StatusOK, map[string]any{"entries": entries, "total": total3014})
	case "/echo":
		answer(http.StatusOK, map[string]any{"token": r.URL.Query().Get("token"), "rows": entries3014(60)})
	case "/card-3014":
		answer(http.StatusOK, map[string]any{"card": map[string]any{"number": card3014}})
	case "/value":
		answer(http.StatusOK, map[string]any{"value": value3014, "list": []any{value3014, 7}})
	case "/feed":
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(`<feed><item id="7">feed-item-one</item><item id="8">feed-item-two</item></feed>`))
	case "/text":
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte(value3014 + " in plain text"))
	default:
		answer(http.StatusNotFound, map[string]any{"error": "no such folder", "entries": []any{map[string]any{"name": "nearest"}}})
	}
}

func entries3014(n int) []map[string]any {
	out := make([]map[string]any, n)
	for i := range out {
		out[i] = entry3014(i)
	}
	return out
}

// connect3014 starts the upstream and registers a cataloged connection over
// it.
func connect3014(t *testing.T, c *client) (*files3014, string) {
	t.Helper()
	up := &files3014{}
	srv := httptest.NewServer(http.HandlerFunc(up.serve))
	t.Cleanup(srv.Close)
	conn := "acc-3014-" + unique1579()
	catalog := "/api/v1/admin/api-catalogs"
	if status := c.restJSON(http.MethodPost, catalog, map[string]any{"id": conn, "name": conn, "display_name": "Acceptance 3014", "description": "A file listing."}); !succeeded(status) {
		t.Fatalf("create catalog: HTTP %d", status)
	}
	t.Cleanup(func() { c.rest(http.MethodDelete, catalog+"/"+conn, http.NoBody) })
	if status := c.restJSON(http.MethodPut, catalog+"/"+conn+"/specs/files", map[string]any{"source_kind": "inline", "content": spec3014}); !succeeded(status) {
		t.Fatalf("add spec: HTTP %d", status)
	}
	cfg := fixtureConnectionConfig(conn, conn)
	cfg["base_url"] = srv.URL
	route := "/api/v1/admin/connection-instances/api/" + conn
	if status := c.restJSON(http.MethodPut, route, map[string]any{"config": cfg, "description": "Acceptance #3014"}); !succeeded(status) {
		t.Fatalf("register connection: HTTP %d", status)
	}
	t.Cleanup(func() { c.rest(http.MethodDelete, route, http.NoBody) })
	return up, conn
}

func get3014(conn, path, expr string) map[string]any {
	return map[string]any{"connection": conn, "method": "GET", "path": path, "select": expr, "purpose": purpose3014}
}

// refused3014 is the text of a call that must be a tool error.
func refused3014(t *testing.T, c *client, tool string, args map[string]any) string {
	t.Helper()
	res, text, err := c.callRaw(tool, args)
	if err != nil {
		t.Fatalf("%s: the call did not answer: %v", tool, err)
	}
	if !res.IsError {
		t.Errorf("%s with select %.60v answered: %.300s", tool, args["select"], text)
	}
	return text
}

// assertNames3014 holds a selection to the 200 names and nothing else.
func assertNames3014(t *testing.T, rows []map[string]any) {
	t.Helper()
	if len(rows) != total3014 {
		t.Fatalf("got %d entries; want all %d", len(rows), total3014)
	}
	for i, row := range rows {
		if len(row) != 1 || row["name"] != fmt.Sprintf("report-%03d.pdf", i) {
			t.Fatalf("entry %d is %v; want its name alone", i, row)
		}
	}
}

func TestIssue3014_AllTheNamesOfALongListComeBackWhole(t *testing.T) {
	c := connect(t)
	_, conn := connect3014(t, c)
	out := issue1915Invoke(t, c, get3014(conn, "/entries", "entries[].{name: name}"))
	rows := listOf(out, "body")
	assertNames3014(t, rows)
	if out["body_truncated"] != nil || out["hint"] != nil {
		t.Errorf("body_truncated %v, hint %v; want the list whole", out["body_truncated"], out["hint"])
	}
	compact, _ := json.Marshal(rows)
	if read, kept := issue1915Int(out["body_bytes"]), issue1915Int(out["selected_bytes"]); read < total3014*600 || kept != len(compact) {
		t.Errorf("body_bytes %d, selected_bytes %d; want at least %d read and %d kept", read, kept, total3014*600, len(compact))
	}

	// The ticket's own expression, with the name that has to be quoted.
	out = issue1915Invoke(t, c, get3014(conn, "/entries", `entries[].{name: name, type: ".tag", size: size}`))
	if rows := listOf(out, "body"); len(rows) != total3014 || rows[0]["type"] != "file" || rows[0]["size"] != nil {
		t.Errorf("got %d entries, the first %v", len(rows), rows[:min(len(rows), 1)])
	}

	whole := issue1915Invoke(t, c, map[string]any{"connection": conn, "method": "GET", "path": "/entries"})
	if whole["body_truncated"] != true || whole["selected_bytes"] != nil {
		t.Errorf("without select: body_truncated %v, selected_bytes %v; want the list cut", whole["body_truncated"], whole["selected_bytes"])
	}
}

func TestIssue3014_PaginateMergesOnlyTheSelectedFields(t *testing.T) {
	c := connect(t)
	_, conn := connect3014(t, c)
	args := get3014(conn, "/entries", "entries[].{name: name}")
	args["query_params"] = map[string]any{"offset": 0, "limit": 60}
	args["paginate"] = map[string]any{"items": "entries", "page_param": "offset", "page_step": 60}
	out := issue1915Invoke(t, c, args)
	assertNames3014(t, listOf(out, "body"))
	if out["stopped_by"] != "end" || issue1915Int(out["items_merged"]) != total3014 {
		t.Errorf("stopped_by %v after %v items", out["stopped_by"], out["items_merged"])
	}
	if read, kept := issue1915Int(out["body_bytes"]), issue1915Int(out["selected_bytes"]); read < total3014*600 || kept == 0 || kept >= read/10 {
		t.Errorf("body_bytes %d, selected_bytes %d; want what was read and what was kept", read, kept)
	}
}

func TestIssue3014_AnExportHoldsOnlyTheSelectedFields(t *testing.T) {
	c := connect(t)
	_, conn := connect3014(t, c)
	for name, more := range map[string]map[string]any{
		"one response": {},
		"a page walk": {
			"query_params": map[string]any{"offset": 0, "limit": 60}, "async": false,
			"paginate": map[string]any{"items": "entries", "page_param": "offset", "page_step": 60},
		},
	} {
		t.Run(name, func(t *testing.T) {
			args := get3014(conn, "/entries", "entries[].{name: name}")
			args["name"] = "acc-3014.json"
			for k, v := range more {
				args[k] = v
			}
			out := c.call("api_export", args)
			id := asString(out["asset_id"])
			if id == "" {
				t.Fatalf("no asset: %v", out)
			}
			deleteAfter1875(t, c, id)
			var rows []map[string]any
			if err := json.Unmarshal([]byte(assetContent2127(t, c, id)), &rows); err != nil {
				t.Fatal(err)
			}
			assertNames3014(t, rows)
		})
	}
}

func TestIssue3014_AnInvalidExpressionIsRefusedAndNothingIsSent(t *testing.T) {
	c := connect(t)
	up, conn := connect3014(t, c)
	for expr, want := range map[string]string{
		"entries[":                   "at character 9",
		"entries[?name = 'a']":       "a comparison is written ==",
		"typeof(entries)":            "there is no function typeof()",
		"length(entries, total)":     "length() takes 1 argument, not 2",
		strings.Repeat("a", 5000):    "longer than 4096 characters",
		strings.Repeat("(", 4000):    "nested more than 100 deep",
		strings.Repeat("[?", 2000):   "nested more than 100 deep",
		"`1` | " + "\"unclosed name": "not closed",
	} {
		for _, tool := range []string{"api_invoke_endpoint", "api_export"} {
			args := get3014(conn, "/entries", expr)
			if tool == "api_export" {
				args["name"] = "acc-3014-refused.json"
			}
			if text := refused3014(t, c, tool, args); !strings.Contains(text, want) {
				t.Errorf("%s with %.40q: %.300s; want the parser's %q", tool, expr, text, want)
			}
		}
	}
	for _, other := range []any{7, []any{"entries"}, map[string]any{"name": "name"}} {
		args := get3014(conn, "/entries", "")
		args["select"] = other
		refused3014(t, c, "api_invoke_endpoint", args)
	}
	args := get3014(conn, "/entries", "entries")
	args["decode"] = "text"
	if text := refused3014(t, c, "api_invoke_endpoint", args); !strings.Contains(text, "asks for the body unparsed") {
		t.Errorf("decode text: %s", text)
	}
	if got := up.sent(); got != 0 {
		t.Errorf("the upstream received %d requests; want none", got)
	}
}

// An expression is a caller's, and a short one can be written to take
// gigabytes. Each of these ends in an error of a bounded size, and the process
// goes on answering.
func TestIssue3014_AHostileExpressionStopsAndThePlatformAnswers(t *testing.T) {
	c := connect(t)
	_, conn := connect3014(t, c)
	for name, expr := range map[string]string{
		"a list doubled":           "@" + strings.Repeat("|[@,@][]", 100),
		"a list shared":            "@" + strings.Repeat("|[@,@]", 200),
		"an object shared":         "@" + strings.Repeat("|{a:@,b:@}", 100),
		"a shared value as text":   "@" + strings.Repeat("|[@,@]", 60) + "|to_string(@)",
		"text doubled":             "entries[0].rev" + strings.Repeat("|[@,@]|join('',@)", 100),
		"shared values compared":   "[@" + strings.Repeat("|[@,@]", 40) + ",@" + strings.Repeat("|[@,@]", 40) + "]|[0]==[1]",
		"each item over all items": "entries|map(&length(@),@)|[@,@,@,@,@,@,@,@][]" + strings.Repeat("|[@,@,@,@,@,@,@,@][]", 12),
	} {
		for _, tool := range []string{"api_invoke_endpoint", "api_export"} {
			args := get3014(conn, "/entries", expr)
			if tool == "api_export" {
				args["name"] = "acc-3014-hostile.json"
			}
			text := refused3014(t, c, tool, args)
			if !strings.Contains(text, "more than one call allows") || len(text) > 2000 {
				t.Errorf("%s: %s answered %d characters: %.300s; want it stopped at a limit", name, tool, len(text), text)
			}
		}
		out := issue1915Invoke(t, c, get3014(conn, "/entries", "length(entries)"))
		if issue1915Int(out["body"]) != total3014 {
			t.Fatalf("after %s the platform answered %v", name, out)
		}
	}
}

// A transform masks a field by where it is in the response. A caller it
// covers cannot move the field out of its reach with select, on either tool.
func TestIssue3014_ACoveredCallerNeverGetsTheMaskedValue(t *testing.T) {
	admin := connect(t)
	up, conn := connect3014(t, admin)
	persona, covered, _ := tempPersona(t, admin, "acc-3014-mask", nil)
	name := handlerNonce("acc-3014-mask")
	saveHandlerScript(t, admin, name, maskTransform, "transform")
	bindHandler(t, admin, name, "", "transform", map[string]any{"connection": conn, "personas": []string{persona}, "protected": []string{"body.card.number"}})

	plain := map[string]any{"connection": conn, "method": "GET", "path": "/card-3014", "purpose": purpose3014}
	if res, text, err := covered.callRaw("api_invoke_endpoint", plain); err != nil || res.IsError || !strings.Contains(text, "**** 1111") || strings.Contains(text, card3014) {
		t.Fatalf("without select the value is not masked: %v %s", err, text)
	}
	before := up.sent()
	backwards := []rune(card3014)
	slices.Reverse(backwards)
	for _, expr := range []string{"card.number", "{n: card.number}", "reverse(card.number)", "card", "@", "to_string(card)"} {
		for _, tool := range []string{"api_invoke_endpoint", "api_export"} {
			args := get3014(conn, "/card-3014", expr)
			if tool == "api_export" {
				args["name"] = "acc-3014-covered.json"
			}
			text := refused3014(t, covered, tool, args)
			if !strings.Contains(text, "a transform covers this call") {
				t.Errorf("%s with %s: %s", tool, expr, text)
			}
			for _, form := range append(issue2820Encodings(card3014), string(backwards)) {
				if strings.Contains(text, form) {
					t.Errorf("%s with %s gave the covered caller the value as %q", tool, expr, form)
				}
			}
		}
	}
	if got := up.sent(); got != before {
		t.Errorf("the upstream received %d requests for refused calls", got-before)
	}
	if out := issue1915Invoke(t, admin, get3014(conn, "/card-3014", "card.number")); out["body"] != card3014 {
		t.Errorf("a caller no transform covers got %v", out["body"])
	}
}

// A stored secret the upstream echoes is redacted before select reads the
// body, so no expression gives it in another form; and the calls handed back
// hold its placeholder.
func TestIssue3014_AFilledSecretIsNeverSelected(t *testing.T) {
	c := connect(t)
	_, conn := connect3014(t, c)
	name, value := secret2051(t, c, nil, conn)
	placeholder := "{{secret:" + name + "}}"
	backwards := []rune(value)
	slices.Reverse(backwards)
	forms := append(issue2820Encodings(value), issue2820Encodings(string(backwards))...)
	for _, expr := range []string{"token", "reverse(token)", "{a: token, b: reverse(token)}", "join('|', [token, token])", "to_array(token)", "reverse(rows)", "'" + placeholder + "'"} {
		args := get3014(conn, "/echo", expr)
		args["query_params"] = map[string]any{"token": placeholder}
		text := asJSONString(t, issue1915Invoke(t, c, args))
		for _, form := range forms {
			if strings.Contains(text, form) {
				t.Errorf("select %s gave the secret's value as %q", expr, form)
			}
		}
		if expr == "reverse(rows)" && !strings.Contains(text, placeholder) {
			t.Errorf("the cut result's export_arguments do not hold the placeholder: %.400s", text)
		}
	}
}

// What the upstream answered is in no error select raises.
func TestIssue3014_AnErrorNeverRepeatsTheResponse(t *testing.T) {
	c := connect(t)
	_, conn := connect3014(t, c)
	for _, tc := range []struct{ path, expr, want string }{
		{"/value", "abs(value)", "takes number as argument 1, not string"},
		{"/value", "sum(list)", "one holding string"},
		{"/value", "sort(list)", "all of one type"},
		{"/value", "keys(value)", "takes object"},
		{"/text", "value", "the response is not JSON"},
		{"/feed", "children", "the response is not JSON"},
	} {
		for _, tool := range []string{"api_invoke_endpoint", "api_export"} {
			args := get3014(conn, tc.path, tc.expr)
			if tool == "api_export" {
				args["name"] = "acc-3014-error.json"
			}
			text := refused3014(t, c, tool, args)
			if !strings.Contains(text, tc.want) || !strings.Contains(text, "answered 200, so the request was made") {
				t.Errorf("%s %s: %s; want %q and that the request was made", tool, tc.expr, text, tc.want)
			}
			for _, form := range append(issue2820Encodings(value3014), "feed-item-one", "feed-item-two") {
				if strings.Contains(text, form) {
					t.Errorf("%s %s: the error repeats the response: %s", tool, tc.expr, text)
				}
			}
		}
	}
}

// A selection that is itself past the budget reads on with the same select,
// and one that is in another order says why it does not.
func TestIssue3014_ACutSelectionReadsOn(t *testing.T) {
	c := connect(t)
	_, conn := connect3014(t, c)
	args := map[string]any{"connection": conn, "operation_id": "listEntries", "select": "entries[].{name: name, rev: rev}"}
	var names []string
	for range 60 {
		out := issue1915Invoke(t, c, args)
		for _, row := range listOf(out, "body") {
			names = append(names, asString(row["name"]))
		}
		next, ok := out["next_arguments"].(map[string]any)
		if !ok {
			break
		}
		if next["select"] != "entries[].{name: name, rev: rev}" {
			t.Fatalf("next_arguments = %v; want the same select", next)
		}
		args = next
	}
	if len(names) != total3014 || !slices.IsSorted(names) || len(slices.Compact(slices.Clone(names))) != total3014 {
		t.Errorf("read %d names; want each of %d once, in order", len(names), total3014)
	}
	out := issue1915Invoke(t, c, map[string]any{"connection": conn, "operation_id": "listEntries", "select": "reverse(entries)"})
	if out["next_arguments"] != nil || !strings.Contains(asString(out["hint"]), "not one value for each item") {
		t.Errorf("next_arguments %v, hint %v; want none, and why", out["next_arguments"], out["hint"])
	}
}

func TestIssue3014_AnErrorAnswerIsWholeAndXMLIsRead(t *testing.T) {
	c := connect(t)
	_, conn := connect3014(t, c)
	out := issue1915Invoke(t, c, get3014(conn, "/nowhere", "entries[].name"))
	body, _ := out["body"].(map[string]any)
	if issue1915Int(out["status"]) != http.StatusNotFound || body["error"] != "no such folder" || out["selected_bytes"] != nil {
		t.Errorf("a 404 answered %v; want it whole", out)
	}
	args := get3014(conn, "/feed", "children[].{id: attrs.id, text: text}")
	args["decode"] = "xml"
	out = issue1915Invoke(t, c, args)
	if rows := listOf(out, "body"); len(rows) != 2 || rows[1]["id"] != "8" || rows[1]["text"] != "feed-item-two" {
		t.Errorf("the XML tree gave %v", out["body"])
	}
	out = issue1915Invoke(t, c, get3014(conn, "/entries", "entries[].nmae"))
	if !strings.Contains(asString(out["hint"]), "an empty list") {
		t.Errorf("a misspelled name gave the hint %v", out["hint"])
	}
}

// The REST route a pipeline calls takes the same expression.
func TestIssue3014_TheRESTRouteSelectsTheSameWay(t *testing.T) {
	c := connect(t)
	up, conn := connect3014(t, c)
	route := "/api/v1/gateway/" + conn
	body := func(expr string) map[string]any {
		return map[string]any{"method": "GET", "path": "/entries", "select": expr}
	}
	status, out := c.rest(http.MethodPost, route+"/invoke", jsonBody(t, body("entries[].{name: name}")))
	if status != http.StatusOK || issue1915Int(out["selected_bytes"]) == 0 {
		t.Fatalf("HTTP %d, selected_bytes %v", status, out["selected_bytes"])
	}
	assertNames3014(t, listOf(out, "body"))
	before := up.sent()
	if status, out := c.rest(http.MethodPost, route+"/invoke", jsonBody(t, body("typeof(entries)"))); status != http.StatusBadRequest || !strings.Contains(asString(out["error"]), "there is no function typeof()") {
		t.Errorf("an expression that does not parse answered HTTP %d: %v", status, out)
	}
	if status, out := c.rest(http.MethodPost, route+"/invoke-raw", jsonBody(t, body("entries"))); status != http.StatusBadRequest || !strings.Contains(asString(out["error"]), "raw passthrough") {
		t.Errorf("the raw route answered HTTP %d: %v", status, out)
	}
	if got := up.sent(); got != before {
		t.Errorf("the upstream received %d requests for refused calls", got-before)
	}
}
