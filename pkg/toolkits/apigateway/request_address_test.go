package apigateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const addressSpec = `openapi: 3.0.0
info: {title: logistics, version: "1"}
paths:
  /v2/shipments/{ref}/events:
    get:
      operationId: listShipmentEvents
      parameters:
        - {name: ref, in: path, required: true, schema: {type: string}}
        - {name: limit, in: query, schema: {type: integer}}
        - {name: offset, in: query, schema: {type: integer}}
      responses: {"200": {description: ok}}
  /v2/jobs/{id}:cancel:
    post:
      operationId: cancelJob
      parameters:
        - {name: id, in: path, required: true, schema: {type: string}}
      responses: {"200": {description: ok}}
  /v2/points/{lat},{lon}:
    get:
      operationId: point
      parameters:
        - {name: lat, in: path, required: true, schema: {type: string}}
        - {name: lon, in: path, required: true, schema: {type: string}}
      responses: {"200": {description: ok}}
`

// pathPolicy records the path it is asked about on each call and refuses one.
type pathPolicy struct {
	deny  string
	asked []string
}

func (p *pathPolicy) Allow(_ context.Context, _, _, path, _ string) (allowed bool, reason string) {
	p.asked = append(p.asked, path)
	return path != p.deny, "denied"
}

// addressToolkit is a gateway on an upstream that records what it is asked
// for, with addressSpec as the catalog of its connection "crm".
func addressToolkit(t *testing.T, deps *ExportDeps) (*Toolkit, *echoUpstream) {
	t.Helper()
	up := &echoUpstream{}
	srv := httptest.NewServer(http.HandlerFunc(up.serve))
	t.Cleanup(srv.Close)
	tk := New("primary")
	setupCatalogWithSpec(t, tk, "logistics", "default", addressSpec)
	if err := tk.AddConnection("crm", map[string]any{"base_url": srv.URL, "catalog_id": "logistics"}); err != nil {
		t.Fatal(err)
	}
	if deps != nil {
		tk.SetExportDeps(*deps)
	}
	return tk, up
}

// asked is the request target of the one request up received since the last
// call of it, and "" when none came.
func asked(t *testing.T, up *echoUpstream) string {
	t.Helper()
	up.mu.Lock()
	defer up.mu.Unlock()
	seen := up.seen
	up.seen = nil
	if len(seen) == 0 {
		return ""
	}
	if len(seen) > 1 {
		t.Fatalf("the upstream was asked %d times: %q", len(seen), seen)
	}
	target, _, _ := strings.Cut(seen[0], " ")
	return target
}

// TestInvoke_PathParametersArePercentEncoded is #3727: every character of a
// path parameter that is not unreserved reaches the upstream escaped, and the
// template's own characters as they are.
func TestInvoke_PathParametersArePercentEncoded(t *testing.T) {
	tk, up := addressToolkit(t, nil)
	const every = `warehouse-7:a=b&c+d$e,f;g h/i?j#k%l@m!n'o(p)q*r[s]é..`
	for _, tc := range []struct {
		operation string
		params    map[string]string
		want      string
	}{
		{"listShipmentEvents", map[string]string{"ref": every}, "/v2/shipments/warehouse-7%3Aa%3Db%26c%2Bd%24e%2Cf%3Bg%20h%2Fi%3Fj%23k%25l%40m%21n%27o%28p%29q%2Ar%5Bs%5D%C3%A9../events"},
		{"listShipmentEvents", map[string]string{"ref": "ana@example.com"}, "/v2/shipments/ana%40example.com/events"},
		{"listShipmentEvents", map[string]string{"ref": "a%3Ab"}, "/v2/shipments/a%253Ab/events"},
		{"listShipmentEvents", map[string]string{"ref": "plain-1.2_3~4"}, "/v2/shipments/plain-1.2_3~4/events"},
		{"cancelJob", map[string]string{"id": "job:7"}, "/v2/jobs/job%3A7:cancel"},
		{"point", map[string]string{"lat": "34.1", "lon": "-118.2,x"}, "/v2/points/34.1,-118.2%2Cx"},
	} {
		out, refusal := invokeOut(t.Context(), t, tk, InvokeInput{Connection: "crm", OperationID: tc.operation, PathParams: tc.params})
		got := asked(t, up)
		if refusal != "" || got != tc.want {
			t.Errorf("%s %v asked for %q (%s); want %q", tc.operation, tc.params, got, refusal, tc.want)
		}
		if out.ResolvedPath != tc.want {
			t.Errorf("resolved_path = %q; want the path that was sent", out.ResolvedPath)
		}
	}
	decoded, err := url.PathUnescape("warehouse-7%3Aa%3Db%26c%2Bd%24e%2Cf%3Bg%20h%2Fi%3Fj%23k%25l%40m%21n%27o%28p%29q%2Ar%5Bs%5D%C3%A9..")
	if err != nil || decoded != every {
		t.Errorf("the upstream reads the value as %q, %v", decoded, err)
	}
}

// TestInvoke_AQueryInPathIsSentAsWritten is #3728.
func TestInvoke_AQueryInPathIsSentAsWritten(t *testing.T) {
	tk, up := addressToolkit(t, nil)
	for _, tc := range []struct {
		path  string
		query map[string]any
		want  string
	}{
		{"/v1/orders?limit=5", nil, "/v1/orders?limit=5"},
		{"/v1/orders?fields=(id,lines:(sku,qty))", nil, "/v1/orders?fields=(id,lines:(sku,qty))"},
		{"/v1/orders?fields=(id,lines:(sku,qty))", map[string]any{"page": 2}, "/v1/orders?fields=(id,lines:(sku,qty))&page=2"},
		{"/v1/orders?a=1&a=2&b", nil, "/v1/orders?a=1&a=2&b"},
		{"/v1/orders?q=a%20b+c%2Fd", nil, "/v1/orders?q=a%20b+c%2Fd"},
		{"/v1/orders?filter[status]=open&next=/v1/x?y=1", nil, "/v1/orders?filter[status]=open&next=/v1/x?y=1"},
		{"/v1/orders?", map[string]any{"q": "a b&c"}, "/v1/orders?q=a+b%26c"},
		{"/v1/orders?limit=5", map[string]any{"limit": nil, "page": 2}, "/v1/orders?limit=5&page=2"},
		{"/v1/files/a%2Fb c?v=1", nil, "/v1/files/a%2Fb%20c?v=1"},
		{"/v1/files/a%3Fb", nil, "/v1/files/a%3Fb"},
	} {
		_, refusal := invokeOut(t.Context(), t, tk, InvokeInput{Connection: "crm", Method: "GET", Path: tc.path, Query: tc.query})
		if got := asked(t, up); refusal != "" || got != tc.want {
			t.Errorf("%s with %v asked for %q (%s); want %q", tc.path, tc.query, got, refusal, tc.want)
		}
	}
	// A whole URL as the path is read the same way.
	base := tk.connections["crm"].cfg.BaseURL
	if _, refusal := invokeOut(t.Context(), t, tk, InvokeInput{Connection: "crm", Method: "GET", Path: base + "/v1/orders?fields=(id)&x=a%2Fb"}); refusal != "" {
		t.Errorf("a whole URL with a query is refused: %s", refusal)
	}
	if got := asked(t, up); got != "/v1/orders?fields=(id)&x=a%2Fb" {
		t.Errorf("a whole URL with a query asked for %q", got)
	}
}

func TestInvoke_AQueryInPathThatIsRefused(t *testing.T) {
	tk, up := addressToolkit(t, nil)
	for _, tc := range []struct {
		path  string
		query map[string]any
		want  []string
	}{
		{"/v1/orders?fields=(id,lines:(sku,qty))", map[string]any{"fields": "id"}, []string{`"fields"`, "query_params"}},
		{"/v1/orders?page%5Bsize%5D=5", map[string]any{"page[size]": 6}, []string{`"page[size]"`}},
		{"/v1/orders?q=a b|c", nil, []string{`" "`, `"|"`, "query_params"}},
		{"/v1/orders?q=a#top", nil, []string{`"#"`}},
		{"/v1/orders?q=\"é\"", nil, []string{`"\""`, `"\u00e9"`}},
		{"/v1/orders?q=5%", nil, []string{`"%"`}},
		{"/v1/orders?q=a\r\nHost: b", nil, []string{`"\r"`, `"\n"`}},
		{"/v1/../admin?x=1", nil, []string{`".."`}},
		{"//other.example.com/x?y=1", nil, []string{"path"}},
	} {
		_, answer := invokeOut(t.Context(), t, tk, InvokeInput{Connection: "crm", Method: "GET", Path: tc.path, Query: tc.query})
		var refusal struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal([]byte(answer), &refusal)
		for _, want := range tc.want {
			if !strings.Contains(refusal.Error, want) {
				t.Errorf("%q with %v is answered %q; want %s in it", tc.path, tc.query, answer, want)
			}
		}
		if got := asked(t, up); got != "" {
			t.Errorf("%q asked the upstream for %q", tc.path, got)
		}
	}
}

// TestInvokeRaw_AndExportSendTheSameAddress: the REST route that streams, and
// api_export, send what api_invoke_endpoint sends.
func TestInvokeRaw_AndExportSendTheSameAddress(t *testing.T) {
	s3 := &fakeExportS3Client{}
	store := &fakeExportAssetStore{}
	deps := defaultExportDeps(store, &fakeExportVersionStore{}, s3)
	tk, up := addressToolkit(t, &deps)
	calls := []struct {
		in   InvokeInput
		want string
	}{
		{InvokeInput{Connection: "crm", OperationID: "cancelJob", PathParams: map[string]string{"id": "a:b/c"}}, "/v2/jobs/a%3Ab%2Fc:cancel"},
		{InvokeInput{Connection: "crm", Method: "GET", Path: "/v1/orders?fields=(id,l:(sku))", Query: map[string]any{"page": 2}}, "/v1/orders?fields=(id,l:(sku))&page=2"},
	}
	for _, c := range calls {
		ctx := WithRawPassthrough(t.Context(), &RawPassthrough{Sink: newCaptureSink(), MaxBytes: 1 << 20})
		res, _, err := tk.handleInvoke(ctx, nil, c.in)
		if err != nil || (res != nil && res.IsError) {
			t.Fatalf("raw: %v %+v", err, res)
		}
		if got := asked(t, up); got != c.want {
			t.Errorf("raw asked for %q; want %q", got, c.want)
		}
		res, _, err = tk.handleExport(t.Context(), &mcp.CallToolRequest{}, exportInput{
			Connection: "crm", Method: c.in.Method, Path: c.in.Path, OperationID: c.in.OperationID, PathParams: c.in.PathParams,
			Query: c.in.Query, Name: "orders",
		})
		if err != nil || res.IsError {
			t.Fatalf("export: %v %+v", err, res)
		}
		if got := asked(t, up); got != c.want {
			t.Errorf("export asked for %q; want %q", got, c.want)
		}
	}
	tk.SetRoutePolicy(&pathPolicy{deny: "/v1/orders?limit=5"})
	res, _, _ := tk.handleExport(t.Context(), &mcp.CallToolRequest{}, exportInput{Connection: "crm", Method: "GET", Path: "/v1/orders?limit=5", Name: "orders"})
	if got := asked(t, up); !res.IsError || got != "" {
		t.Errorf("an export a rule denies asked for %q", got)
	}
}

// TestSecretsInTheQueryOfPath: a placeholder in the query of path is filled as
// one in query_params is, and its value comes back redacted.
func TestSecretsInTheQueryOfPath(t *testing.T) {
	tk, up := secretsToolkit(t, fakeSecrets{})
	for _, path := range []string{"/v1/orders?key={{secret:portal_password}}&f=(id)", "/v1/orders?key=%7B%7Bsecret%3Aportal_password%7D%7D&f=(id)"} {
		out, refusal := invokeOut(t.Context(), t, tk, InvokeInput{Connection: "grid", Method: "GET", Path: path})
		if refusal != "" {
			t.Fatalf("%s is refused: %s", path, refusal)
		}
		if got := asked(t, up); got != "/v1/orders?key=s3cr%22et%2Fpw&f=(id)" {
			t.Errorf("%s asked for %q", path, got)
		}
		answer, _ := json.Marshal(out)
		if strings.Contains(string(answer), "s3cr") || !strings.Contains(string(answer), "[REDACTED:portal_password]") {
			t.Errorf("the answer holds the value: %s", answer)
		}
	}
	_, refusal := invokeOut(t.Context(), t, tk, InvokeInput{Connection: "other", Method: "GET", Path: "/v1/orders?key={{secret:portal_password}}"})
	if got := asked(t, up); got != "" || !strings.Contains(refusal, "nothing was sent") {
		t.Errorf("a secret this connection may not use was answered %q and asked for %q", refusal, got)
	}
}

// TestInvokeWalk_AParameterInPathMoves is #3728 with paginate: the page
// parameter stands in path, and each page moves it there.
func TestInvokeWalk_AParameterInPathMoves(t *testing.T) {
	var targets []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targets = append(targets, r.URL.RequestURI())
		w.Header().Set("Content-Type", "application/json")
		body := `{"data":[]}`
		if r.URL.Query().Get("page") != "4" {
			body = `{"data":[{"id":` + r.URL.Query().Get("page") + `}]}`
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	tk := New("primary")
	if err := tk.AddConnection("crm", map[string]any{"base_url": srv.URL}); err != nil {
		t.Fatal(err)
	}
	policy := &pathPolicy{}
	tk.SetRoutePolicy(policy)
	out, refusal := invokeOut(t.Context(), t, tk, InvokeInput{
		Connection: "crm", Method: "GET", Path: "/v1/orders?page=2&fields=(id,l:(sku))", Query: map[string]any{"limit": 1},
		Paginate: &PaginateInput{Items: "data", PageParam: "page"},
	})
	if refusal != "" {
		t.Fatal(refusal)
	}
	want := []string{"/v1/orders?page=2&fields=(id,l:(sku))&limit=1", "/v1/orders?page=3&fields=(id,l:(sku))&limit=1", "/v1/orders?page=4&fields=(id,l:(sku))&limit=1"}
	if strings.Join(targets, "\n") != strings.Join(want, "\n") || out.WalkStats == nil || out.ItemsMerged != 2 {
		t.Errorf("asked for %q, %+v; want %q", targets, out.WalkStats, want)
	}
	judged := []string{"/v1/orders?page=2&fields=(id,l:(sku))", "/v1/orders?page=2&fields=(id,l:(sku))", "/v1/orders?page=3&fields=(id,l:(sku))", "/v1/orders?page=4&fields=(id,l:(sku))"}
	if strings.Join(policy.asked, "\n") != strings.Join(judged, "\n") {
		t.Errorf("the route policy was asked about %q; want %q", policy.asked, judged)
	}
}

// TestFitResult_ACallHandedBackKeepsItsQueryInPath: the call that reads on and
// the export call are the caller's own, the parameter that moves changed where
// it stands.
func TestFitResult_ACallHandedBackKeepsItsQueryInPath(t *testing.T) {
	items := make([]any, 200)
	for i := range items {
		items[i] = map[string]any{"id": i, "note": strings.Repeat("x", 40)}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(items)
	}))
	t.Cleanup(srv.Close)
	deps := defaultExportDeps(&fakeExportAssetStore{}, &fakeExportVersionStore{}, &fakeExportS3Client{})
	tk := New("primary")
	setupCatalogWithSpec(t, tk, "logistics", "default", addressSpec)
	if err := tk.AddConnection("crm", map[string]any{"base_url": srv.URL, "catalog_id": "logistics"}); err != nil {
		t.Fatal(err)
	}
	tk.SetExportDeps(deps)
	in := InvokeInput{Connection: "crm", Method: "GET", Path: "/v2/shipments/wh:7/events?offset=10&f=(id)&limit=200", Query: map[string]any{"x": "y"}}
	res, payload, err := tk.handleInvoke(t.Context(), nil, in)
	if err != nil || res.IsError {
		t.Fatal(err, res)
	}
	res.StructuredContent = payload
	args, _ := json.Marshal(in)
	if !tk.FitResult(ToolInvokeEndpoint, args, res, 4000) {
		t.Fatal("the result was not fitted")
	}
	var out InvokeOutput
	text, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(text, &out); err != nil {
		t.Fatal(err)
	}
	if out.ExportArguments == nil || out.ExportArguments.Path != in.Path || len(out.ExportArguments.Query) != 1 {
		t.Errorf("the export call is %+v; want the caller's path and query_params", out.ExportArguments)
	}
	if out.NextArguments == nil || !strings.HasPrefix(out.NextArguments.Path, "/v2/shipments/wh:7/events?offset=") ||
		strings.Contains(out.NextArguments.Path, "offset=10&") || !strings.Contains(out.NextArguments.Path, "&f=(id)&limit=") ||
		len(out.NextArguments.Query) != 1 || out.NextArguments.Query["x"] != "y" {
		t.Errorf("the call that reads on is %+v", out.NextArguments)
	}
}
