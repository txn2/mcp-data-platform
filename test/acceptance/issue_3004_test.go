//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// Acceptance for #3004: an operation that pages by a field of its JSON
// request body, as a POST search does, is read on from a cut and walked to its
// end.
//
// The api-test fixture pages only GET routes, so the search is a server the
// test starts on this machine, with an OpenAPI catalog declaring its body. The
// platform is the real one, called through its MCP tools and its REST route.
//
// There is nothing to see in the portal: paging is an argument of one call.
// The walk is in the audit row a person reads, as every walk is.
//
// Wire forms: body has no type in the schema, so it is sent as an object and
// as a string of JSON, and next_arguments.body is called back as the object it
// is returned as. The offset in it is sent as a number and as a string of
// digits. paginate is an object; paginate.in is "body", and anything else is
// refused by the schema.

const (
	purpose3004 = "Acceptance #3004: read a POST search to its end."
	total3004   = 250
)

const spec3004 = `
openapi: 3.0.3
info: {title: Search, version: "1"}
paths:
  /search:
    post:
      operationId: searchEntries
      summary: Search entries
      requestBody:
        content:
          application/json:
            schema: {$ref: "#/components/schemas/Search"}
      responses: {"200": {description: ok}}
components:
  schemas:
    Paged: {type: object, properties: {offset: {type: integer, default: 0}, limit: {type: integer, default: 100}}}
    Search:
      allOf:
        - {$ref: "#/components/schemas/Paged"}
        - {type: object, properties: {state: {type: string}, token: {type: string}}}
`

// search3004 is the upstream: what each request's body held, and 250 entries
// paged by it.
type search3004 struct {
	url    string
	mu     sync.Mutex
	bodies []map[string]any
}

func (s *search3004) serve(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var body map[string]any
	if json.Unmarshal(raw, &body) != nil {
		http.Error(w, `{"error":"the body is not a JSON object"}`, http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	s.bodies = append(s.bodies, body)
	s.mu.Unlock()
	paging := body
	if r.URL.Path == "/nested" {
		paging, _ = body["page"].(map[string]any)
	}
	at, size := issue1915Int(paging["offset"]), issue1915Int(paging["limit"])
	if size == 0 {
		size = 100
	}
	entries := []map[string]any{}
	for i := at; i < min(at+size, total3004); i++ {
		entries = append(entries, map[string]any{"id": i, "name": fmt.Sprintf("entry-%03d", i), "note": strings.Repeat("n", 500)})
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"rows": entries, "total": total3004})
}

func (s *search3004) received() []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]map[string]any(nil), s.bodies...)
}

// connect3004 starts the search and registers a connection over it, with the
// catalog when cataloged is set.
func connect3004(t *testing.T, c *client, cataloged bool) (*search3004, string) {
	t.Helper()
	up := &search3004{}
	srv := httptest.NewServer(http.HandlerFunc(up.serve))
	t.Cleanup(srv.Close)
	up.url = srv.URL
	conn, catalog := "acc-3004-"+unique1579(), ""
	if cataloged {
		catalog = conn
		route := "/api/v1/admin/api-catalogs"
		if status := c.restJSON(http.MethodPost, route, map[string]any{"id": catalog, "name": catalog, "display_name": "Acceptance 3004", "description": "A POST search."}); !succeeded(status) {
			t.Fatalf("create catalog: HTTP %d", status)
		}
		t.Cleanup(func() { c.rest(http.MethodDelete, route+"/"+catalog, http.NoBody) })
		if status := c.restJSON(http.MethodPut, route+"/"+catalog+"/specs/search", map[string]any{"source_kind": "inline", "content": spec3004}); !succeeded(status) {
			t.Fatalf("add spec: HTTP %d", status)
		}
	}
	cfg := fixtureConnectionConfig(conn, catalog)
	cfg["base_url"] = up.url
	route := "/api/v1/admin/connection-instances/api/" + conn
	if status := c.restJSON(http.MethodPut, route, map[string]any{"config": cfg, "description": "Acceptance #3004"}); !succeeded(status) {
		t.Fatalf("register connection: HTTP %d", status)
	}
	t.Cleanup(func() { c.rest(http.MethodDelete, route, http.NoBody) })
	return up, conn
}

// bodies3004 is each form a body is sent in.
func bodies3004(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	return map[string]any{"object": body, "string of JSON": asJSONString(t, body)}
}

func assertEntries3004(t *testing.T, rows []map[string]any) {
	t.Helper()
	if len(rows) != total3004 {
		t.Fatalf("read %d entries; want all %d", len(rows), total3004)
	}
	for i, row := range rows {
		if issue1915Int(row["id"]) != i {
			t.Fatalf("entry %d is %v; want each once, in order", i, row["id"])
		}
	}
}

func TestIssue3004_ACutResultNamesTheBodyThatReadsOn(t *testing.T) {
	c := connect(t)
	_, conn := connect3004(t, c, true)
	for form, body := range bodies3004(t, map[string]any{"state": "open", "offset": 0, "limit": 100}) {
		t.Run(form, func(t *testing.T) {
			args := map[string]any{"connection": conn, "operation_id": "searchEntries", "body": body}
			var rows []map[string]any
			cuts := 0
			for range 60 {
				out := issue1915Invoke(t, c, args)
				answer, _ := out["body"].(map[string]any)
				page := listOf(answer, "rows")
				rows = append(rows, page...)
				next, ok := out["next_arguments"].(map[string]any)
				if !ok {
					if len(rows) >= total3004 || len(page) == 0 {
						break
					}
					args["body"] = map[string]any{"state": "open", "offset": len(rows), "limit": 100}
					continue
				}
				cuts++
				issue1915AssertCut(t, out, len(page))
				sent, _ := next["body"].(map[string]any)
				if issue1915Int(sent["offset"]) != len(rows) || sent["state"] != "open" {
					t.Fatalf("next_arguments.body = %v; want offset %d and the rest as sent", next["body"], len(rows))
				}
				args = next
			}
			if cuts == 0 {
				t.Fatal("no page was cut; the case needs pages past the budget")
			}
			assertEntries3004(t, rows)
		})
	}
}

func TestIssue3004_PaginateWalksByAFieldOfTheBody(t *testing.T) {
	c := connect(t)
	up, conn := connect3004(t, c, false)
	for _, tc := range []struct {
		name, path, param string
		body              map[string]any
	}{
		{"a top-level offset", "/search", "offset", map[string]any{"offset": 0, "limit": 100}},
		{"an offset sent as text", "/search", "offset", map[string]any{"offset": "0", "limit": 100}},
		{"a nested offset", "/nested", "page.offset", map[string]any{"page": map[string]any{"offset": 0, "limit": 100}}},
	} {
		for form, body := range bodies3004(t, tc.body) {
			t.Run(tc.name+"/"+form, func(t *testing.T) {
				before := len(up.received())
				out := c.call("api_export", map[string]any{
					"connection": conn, "method": "POST", "path": tc.path, "body": body, "name": "acc-3004.json", "async": false,
					"paginate": map[string]any{"items": "rows", "page_param": tc.param, "page_step": 100, "in": "body"},
					"purpose":  purpose3004,
				})
				id := asString(out["asset_id"])
				if id == "" {
					t.Fatalf("no asset: %v", out)
				}
				deleteAfter1875(t, c, id)
				if out["stopped_by"] != "end" || issue1915Int(out["items_merged"]) != total3004 {
					t.Errorf("stopped_by %v after %v items; want the end after %d", out["stopped_by"], out["items_merged"], total3004)
				}
				var rows []map[string]any
				if err := json.Unmarshal([]byte(assetContent2127(t, c, id)), &rows); err != nil {
					t.Fatal(err)
				}
				assertEntries3004(t, rows)
				sent := up.received()[before:]
				first, last := sent[0], sent[len(sent)-1]
				if tc.path == "/nested" {
					first, _ = first["page"].(map[string]any)
					last, _ = last["page"].(map[string]any)
				}
				if fmt.Sprintf("%T", first["offset"]) != fmt.Sprintf("%T", last["offset"]) || issue1915Int(last["limit"]) != 100 {
					t.Errorf("the first page's paging was %v and the last's %v; want the offset in one form and the rest unchanged", first, last)
				}
			})
		}
	}
}

// The REST route a pipeline calls takes the same block, and merges inline.
func TestIssue3004_TheRESTRouteWalksTheSameWay(t *testing.T) {
	c := connect(t)
	_, conn := connect3004(t, c, false)
	for form, body := range bodies3004(t, map[string]any{"offset": 0, "limit": 100}) {
		status, out := c.rest(http.MethodPost, "/api/v1/gateway/"+conn+"/invoke", jsonBody(t, map[string]any{
			"method": "POST", "path": "/search", "body": body,
			"paginate": map[string]any{"items": "rows", "page_param": "offset", "page_step": 100, "in": "body"},
		}))
		if status != http.StatusOK || out["stopped_by"] != "end" {
			t.Fatalf("%s: HTTP %d, stopped_by %v", form, status, out["stopped_by"])
		}
		assertEntries3004(t, listOf(out, "body"))
	}
}

func TestIssue3004_AWalkThatCannotPageIsRefusedBeforeAnythingIsSent(t *testing.T) {
	c := connect(t)
	up, conn := connect3004(t, c, false)
	for _, tc := range []struct {
		name, method string
		body         any
		in, want     string
	}{
		{"a GET", "GET", map[string]any{"offset": 0}, "body", "a GET request sends no body"},
		{"no body", "POST", nil, "body", "body must be a JSON object"},
		{"a body that is text", "POST", "offset=0", "body", "body must be a JSON object"},
		{"no starting value", "POST", map[string]any{"limit": 100}, "body", "body does not carry it"},
		{"another place", "POST", map[string]any{"offset": 0}, "header", "in"},
	} {
		args := map[string]any{
			"connection": conn, "method": tc.method, "path": "/search", "purpose": purpose3004,
			"paginate": map[string]any{"items": "rows", "page_param": "offset", "page_step": 100, "in": tc.in},
		}
		if tc.body != nil {
			args["body"] = tc.body
		}
		res, text, err := c.callRaw("api_invoke_endpoint", args)
		if err != nil || !res.IsError || !strings.Contains(text, tc.want) {
			t.Errorf("%s: %v %s; want a refusal saying %q", tc.name, err, text, tc.want)
		}
	}
	if got := up.received(); len(got) != 0 {
		t.Errorf("the upstream received %d requests; want none", len(got))
	}
}

// A persona that may not call the operation cannot reach it by walking.
func TestIssue3004_TheRoutePolicyStillHolds(t *testing.T) {
	admin := connect(t)
	up, conn := connect3004(t, admin, false)
	_, caller, _ := tempPersona(t, admin, "acc-3004-routes", []any{map[string]any{"connection": conn, "paths": []string{"/nested"}}})
	walk := func(path, param string, body map[string]any) (bool, string) {
		res, text, err := caller.callRaw("api_invoke_endpoint", map[string]any{
			"connection": conn, "method": "POST", "path": path, "body": body, "purpose": purpose3004,
			"paginate": map[string]any{"items": "rows", "page_param": param, "page_step": 10, "in": "body", "max_pages": 2},
		})
		if err != nil {
			t.Fatal(err)
		}
		return !res.IsError, text
	}
	if ok, text := walk("/search", "offset", map[string]any{"offset": 0, "limit": 10}); ok {
		t.Errorf("a walk of a path outside the persona's routes answered: %s", text)
	}
	if got := up.received(); len(got) != 0 {
		t.Errorf("the upstream received %d requests; want none", len(got))
	}
	if ok, text := walk("/nested", "page.offset", map[string]any{"page": map[string]any{"offset": 0, "limit": 10}}); !ok {
		t.Errorf("a walk of a path the persona may call was refused: %s", text)
	}
}

// The body handed back to read on with holds a stored secret's placeholder,
// never its value, in either form the body was sent in.
func TestIssue3004_AFilledSecretIsNeverInTheNextBody(t *testing.T) {
	c := connect(t)
	up, conn := connect3004(t, c, true)
	name, value := secret2051(t, c, nil, conn)
	placeholder := "{{secret:" + name + "}}"
	for form, body := range bodies3004(t, map[string]any{"token": placeholder, "offset": 0, "limit": 100}) {
		out := issue1915Invoke(t, c, map[string]any{"connection": conn, "method": "POST", "path": "/search", "body": body})
		next, _ := out["next_arguments"].(map[string]any)
		sent, _ := next["body"].(map[string]any)
		if sent["token"] != placeholder {
			t.Errorf("%s: next_arguments.body = %v; want the placeholder", form, next["body"])
		}
		assertHoldsNoSecret3004(t, form, out, value)
	}
	for _, body := range up.received() {
		if body["token"] != value {
			t.Errorf("the upstream received %v; want the value filled in", body["token"])
		}
	}
}

// assertHoldsNoSecret3004 searches a result for a secret's value as written
// and as each encoding it could be carried in.
func assertHoldsNoSecret3004(t *testing.T, where string, out any, value string) {
	t.Helper()
	text := asJSONString(t, out)
	for _, form := range issue2820Encodings(value) {
		if strings.Contains(text, form) {
			t.Errorf("%s: the result holds the secret's value as %q", where, form)
		}
	}
}
