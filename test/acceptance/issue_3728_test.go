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

// #3728: a query written after the path of an API call never reached the
// upstream as one: its "?" was encoded, so the upstream was asked for a path
// that does not exist. It is sent now, as it is written.
//
// The threat model: a query that is really sent can carry what a rule was to
// keep out. The persona's route rules, the required prefix and the host are
// read on the path without the query, and the same split is what is sent; an
// allow rule is never satisfied by what stands in the query. A credential in
// it lands wherever one in query_params could: the audit log, the call record,
// a run's recording, an asset's provenance, a refusal, a log line. The
// platform hides it there by the rules it hides query_params by, and the last
// criterion searches the whole database, the logs and every response for it.
//
// The upstream is a server the test starts on this machine, which records the
// request target of each call as it arrived.
//
// Wire forms: method and path are strings and query_params is an object, the
// one form each schema admits; paginate is an object. The REST body is one
// JSON object. A script's platform.call sends the same arguments from
// Starlark. No criterion sends a body, the one parameter that admits two.

const purpose3728 = "Acceptance #3728: call an API with a query written in the path."

const spec3728 = `
openapi: 3.0.3
info: {title: Logistics, version: "1"}
paths:
  /v1/orders:
    get:
      operationId: listOrders
      parameters: [{name: limit, in: query, schema: {type: integer}}, {name: fields, in: query, schema: {type: string}}]
      responses: {"200": {description: ok}}
  /v2/shipments/{ref}/events:
    get:
      operationId: listShipmentEvents
      parameters: [{name: ref, in: path, required: true, schema: {type: string}}]
      responses: {"200": {description: ok}}
  /v2/jobs/{id}:cancel:
    post:
      operationId: cancelJob
      parameters: [{name: id, in: path, required: true, schema: {type: string}}]
      responses: {"200": {description: ok}}
  /v2/points/{lat},{lon}:
    get:
      operationId: point
      parameters: [{name: lat, in: path, required: true, schema: {type: string}}, {name: lon, in: path, required: true, schema: {type: string}}]
      responses: {"200": {description: ok}}
`

// logistics3728 is an upstream with one connection to it, and what it was
// asked for.
type logistics3728 struct {
	t    *testing.T
	c    *client
	conn string
	mu   sync.Mutex
	seen []string
}

func (u *logistics3728) serve(w http.ResponseWriter, r *http.Request) {
	u.mu.Lock()
	u.seen = append(u.seen, r.URL.RequestURI())
	u.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	page := r.URL.Query().Get("page")
	if page == "3" {
		_, _ = w.Write([]byte(`{"data":[]}`))
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{map[string]any{"page": page}}, "path": r.URL.Path})
}

// asked returns the request targets that arrived since it was last called.
func (u *logistics3728) asked() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	out := u.seen
	u.seen = nil
	return out
}

// were fails unless the upstream was asked for exactly the targets want.
func (u *logistics3728) were(how string, want ...string) {
	u.t.Helper()
	if got := u.asked(); !slices.Equal(got, want) {
		u.t.Errorf("%s: the upstream was asked for %q; want %q", how, got, want)
	}
}

func newLogistics3728(t *testing.T) *logistics3728 {
	t.Helper()
	u := &logistics3728{t: t, c: connect(t), conn: "acc-3728-" + strings.ToLower(unique1579())}
	srv := httptest.NewServer(http.HandlerFunc(u.serve))
	t.Cleanup(srv.Close)
	catalog := "/api/v1/admin/api-catalogs"
	if status := u.c.restJSON(http.MethodPost, catalog, map[string]any{"id": u.conn, "name": u.conn, "display_name": "Acceptance 3728", "description": "A logistics API."}); !succeeded(status) {
		t.Fatalf("create catalog: HTTP %d", status)
	}
	t.Cleanup(func() { u.c.rest(http.MethodDelete, catalog+"/"+u.conn, http.NoBody) })
	if status := u.c.restJSON(http.MethodPut, catalog+"/"+u.conn+"/specs/logistics", map[string]any{"source_kind": "inline", "content": spec3728}); !succeeded(status) {
		t.Fatalf("add spec: HTTP %d", status)
	}
	cfg := fixtureConnectionConfig(u.conn, u.conn)
	cfg["base_url"] = srv.URL
	route := "/api/v1/admin/connection-instances/api/" + u.conn
	if status := u.c.restJSON(http.MethodPut, route, map[string]any{"config": cfg, "description": "Acceptance #3728"}); !succeeded(status) {
		t.Fatalf("register connection: HTTP %d", status)
	}
	t.Cleanup(func() { u.c.rest(http.MethodDelete, route, http.NoBody) })
	u.asked()
	return u
}

// args are the arguments of a call on the connection.
func (u *logistics3728) args(call map[string]any) map[string]any {
	out := map[string]any{"connection": u.conn, "purpose": purpose3728}
	for k, v := range call {
		out[k] = v
	}
	return out
}

// invoke calls api_invoke_endpoint as c and returns the refusal, "" for none.
func (u *logistics3728) invoke(c *client, call map[string]any) (refusal string) {
	u.t.Helper()
	res, text, err := c.callRaw("api_invoke_endpoint", u.args(call))
	if err != nil {
		u.t.Fatalf("api_invoke_endpoint %v: %v", call, err)
	}
	if res.IsError {
		return text
	}
	return ""
}

// everyWay3728 makes one call in every way the platform makes it, and holds
// each to the request target want.
func (u *logistics3728) everyWay3728(call map[string]any, want string) {
	u.t.Helper()
	if refusal := u.invoke(u.c, call); refusal != "" {
		u.t.Errorf("api_invoke_endpoint refused %v: %s", call, refusal)
	}
	u.were("api_invoke_endpoint", want)

	out := u.c.call("api_export", u.args(issue1915With(call, "name", "acc-3728-"+unique1579())))
	id, _ := out["asset_id"].(string)
	u.t.Cleanup(func() { _, _, _ = u.c.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": id}) })
	u.were("api_export", want)

	for _, route := range []string{"/invoke", "/invoke-raw"} {
		if _, byID := call["operation_id"]; byID {
			break // the REST routes take a method and a path
		}
		if status, out := u.c.rest(http.MethodPost, "/api/v1/gateway/"+u.conn+route, jsonBody(u.t, call)); status != http.StatusOK {
			u.t.Errorf("%s answered %d: %v", route, status, out)
		}
		u.were("REST "+route, want)
	}

	source := fmt.Sprintf(`def main():
    """Makes one call to the logistics API."""
    platform.call("api_invoke_endpoint", json.decode(%q))
`, asJSON(u.args(call)))
	if ran := u.c.call("manage_script", map[string]any{"command": "run_draft", "name": "acc-3728-" + unique1579(), "source": source, "allow_writes": true}); ran["status"] != "succeeded" {
		u.t.Errorf("the script's call failed: %v", ran)
	}
	u.were("platform.call", want)
}

// A query written in path reaches the upstream as it is written, by every way
// a call is made.
func TestIssue3728_AQueryInPathIsSentAsWritten(t *testing.T) {
	u := newLogistics3728(t)
	u.everyWay3728(map[string]any{"method": "GET", "path": "/v1/orders?limit=5"}, "/v1/orders?limit=5")
	u.everyWay3728(map[string]any{"method": "GET", "path": "/v1/orders?fields=(id,lines:(sku,qty))"}, "/v1/orders?fields=(id,lines:(sku,qty))")
	if refusal := u.invoke(u.c, map[string]any{"method": "GET", "path": "/v1/orders?q=a%20b%2Fc&tag=x&tag=y"}); refusal != "" {
		t.Error(refusal)
	}
	u.were("what is already encoded", "/v1/orders?q=a%20b%2Fc&tag=x&tag=y")
}

// query_params are added after a query in path; a name in both, and what a
// query cannot hold, are refused by name with nothing sent.
func TestIssue3728_QueryParamsAreAddedAndANameInBothIsRefused(t *testing.T) {
	u := newLogistics3728(t)
	const path = "/v1/orders?fields=(id,lines:(sku,qty))"
	u.everyWay3728(map[string]any{"method": "GET", "path": path, "query_params": map[string]any{"page": 2}}, path+"&page=2")

	for _, tc := range []struct {
		call map[string]any
		want string
	}{
		{map[string]any{"method": "GET", "path": path, "query_params": map[string]any{"fields": "id"}}, "fields"},
		{map[string]any{"method": "GET", "path": "/v1/orders?q=a|b"}, "|"},
		{map[string]any{"method": "GET", "path": "/v1/orders?q=a#top"}, "#"},
	} {
		if refusal := u.invoke(u.c, tc.call); !strings.Contains(refusal, tc.want) || !strings.Contains(refusal, "query_params") {
			t.Errorf("%v was answered %q; want a refusal naming %q", tc.call, refusal, tc.want)
		}
		res, text, err := u.c.callRaw("api_export", u.args(issue1915With(tc.call, "name", "acc-3728-refused")))
		if err != nil || !res.IsError || !strings.Contains(text, tc.want) {
			t.Errorf("api_export with %v was answered %q, %v", tc.call, text, err)
		}
		if status, out := u.c.rest(http.MethodPost, "/api/v1/gateway/"+u.conn+"/invoke", jsonBody(t, tc.call)); succeeded(status) {
			t.Errorf("REST invoke with %v was answered %d: %v", tc.call, status, out)
		}
		u.were("a refused call")
	}
}

// ruled3728 is a client whose persona may use the connection with these route
// rules.
func (u *logistics3728) ruled3728(o *org2882, label string, rules ...map[string]any) *client {
	u.t.Helper()
	for _, r := range rules {
		r["connection"] = u.conn
	}
	name, role := "acc3728-"+label+"-"+o.stamp, "dp_acc3728_"+strings.ReplaceAll(label, "-", "_")+"_"+o.stamp
	o.persona(name, map[string]any{
		"roles": []string{role}, "allow_tools": []string{"*"}, "allow_connections": []string{u.conn}, "api_routes": rules,
	})
	return o.holding(o.key("3728-"+label, role), name)
}

// A persona's route rules decide on the path without the query, and what
// stands in the query satisfies none of them.
func TestIssue3728_ARouteRuleIsReadOnThePathWithoutTheQuery(t *testing.T) {
	u := newLogistics3728(t)
	o := &org2882{t: t, admin: u.c, stamp: strings.ToLower(unique1579())}
	denied := u.ruled3728(o, "denied", map[string]any{}, map[string]any{"paths": []string{"/v1/orders"}, "action": "deny"})
	allowed := u.ruled3728(o, "allowed", map[string]any{"paths": []string{"/v1/orders", "/v1/*/public"}})
	get := func(path string) map[string]any { return map[string]any{"method": "GET", "path": path} }

	for _, path := range []string{"/v1/orders", "/v1/orders?limit=5", "/v1/orders?fields=(id,l:(sku))"} {
		if refusal := u.invoke(denied, get(path)); !strings.Contains(refusal, "not authorized") {
			t.Errorf("%s with the route denied was answered %q", path, refusal)
		}
		res, text, err := denied.callRaw("api_export", u.args(issue1915With(get(path), "name", "acc-3728-denied")))
		if err != nil || !res.IsError || !strings.Contains(text, "not authorized") {
			t.Errorf("api_export of %s with the route denied was answered %q, %v", path, text, err)
		}
		u.were("a denied route")
		if refusal := u.invoke(allowed, get(path)); refusal != "" {
			t.Errorf("%s with the route allowed is refused: %s", path, refusal)
		}
		u.were("an allowed route", path)
	}
	if refusal := u.invoke(allowed, get("/v1/secret?x=/public")); !strings.Contains(refusal, "not authorized") {
		t.Errorf("a route no rule allows was answered %q", refusal)
	}
	if refusal := u.invoke(denied, get("/v1/invoices?next=/v1/orders")); refusal != "" {
		t.Errorf("a route beside the denied one is refused: %s", refusal)
	}
	u.were("a route beside the denied one", "/v1/invoices?next=/v1/orders")
}

// A walk whose page parameter stands in path asks for the next page there.
func TestIssue3728_PaginateMovesAParameterThatStandsInPath(t *testing.T) {
	u := newLogistics3728(t)
	call := map[string]any{"method": "GET", "path": "/v1/orders?page=1&fields=(id,l:(sku))", "paginate": map[string]any{"items": "data", "page_param": "page"}}
	want := []string{"/v1/orders?page=1&fields=(id,l:(sku))", "/v1/orders?page=2&fields=(id,l:(sku))", "/v1/orders?page=3&fields=(id,l:(sku))"}
	out := u.c.call("api_invoke_endpoint", u.args(call))
	if issue1915Int(out["pages_fetched"]) != 3 || issue1915Int(out["items_merged"]) != 2 {
		t.Errorf("the walk fetched %v pages and %v items; want 3 and 2", out["pages_fetched"], out["items_merged"])
	}
	u.were("a walk with api_invoke_endpoint", want...)

	exported := u.c.call("api_export", u.args(issue1915With(issue1915With(call, "name", "acc-3728-"+unique1579()), "async", false)))
	id, _ := exported["asset_id"].(string)
	t.Cleanup(func() { _, _, _ = u.c.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": id}) })
	u.were("a walk with api_export", want...)
}

// A stored secret named in a query in path is filled in and hidden as one in
// query_params is.
func TestIssue3728_AStoredSecretInPathIsFilledAndHidden(t *testing.T) {
	u := newLogistics3728(t)
	name, value := secret2051(t, u.c, []string{}, u.conn)
	out := u.c.call("api_invoke_endpoint", u.args(map[string]any{"method": "GET", "path": "/v1/orders?f=(id)&key={{secret:" + name + "}}"}))
	if text := stringOf(out); strings.Contains(text, value) {
		t.Errorf("the answer holds the value: %s", text)
	}
	u.were("a stored secret", "/v1/orders?f=(id)&key="+strings.ReplaceAll(value, "!", "%21"))
}

// A credential a caller writes in the query of path is kept nowhere: not in
// the audit log, the call record, a recording, an asset's provenance, a
// refusal or a log line.
func TestIssue3728_ACredentialInPathIsKeptNowhere(t *testing.T) {
	u := newLogistics3728(t)
	k := newCanary2363(t)
	o := &org2882{t: t, admin: u.c, stamp: strings.ToLower(unique1579())}
	denied := u.ruled3728(o, "canary", map[string]any{"paths": []string{"/v1/invoices"}})

	for i, query := range []string{"api_key=%s", "api%%5Fkey=%s", "a=1;token=%s", "next=%%2Fx%%3Ftoken%%3D%s", "f=%%7B%%22password%%22%%3A%%22%s%%22%%7D"} {
		path := func(field string) string {
			return "/v1/orders?" + fmt.Sprintf(query, k.plant(fmt.Sprintf("path/%s/%d", field, i)))
		}
		if ok, text := k.call(u.c, "api_invoke_endpoint", u.args(map[string]any{"method": "GET", "path": path("invoke")})); !ok {
			t.Errorf("the call with %s is refused: %s", query, text)
		}
		ok, text := k.call(u.c, "api_export", u.args(map[string]any{"method": "GET", "path": path("export"), "name": "acc-3728-" + unique1579()}))
		if !ok {
			t.Errorf("the export with %s is refused: %s", query, text)
		}
		var asset map[string]any
		_ = json.Unmarshal([]byte(text), &asset)
		t.Cleanup(func() {
			_, _, _ = u.c.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": asset["asset_id"]})
		})
		k.call(denied, "api_invoke_endpoint", u.args(map[string]any{"method": "GET", "path": path("denied")}))
		k.call(u.c, "api_invoke_endpoint", u.args(map[string]any{"method": "GET", "path": path("refused") + "&q=a b"}))
		k.rest(u.c, http.MethodPost, "/api/v1/gateway/"+u.conn+"/invoke", map[string]any{"method": "GET", "path": path("rest")})
	}
	if got := u.asked(); len(got) < 15 {
		t.Fatalf("the upstream was asked for %d targets; the calls did not run: %q", len(got), got)
	}

	k.awaitWriters(u.c)
	k.searchDatabase()
	k.searchFiles()
	k.searchResponses()
}

// The tool's description of path says what is done with a query in it.
func TestIssue3728_TheDescriptionOfPathSaysAQueryIsSent(t *testing.T) {
	c := connect(t)
	for tool, properties := range properties3728(c, "api_invoke_endpoint", "api_export") {
		path, _ := properties["path"].(map[string]any)
		if said := fmt.Sprint(path["description"]); !strings.Contains(said, "sent as it is written") || !strings.Contains(said, "?") {
			t.Errorf("%s says of path: %s", tool, said)
		}
	}
}

// properties3728 are the parameters of the tools named, as tools/list gives
// them.
func properties3728(c *client, names ...string) map[string]map[string]any {
	c.t.Helper()
	out := map[string]map[string]any{}
	for _, tool := range c.tools() {
		if !slices.Contains(names, tool.Name) {
			continue
		}
		var schema struct {
			Properties map[string]any `json:"properties"`
		}
		if err := json.Unmarshal([]byte(asJSON(tool.InputSchema)), &schema); err != nil {
			c.t.Fatal(err)
		}
		out[tool.Name] = schema.Properties
	}
	if len(out) != len(names) {
		c.t.Fatalf("tools/list has %d of %v", len(out), names)
	}
	return out
}
