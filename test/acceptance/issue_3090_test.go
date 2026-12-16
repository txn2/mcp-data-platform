//go:build integration

package acceptance

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Acceptance for #3090: when a field a select names is missing from every
// object it was read from, the answer carries select_note naming the field and
// the closest key the response has. It is a note, not an error: the selection
// comes back as it is. The note names keys and never values.
//
// The upstream is a server the test starts on this machine, with an OpenAPI
// catalog, as #3014's criteria do: its orders body is the ticket's example.
// The platform is the real one, called through api_invoke_endpoint, api_export
// and the gateway's REST route.
//
// In the portal, the API reference's Try it calls the gateway's REST route
// (POST /api/v1/gateway/{connection}/invoke), so the note a person sees there
// is the route's select_note, which a criterion here reads. graphql_query takes
// no select, so it has no note; a criterion holds its schema to that.
//
// Wire forms: select is a string, the one form its schema admits. paginate is
// an object. The REST route's body is a JSON object.

const (
	purpose3090 = "Acceptance #3090: say when a select names a field the response does not have."
	// value3090 is in every order, and in no note.
	value3090 = "hunter2-order-secret"
	note3090  = "created_at is not in the response; did you mean createdAt?"
)

const spec3090 = `
openapi: 3.0.3
info: {title: Orders, version: "1"}
paths:
  /orders:
    get:
      operationId: listOrders
      summary: List orders
      parameters:
        - {name: page, in: query, schema: {type: integer, default: 0}}
      responses: {"200": {description: ok}}
  /sparse:
    get:
      operationId: listSparse
      summary: Orders where a note is set on some
      responses: {"200": {description: ok}}
  /nulls:
    get:
      operationId: listNulls
      summary: Orders whose note is null on every one
      responses: {"200": {description: ok}}
`

func orders3090(w http.ResponseWriter, r *http.Request) {
	answer := func(v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	switch r.URL.Path {
	case "/orders":
		items := []any{
			map[string]any{"createdAt": "2026-11-02", "orderTotal": 41.5, "secret": value3090},
			map[string]any{"createdAt": "2026-11-03", "orderTotal": 12, "secret": value3090},
		}
		// Page 0 holds two orders, page 1 one, and every later page none,
		// which ends a walk.
		switch r.URL.Query().Get("page") {
		case "", "0":
		case "1":
			items = items[:1]
		default:
			items = []any{}
		}
		answer(map[string]any{"items": items})
	case "/sparse":
		answer(map[string]any{"items": []any{
			map[string]any{"id": 1, "note": "first"}, map[string]any{"id": 2},
		}})
	case "/nulls":
		answer(map[string]any{"items": []any{
			map[string]any{"id": 1, "note": nil}, map[string]any{"id": 2, "note": nil},
		}})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// connect3090 starts the upstream and registers a cataloged connection over
// it.
func connect3090(t *testing.T, c *client) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(orders3090))
	t.Cleanup(srv.Close)
	conn := "acc-3090-" + unique1579()
	catalog := "/api/v1/admin/api-catalogs"
	if status := c.restJSON(http.MethodPost, catalog, map[string]any{"id": conn, "name": conn, "display_name": "Acceptance 3090", "description": "An orders API."}); !succeeded(status) {
		t.Fatalf("create catalog: HTTP %d", status)
	}
	t.Cleanup(func() { c.rest(http.MethodDelete, catalog+"/"+conn, http.NoBody) })
	if status := c.restJSON(http.MethodPut, catalog+"/"+conn+"/specs/orders", map[string]any{"source_kind": "inline", "content": spec3090}); !succeeded(status) {
		t.Fatalf("add spec: HTTP %d", status)
	}
	cfg := fixtureConnectionConfig(conn, conn)
	cfg["base_url"] = srv.URL
	route := "/api/v1/admin/connection-instances/api/" + conn
	if status := c.restJSON(http.MethodPut, route, map[string]any{"config": cfg, "description": "Acceptance #3090"}); !succeeded(status) {
		t.Fatalf("register connection: HTTP %d", status)
	}
	t.Cleanup(func() { c.rest(http.MethodDelete, route, http.NoBody) })
	return conn
}

func get3090(conn, path, expr string) map[string]any {
	return map[string]any{"connection": conn, "method": "GET", "path": path, "select": expr, "purpose": purpose3090}
}

// invoke3090 calls api_invoke_endpoint and answers its result.
func invoke3090(t *testing.T, c *client, args map[string]any) map[string]any {
	t.Helper()
	res, text, err := c.callRaw("api_invoke_endpoint", args)
	if err != nil || res.IsError {
		t.Fatalf("api_invoke_endpoint: %v %s", err, text)
	}
	if strings.Contains(text, "select_note") && strings.Contains(noteOf3090(text), value3090) {
		t.Errorf("the note repeats a value of the response: %s", text)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("the result is not JSON: %v", err)
	}
	return out
}

// noteOf3090 is the select_note of a result's JSON text.
func noteOf3090(text string) string {
	var out struct {
		Note string `json:"select_note"`
	}
	_ = json.Unmarshal([]byte(text), &out)
	return out.Note
}

// TestIssue3090_AMisspelledFieldIsNamedWithTheKeyItHas: the ticket's body and
// select give every item, with created null, and a note naming created_at and
// suggesting createdAt. The note names no value of the response.
func TestIssue3090_AMisspelledFieldIsNamedWithTheKeyItHas(t *testing.T) {
	c := connect(t)
	conn := connect3090(t, c)
	out := invoke3090(t, c, get3090(conn, "/orders", "items[].{created: created_at, total: orderTotal}"))
	rows := listOf(out, "body")
	if len(rows) != 2 || rows[0]["created"] != nil || rows[0]["total"] != 41.5 || rows[1]["total"] != float64(12) {
		t.Errorf("body = %v; want both items as selected", out["body"])
	}
	if out["select_note"] != note3090 {
		t.Errorf("select_note = %v; want %q", out["select_note"], note3090)
	}
	if out["error"] != nil {
		t.Errorf("a note is not an error: %v", out["error"])
	}

	// Every name present: no note.
	if out := invoke3090(t, c, get3090(conn, "/orders", "items[].{created: createdAt, secret: secret}")); out["select_note"] != nil {
		t.Errorf("select_note = %v with every field present", out["select_note"])
	}

	// A walk notes what no page has.
	args := get3090(conn, "/orders", "items[].{created: created_at}")
	args["query_params"] = map[string]any{"page": 0}
	args["paginate"] = map[string]any{"items": "items", "page_param": "page", "page_step": 1}
	if out := invoke3090(t, c, args); out["select_note"] != note3090 {
		t.Errorf("a page walk's select_note = %v; want %q", out["select_note"], note3090)
	}
}

// TestIssue3090_AFieldTheResponseHasGetsNoNote: null in some items and present
// in others, and present everywhere as null, are both in the response.
func TestIssue3090_AFieldTheResponseHasGetsNoNote(t *testing.T) {
	c := connect(t)
	conn := connect3090(t, c)
	for _, path := range []string{"/sparse", "/nulls"} {
		out := invoke3090(t, c, get3090(conn, path, "items[].{id: id, note: note}"))
		if len(listOf(out, "body")) != 2 || out["select_note"] != nil {
			t.Errorf("%s: body %v, select_note %v; want both items and no note", path, out["body"], out["select_note"])
		}
	}
}

// TestIssue3090_AnExportCarriesTheNote: api_export of one response and of a
// page walk answers the same note, and writes the selection as it is.
func TestIssue3090_AnExportCarriesTheNote(t *testing.T) {
	c := connect(t)
	conn := connect3090(t, c)
	for name, more := range map[string]map[string]any{
		"one response": {},
		"a page walk": {
			"async": false, "query_params": map[string]any{"page": 0},
			"paginate": map[string]any{"items": "items", "page_param": "page", "page_step": 1},
		},
	} {
		t.Run(name, func(t *testing.T) {
			args := get3090(conn, "/orders", "items[].{created: created_at, total: orderTotal}")
			args["name"] = "acc-3090.json"
			for k, v := range more {
				args[k] = v
			}
			out := c.call("api_export", args)
			id := asString(out["asset_id"])
			if id == "" {
				t.Fatalf("no asset: %v", out)
			}
			deleteAfter1875(t, c, id)
			if out["select_note"] != note3090 {
				t.Errorf("select_note = %v; want %q", out["select_note"], note3090)
			}
			if strings.Contains(asJSON(out), value3090) {
				t.Errorf("the answer repeats a value of the response: %v", out)
			}
			var rows []map[string]any
			if err := json.Unmarshal([]byte(assetContent2127(t, c, id)), &rows); err != nil {
				t.Fatal(err)
			}
			if len(rows) < 2 || rows[0]["created"] != nil || rows[0]["total"] != 41.5 {
				t.Errorf("the asset holds %v; want the selection as it is", rows)
			}
		})
	}
}

// TestIssue3090_TheRESTRouteCarriesTheNote: the gateway route the API
// reference's Try it calls answers select_note, as the board shows.
func TestIssue3090_TheRESTRouteCarriesTheNote(t *testing.T) {
	c := connect(t)
	conn := connect3090(t, c)
	status, out := c.rest(http.MethodPost, "/api/v1/gateway/"+conn+"/invoke", jsonBody(t, map[string]any{
		"method": "GET", "path": "/orders", "select": "items[].{created: created_at, total: orderTotal}",
	}))
	if status != http.StatusOK || len(listOf(out, "body")) != 2 {
		t.Fatalf("HTTP %d: %v", status, out)
	}
	if out["select_note"] != note3090 {
		t.Errorf("select_note = %v; want %q", out["select_note"], note3090)
	}
	if strings.Contains(asString(out["select_note"]), value3090) {
		t.Errorf("the note repeats a value: %v", out["select_note"])
	}
	_, out = c.rest(http.MethodPost, "/api/v1/gateway/"+conn+"/invoke", jsonBody(t, map[string]any{
		"method": "GET", "path": "/nulls", "select": "items[].note",
	}))
	if _, ok := out["select_note"]; ok {
		t.Errorf("a field present as null everywhere was noted: %v", out["select_note"])
	}
}

// TestIssue3090_GraphQLQueryTakesNoSelect: the ticket's note on graphql_query
// applies when it takes select; its schema has none, so it carries no note.
func TestIssue3090_GraphQLQueryTakesNoSelect(t *testing.T) {
	c := connect(t)
	tools, err := c.session.ListTools(c.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if tool.Name != "graphql_query" {
			continue
		}
		raw, _ := json.Marshal(tool.InputSchema)
		var schema struct {
			Properties map[string]any `json:"properties"`
		}
		_ = json.Unmarshal(raw, &schema)
		if _, ok := schema.Properties["select"]; ok {
			t.Errorf("graphql_query takes select; its answer must carry the note too")
		}
		return
	}
	t.Fatal("graphql_query is not registered on the acceptance deployment")
}
