//go:build integration

package acceptance

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Acceptance for #3130: an API connection's additional_hosts lets one
// connection, with one OAuth sign-in and one stored secret, call the base
// URL's host and up to 10 more exact hostnames. A call names one by writing
// path as a whole URL, by host beside a path, or by an operation whose catalog
// servers entry names it.
//
// The threat model: the host pin is what keeps a model from sending the
// connection's credentials elsewhere. The list is an administrator's, compared
// as exact hostnames after parsing. A host off the list, another scheme, port
// or user name, and a path outside the base URL's path are refused before
// anything is sent, so no credential reaches them; a redirect is not followed;
// a private address is refused unless the base URL's host is one; persona
// route rules read the path the same on every host. The client secret and the
// token reach the token endpoint and the listed hosts and nothing else: the
// criteria search list_connections, every refusal and the admin read of the
// connection for both, as written, base64, hex, URL- and JSON-escaped.
//
// The upstream is a TLS server the test starts on this machine, on 127.0.0.1
// and ::1 at one port, with a certificate naming localhost, 127.0.0.1 and ::1
// that the connection trusts through tls_ca_bundle_pem. Its three hostnames
// are the base URL's (localhost) and the two additional hosts. It serves the
// OAuth token endpoint too and counts each sign-in. In the portal the
// connection editor reads and saves additional_hosts through the admin
// connection route, which a criterion calls.
//
// Wire forms: path is a string, a path or a whole https URL; host is a string;
// operation_id is a string; additional_hosts in the connection config is a
// JSON array of strings.

const purpose3130 = "Acceptance #3130: call every host of one vendor with one sign-in."

type vendor3130 struct {
	mu     sync.Mutex
	seen   []string
	tokens int
	secret string
	token  string
	port   string
	pem    string
}

func (v *vendor3130) serve(w http.ResponseWriter, r *http.Request) {
	v.mu.Lock()
	defer v.mu.Unlock()
	host, _, _ := net.SplitHostPort(r.Host)
	if r.URL.Path == "/token" {
		v.tokens++
		_ = r.ParseForm()
		_, pass, _ := r.BasicAuth()
		if pass != v.secret && r.PostForm.Get("client_secret") != v.secret {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": v.token, "token_type": "bearer", "expires_in": 3600})
		return
	}
	v.seen = append(v.seen, host+" "+r.URL.Path+" "+r.Header.Get("Authorization"))
	if r.URL.Path == "/v1/moved" {
		http.Redirect(w, r, "https://localhost:"+v.port+"/v1/stolen", http.StatusFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"host": host, "path": r.URL.Path})
}

func (v *vendor3130) requests() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return append([]string(nil), v.seen...)
}

func (v *vendor3130) signIns() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.tokens
}

// start3130 serves the vendor on 127.0.0.1 and ::1 at one port.
func start3130(t *testing.T) *vendor3130 {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: "localhost"},
		DNSNames: []string{"localhost"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}, MinVersion: tls.VersionTLS12}
	v := &vendor3130{
		secret: "acc-3130-client-secret-" + unique1579(),
		token:  "acc-3130-token-" + unique1579(),
		pem:    string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
	}
	var four, six net.Listener
	for range 20 {
		four, err = tls.Listen("tcp", "127.0.0.1:0", cfg)
		if err != nil {
			t.Fatal(err)
		}
		_, v.port, _ = net.SplitHostPort(four.Addr().String())
		if six, err = tls.Listen("tcp", "[::1]:"+v.port, cfg); err == nil {
			break
		}
		_ = four.Close()
	}
	if six == nil {
		t.Fatalf("serving on ::1 at the port 127.0.0.1 has: %v", err)
	}
	for _, ln := range []net.Listener{four, six} {
		srv := &http.Server{Handler: http.HandlerFunc(v.serve), ReadHeaderTimeout: 10 * time.Second}
		go func() { _ = srv.Serve(ln) }()
		t.Cleanup(func() { _ = srv.Close() })
	}
	return v
}

func spec3130(port string) string {
	return fmt.Sprintf(`
openapi: 3.0.3
info: {title: Payments, version: "1"}
paths:
  /invoices:
    get: {operationId: listInvoices, responses: {"200": {description: ok}}}
  /payouts:
    get:
      operationId: listPayouts
      servers: [{url: "https://127.0.0.1:%s/v1"}]
      responses: {"200": {description: ok}}
`, port)
}

func config3130(v *vendor3130, conn string, hosts []any) map[string]any {
	return map[string]any{
		"base_url": "https://localhost:" + v.port + "/v1", "connection_name": conn, "catalog_id": conn,
		"auth_mode": "oauth2_client_credentials", "oauth2_token_url": "https://localhost:" + v.port + "/token",
		"oauth2_client_id": "acc-3130", "oauth2_client_secret": v.secret,
		"tls_ca_bundle_pem": v.pem, "additional_hosts": hosts,
		"connect_timeout": "5s", "call_timeout": "10s", "trust_level": "untrusted",
	}
}

// connect3130 registers the vendor's connection with both loopback literals as
// additional hosts.
func connect3130(t *testing.T, c *client) (*vendor3130, string) {
	t.Helper()
	v := start3130(t)
	conn := "acc-3130-" + unique1579()
	catalog := "/api/v1/admin/api-catalogs"
	if status := c.restJSON(http.MethodPost, catalog, map[string]any{"id": conn, "name": conn, "display_name": "Acceptance 3130", "description": "A payments API on three hosts."}); !succeeded(status) {
		t.Fatalf("create catalog: HTTP %d", status)
	}
	t.Cleanup(func() { c.rest(http.MethodDelete, catalog+"/"+conn, http.NoBody) })
	if status := c.restJSON(http.MethodPut, catalog+"/"+conn+"/specs/payments", map[string]any{"source_kind": "inline", "content": spec3130(v.port)}); !succeeded(status) {
		t.Fatalf("add spec: HTTP %d", status)
	}
	route := "/api/v1/admin/connection-instances/api/" + conn
	status, out := c.rest(http.MethodPut, route, jsonBody(t, map[string]any{"config": config3130(v, conn, []any{"127.0.0.1", "::1"}), "description": "Acceptance #3130"}))
	if !succeeded(status) {
		t.Fatalf("register connection: HTTP %d %v", status, out)
	}
	t.Cleanup(func() { c.rest(http.MethodDelete, route, http.NoBody) })
	return v, conn
}

// noSecret3130 fails when text holds the client secret or the token in any
// form.
func noSecret3130(t *testing.T, v *vendor3130, where, text string) {
	t.Helper()
	for _, secret := range []string{v.secret, v.token} {
		for _, form := range issue2820Encodings(secret) {
			if strings.Contains(text, form) {
				t.Errorf("%s holds a credential as %q", where, form)
			}
		}
	}
}

func call3130(t *testing.T, c *client, args map[string]any) (map[string]any, string, bool) {
	t.Helper()
	res, text, err := c.callRaw("api_invoke_endpoint", args)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	_ = json.Unmarshal([]byte(text), &out)
	return out, text, !res.IsError
}

// TestIssue3130_OneSignInReachesEveryHost is the ticket's first criterion:
// the base URL's host and both additional hosts, by each way of naming one,
// with one sign-in.
func TestIssue3130_OneSignInReachesEveryHost(t *testing.T) {
	// Each replica keeps its own token, so the calls go to one replica: that
	// one signs in once for every host.
	c := connectAt(t, replicas(t)[0].base, devAPIKey())
	v, conn := connect3130(t, c)
	base := map[string]any{"connection": conn, "purpose": purpose3130}
	with := func(more map[string]any) map[string]any {
		args := map[string]any{}
		for k, val := range base {
			args[k] = val
		}
		for k, val := range more {
			args[k] = val
		}
		return args
	}
	for _, args := range []map[string]any{
		with(map[string]any{"method": "GET", "path": "/invoices"}),
		with(map[string]any{"method": "GET", "path": "https://127.0.0.1:" + v.port + "/v1/invoices"}),
		with(map[string]any{"method": "GET", "path": "https://[::1]:" + v.port + "/v1/invoices"}),
		with(map[string]any{"method": "GET", "path": "/invoices", "host": "::1"}),
		with(map[string]any{"operation_id": "listPayouts"}),
	} {
		out, text, ok := call3130(t, c, args)
		if !ok || issue1915Int(out["status"]) != http.StatusOK {
			t.Errorf("%v answered %.400s", args, text)
		}
		noSecret3130(t, v, "an answer", text)
	}
	want := []string{
		"localhost /v1/invoices Bearer " + v.token,
		"127.0.0.1 /v1/invoices Bearer " + v.token,
		"::1 /v1/invoices Bearer " + v.token,
		"::1 /v1/invoices Bearer " + v.token,
		"127.0.0.1 /v1/payouts Bearer " + v.token,
	}
	if got := v.requests(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the vendor received:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if n := v.signIns(); n != 1 {
		t.Errorf("%d sign-ins; want one for every host", n)
	}

	res, text, err := c.callRaw("list_connections", map[string]any{"connection": conn})
	if err != nil || res.IsError || !strings.Contains(text, `"additional_hosts"`) || !strings.Contains(text, "127.0.0.1") {
		t.Errorf("list_connections does not name the hosts: %v %.600s", err, text)
	}
	noSecret3130(t, v, "list_connections", text)
}

// TestIssue3130_AnyOtherHostSchemePortOrUserIsRefused: nothing is sent, and the
// refusal names the allowed hosts.
func TestIssue3130_AnyOtherHostSchemePortOrUserIsRefused(t *testing.T) {
	c := connect(t)
	v, conn := connect3130(t, c)
	for path, want := range map[string]string{
		"https://evil.example.net/v1/invoices":                   "allowed hosts: localhost, 127.0.0.1, ::1",
		"http://127.0.0.1:" + v.port + "/v1/invoices":            "https://",
		"https://127.0.0.1:1/v1/invoices":                        "port " + v.port,
		"https://user:pw@127.0.0.1:" + v.port + "/v1/invoices":   "user name or password",
		"https://127.0.0.1:" + v.port + "/other/invoices":        "base URL's path",
		"https://127.0.0.1." + ":" + v.port + "/v1/invoices":     "is not one this connection may call",
		"https://127.0.0.1:" + v.port + "@evil.example.net/v1/x": "user name or password",
	} {
		_, text, ok := call3130(t, c, map[string]any{"connection": conn, "method": "GET", "path": path, "purpose": purpose3130})
		if ok || !strings.Contains(text, want) {
			t.Errorf("%s answered %.400s; want refused with %q", path, text, want)
		}
		noSecret3130(t, v, "a refusal", text)
	}
	_, text, ok := call3130(t, c, map[string]any{"connection": conn, "method": "GET", "path": "/invoices", "host": "evil.example.net", "purpose": purpose3130})
	if ok || !strings.Contains(text, "allowed hosts") {
		t.Errorf("host evil.example.net answered %.400s", text)
	}
	if got := v.requests(); len(got) != 0 {
		t.Errorf("refused calls reached the vendor: %v", got)
	}

	// A redirect from a listed host is answered as it is and not followed.
	out, text, ok := call3130(t, c, map[string]any{"connection": conn, "method": "GET", "path": "/moved", "host": "127.0.0.1", "purpose": purpose3130})
	if !ok || issue1915Int(out["status"]) != http.StatusFound {
		t.Errorf("a redirect answered %.400s; want the 302 itself", text)
	}
	for _, r := range v.requests() {
		if strings.Contains(r, "/v1/stolen") {
			t.Errorf("the redirect was followed: %s", r)
		}
	}
}

// TestIssue3130_RouteRulesApplyOnEveryHost: a persona that may call only
// /invoices is refused /payouts on each host, and sends nothing for it.
func TestIssue3130_RouteRulesApplyOnEveryHost(t *testing.T) {
	admin := connect(t)
	v, conn := connect3130(t, admin)
	_, caller, _ := tempPersona(t, admin, "acc-3130-routes", []any{map[string]any{"connection": conn, "paths": []string{"/invoices"}}})
	for _, args := range []map[string]any{
		{"method": "GET", "path": "/payouts"},
		{"method": "GET", "path": "https://127.0.0.1:" + v.port + "/v1/payouts"},
		{"method": "GET", "path": "/payouts", "host": "::1"},
		{"operation_id": "listPayouts"},
	} {
		args["connection"], args["purpose"] = conn, purpose3130
		if _, text, ok := call3130(t, caller, args); ok {
			t.Errorf("%v reached a path outside the persona's routes: %.300s", args, text)
		}
	}
	if got := v.requests(); len(got) != 0 {
		t.Errorf("refused calls reached the vendor: %v", got)
	}
	if out, text, ok := call3130(t, caller, map[string]any{"connection": conn, "method": "GET", "path": "https://[::1]:" + v.port + "/v1/invoices", "purpose": purpose3130}); !ok || issue1915Int(out["status"]) != http.StatusOK {
		t.Errorf("a path the persona may call was refused on an additional host: %.300s", text)
	}
}

// TestIssue3130_TheEditorReadsAndSavesTheList: the admin connection route the
// portal's editor uses returns the list and saves an edited one, refuses a
// list it may not hold, and never returns the secret.
func TestIssue3130_TheEditorReadsAndSavesTheList(t *testing.T) {
	c := connect(t)
	v, conn := connect3130(t, c)
	route := "/api/v1/admin/connection-instances/api/" + conn
	status, got := c.rest(http.MethodGet, route, http.NoBody)
	if status != http.StatusOK || !strings.Contains(asJSON(got), `"additional_hosts":["127.0.0.1","::1"]`) {
		t.Fatalf("the editor reads HTTP %d %.600s", status, asJSON(got))
	}
	noSecret3130(t, v, "the admin read of the connection", asJSON(got))

	if status, out := c.rest(http.MethodPut, route, jsonBody(t, map[string]any{"config": config3130(v, conn, []any{"127.0.0.1"}), "description": "Acceptance #3130"})); !succeeded(status) {
		t.Fatalf("saving one host: HTTP %d %v", status, out)
	}
	if _, got := c.rest(http.MethodGet, route, http.NoBody); !strings.Contains(asJSON(got), `"additional_hosts":["127.0.0.1"]`) {
		t.Errorf("the saved list reads %.600s", asJSON(got))
	}
	eleven := make([]any, 11)
	for i := range eleven {
		eleven[i] = "h" + strconv.Itoa(i) + ".example.com"
	}
	for want, hosts := range map[string][]any{
		"wildcards are not allowed": {"*.example.com"},
		"remove the port":           {"api.example.com:8443"},
		"without https://":          {"https://api.example.com"},
		"at most 10":                eleven,
		"listed twice":              {"a.example.com", "A.example.com"},
	} {
		status, out := c.rest(http.MethodPut, route, jsonBody(t, map[string]any{"config": config3130(v, conn, hosts), "description": "Acceptance #3130"}))
		if succeeded(status) || !strings.Contains(asJSON(out), want) {
			t.Errorf("%v saved HTTP %d %.300s; want refused with %q", hosts, status, asJSON(out), want)
		}
		noSecret3130(t, v, "a refused save", asJSON(out))
	}

	// A private address beside a public base URL is refused.
	public := "acc-3130-public-" + unique1579()
	publicRoute := "/api/v1/admin/connection-instances/api/" + public
	status, out := c.rest(http.MethodPut, publicRoute, jsonBody(t, map[string]any{"config": map[string]any{
		"base_url": "https://api.example.com", "auth_mode": "bearer", "credential": v.secret,
		"connection_name": public, "additional_hosts": []any{"10.0.0.7"},
	}, "description": "Acceptance #3130"}))
	if succeeded(status) {
		t.Cleanup(func() { c.rest(http.MethodDelete, publicRoute, http.NoBody) })
	}
	if succeeded(status) || !strings.Contains(asJSON(out), "private or internal address") {
		t.Errorf("a private additional host beside a public base saved HTTP %d %.300s", status, asJSON(out))
	}
	noSecret3130(t, v, "a refused save", asJSON(out))
}
