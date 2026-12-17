package apigateway

import (
	"context"
	"crypto/tls"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

const hostsToken = "tok-3130-secret"

func hostsConfig(extra map[string]any) map[string]any {
	cfg := map[string]any{
		"base_url":         "https://invoices.example.com/v1",
		"auth_mode":        AuthModeBearer,
		"credential":       hostsToken,
		"additional_hosts": []any{"payouts.example.com", "Disputes.Example.com"},
	}
	maps.Copy(cfg, extra)
	return cfg
}

func TestParseConfig_AdditionalHosts(t *testing.T) {
	c, err := ParseConfig(hostsConfig(nil))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(c.AdditionalHosts, ",") != "payouts.example.com,disputes.example.com" {
		t.Errorf("hosts = %v; want them lower case", c.AdditionalHosts)
	}
	if up := c.upstream(); up.Hosts.BaseHost() != "invoices.example.com" || len(up.Hosts.Hosts) != 2 {
		t.Errorf("upstream = %+v", up.Hosts)
	}
	eleven := make([]any, 11)
	for i := range eleven {
		eleven[i] = string(rune('a'+i)) + ".example.com"
	}
	for name, tc := range map[string]struct {
		extra map[string]any
		want  string
	}{
		"scheme":       {map[string]any{"additional_hosts": []any{"https://payouts.example.com"}}, "without https://"},
		"path":         {map[string]any{"additional_hosts": []any{"payouts.example.com/v2"}}, "without https://"},
		"wildcard":     {map[string]any{"additional_hosts": []any{"*.example.com"}}, "wildcards are not allowed"},
		"port":         {map[string]any{"additional_hosts": []any{"payouts.example.com:8443"}}, "remove the port"},
		"userinfo":     {map[string]any{"additional_hosts": []any{"me@payouts.example.com"}}, "without a user name"},
		"not a name":   {map[string]any{"additional_hosts": []any{"pay_outs.example.com"}}, "is not a hostname"},
		"base again":   {map[string]any{"additional_hosts": []any{"invoices.example.com"}}, "base URL's host already"},
		"twice":        {map[string]any{"additional_hosts": []any{"a.example.com", "A.example.com"}}, "listed twice"},
		"private":      {map[string]any{"additional_hosts": []any{"10.0.0.7"}}, "private or internal address"},
		"internal":     {map[string]any{"additional_hosts": []any{"billing.internal"}}, "private or internal address"},
		"too many":     {map[string]any{"additional_hosts": eleven}, "at most 10"},
		"http base":    {map[string]any{"base_url": "http://invoices.example.com"}, "needs an https base_url"},
		"internal hdl": {map[string]any{"handler": HandlerInternal, "auth_mode": AuthModeNone, "credential": ""}, "handler=internal"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseConfig(hostsConfig(tc.extra))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v; want %q", err, tc.want)
			}
		})
	}
	// An internal base host may list internal hosts, and an IPv6 literal.
	if _, err := ParseConfig(hostsConfig(map[string]any{"base_url": "https://localhost:8443", "additional_hosts": []any{"127.0.0.1", "::1"}})); err != nil {
		t.Errorf("internal base: %v", err)
	}
}

// hostsUpstream is one TLS server standing in for every host of the vendor:
// the client dials it whatever the host, and it records the Host and the
// Authorization each request arrived with.
type hostsUpstream struct {
	mu   sync.Mutex
	seen []string
}

func (u *hostsUpstream) start(t *testing.T) (*httptest.Server, *http.Client) {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u.mu.Lock()
		u.seen = append(u.seen, r.Host+" "+r.URL.RequestURI()+" "+r.Header.Get("Authorization"))
		u.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"host": "` + r.Host + `"}`))
	}))
	t.Cleanup(srv.Close)
	addr := srv.Listener.Addr().String()
	client := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		},
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // a test server standing in for three hostnames
	}}
	return srv, client
}

func (u *hostsUpstream) requests() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]string(nil), u.seen...)
}

const hostsSpec = `
openapi: 3.0.3
info: {title: Payments, version: "1"}
paths:
  /payouts:
    get:
      operationId: listPayouts
      servers: [{url: "https://payouts.example.com/v1"}]
      responses: {"200": {description: ok}}
  /invoices:
    get:
      operationId: listInvoices
      responses: {"200": {description: ok}}
`

// One connection reaches the base host and both additional hosts with its one
// credential; an unlisted host, another scheme, port or user name sends
// nothing; route rules apply to the path on every host; an operation whose
// servers name a listed host is sent there (#3130).
func TestInvoke_AdditionalHosts(t *testing.T) {
	up := &hostsUpstream{}
	_, client := up.start(t)
	tk := New("primary")
	if err := tk.AddConnection("payments", hostsConfig(nil)); err != nil {
		t.Fatal(err)
	}
	c, _ := tk.lookup("payments")
	c.client = client
	c.specs = map[string]*specState{"main": mustParseSpec(t, hostsSpec)}
	tk.SetRoutePolicy(denyPolicy{method: "GET", path: "/blocked"})

	call := func(in InvokeInput) (InvokeOutput, string) {
		in.Connection = "payments"
		if in.OperationID == "" {
			in.Method = "GET"
		}
		res, payload, err := tk.handleInvoke(context.Background(), nil, in)
		if err != nil {
			t.Fatal(err)
		}
		out, _ := payload.(InvokeOutput)
		if res.IsError {
			return out, resultText(t, res)
		}
		return out, ""
	}
	for _, in := range []InvokeInput{
		{Path: "/invoices"},
		{Path: "https://payouts.example.com/v1/payouts"},
		{Path: "/disputes", Host: "disputes.example.com"},
		{OperationID: "listPayouts"},
	} {
		if out, refusal := call(in); refusal != "" || out.Status != 200 {
			t.Fatalf("%+v: status %d, %s", in, out.Status, refusal)
		}
	}
	want := []string{
		"invoices.example.com /v1/invoices Bearer " + hostsToken,
		"payouts.example.com /v1/payouts Bearer " + hostsToken,
		"disputes.example.com /v1/disputes Bearer " + hostsToken,
		"payouts.example.com /v1/payouts Bearer " + hostsToken,
	}
	if got := up.requests(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("requests:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if detail, err := tk.BrowseOperation(context.Background(), "payments", "listPayouts", ""); err != nil || detail.Host != "payouts.example.com" {
		t.Errorf("operation detail host = %+v, %v", detail, err)
	}
	if detail, err := tk.BrowseOperation(context.Background(), "payments", "listInvoices", ""); err != nil || detail.Host != "" {
		t.Errorf("a base-host operation names no host: %+v, %v", detail, err)
	}
	if out, _ := call(InvokeInput{OperationID: "listPayouts"}); out.ResolvedPath != "/payouts" {
		t.Errorf("resolved_path = %q; want the path on the host", out.ResolvedPath)
	}

	for _, tc := range []struct {
		in   InvokeInput
		want string
	}{
		{InvokeInput{Path: "https://evil.example.net/v1/x"}, "allowed hosts: invoices.example.com, payouts.example.com, disputes.example.com"},
		{InvokeInput{Path: "http://payouts.example.com/v1/x"}, "must use https://"},
		{InvokeInput{Path: "https://payouts.example.com:8443/v1/x"}, "must use port 443"},
		{InvokeInput{Path: "https://u:p@payouts.example.com/v1/x"}, "user name or password"},
		{InvokeInput{Path: "https://payouts.example.com/v1/blocked"}, "denied by test policy"},
		{InvokeInput{Path: "/blocked", Host: "disputes.example.com"}, "denied by test policy"},
	} {
		if _, refusal := call(tc.in); !strings.Contains(refusal, tc.want) {
			t.Errorf("%+v: refusal %q; want %q", tc.in, refusal, tc.want)
		}
	}
	if n := len(up.requests()); n != 5 {
		t.Errorf("%d requests reached the upstream; a refused call sends none", n)
	}
	for _, r := range up.requests() {
		if strings.HasPrefix(r, "evil.") {
			t.Errorf("the credential went to %s", r)
		}
	}
}

// A redirect from an additional host is not followed, so a listed host
// cannot send the credential on to another.
func TestInvoke_AdditionalHostRedirectNotFollowed(t *testing.T) {
	cfg, err := ParseConfig(hostsConfig(nil))
	if err != nil {
		t.Fatal(err)
	}
	client := newHTTPClient(cfg)
	if client.CheckRedirect == nil {
		t.Fatal("the connection's client must refuse redirects")
	}
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://evil.example.net/steal", http.NoBody)
	if err := client.CheckRedirect(req, []*http.Request{req}); err == nil {
		t.Error("a redirect was allowed")
	}
}
