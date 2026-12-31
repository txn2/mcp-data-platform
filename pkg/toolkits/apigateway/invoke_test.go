package apigateway

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/useragent"
)

func TestValidateMethod_AcceptsKnownAndRejectsOthers(t *testing.T) {
	known := []string{"GET", "POST", "PUT", "DELETE", "PATCH", "HEAD", "PROPFIND", "REPORT", "MKCOL", "MOVE", "COPY"}
	for _, m := range known {
		if got, err := validateMethod(m); err != nil || got != m {
			t.Errorf("validateMethod(%q) = (%q, %v); want (%q, nil)", m, got, err, m)
		}
	}
	if got, err := validateMethod("get"); err != nil || got != "GET" {
		t.Errorf("validateMethod(lowercase) = (%q, %v); want uppercase", got, err)
	}
	for _, m := range []string{"OPTIONS", "TRACE", "CONNECT", "BANANA", "LOCK", "UNLOCK"} {
		if _, err := validateMethod(m); err == nil {
			t.Errorf("validateMethod(%q) want error", m)
		}
	}
}

func TestNormalizeMethodLabel(t *testing.T) {
	for _, m := range []string{"GET", "POST", "PUT", "DELETE", "PATCH", "HEAD", "PROPFIND", "REPORT", "MKCOL", "MOVE", "COPY"} {
		if got := NormalizeMethodLabel(m); got != m {
			t.Errorf("NormalizeMethodLabel(%q) = %q; want %q", m, got, m)
		}
	}
	if got := NormalizeMethodLabel("get"); got != "GET" {
		t.Errorf("NormalizeMethodLabel(lowercase) = %q; want GET", got)
	}
	for _, m := range []string{"", "OPTIONS", "TRACE", "CONNECT", "garbage-xyz"} {
		if got := NormalizeMethodLabel(m); got != "unknown" {
			t.Errorf("NormalizeMethodLabel(%q) = %q; want unknown", m, got)
		}
	}
}

func TestValidatePath(t *testing.T) {
	if err := validatePath("/v1/users"); err != nil {
		t.Errorf("valid path rejected: %v", err)
	}
	if err := validatePath(""); err == nil {
		t.Error("empty path accepted")
	}
	if err := validatePath("v1/users"); err == nil {
		t.Error("missing leading slash accepted")
	}
}

// TestValidatePath_RejectsSSRFShapes is the regression test for the
// gosec G704 SSRF finding. A path that, when string-concatenated to
// a base URL, would let url.Parse interpret the result as a
// different host must be rejected up front. buildURL also defends
// against this via JoinPath + host pinning, but rejecting at
// validate-time gives the model a clearer error.
func TestValidatePath_RejectsSSRFShapes(t *testing.T) {
	cases := []struct {
		name string
		path string
	}{
		{"protocol-relative", "//evil.example/foo"},
		{"userinfo injection", "/foo@evil.example/bar"},
		{"userinfo at start", "@evil.example/bar"},
		{"CR injection", "/foo\rEvil-Header: x"},
		{"LF injection", "/foo\nEvil-Header: x"},
		{"NUL injection", "/foo\x00bar"},
		// "/v1/users/.." matches a "/v1/users/*" persona allow rule
		// but JoinPath resolves it to "/v1" — letting the model
		// escape the persona's intended scope. Refuse at the
		// boundary so persona globs bound the model reliably.
		{"parent traversal segment", "/v1/users/.."},
		{"current segment", "/v1/users/."},
		{"nested traversal", "/v1/../etc/passwd"},
		// Empty interior segment ("//") would get collapsed by
		// JoinPath, bypassing literal-pattern persona rules.
		{"interior double-slash", "/v1//admin/secret"},
		{"three slashes", "/v1///admin"},
		// Percent-encoded dot segments: many servers decode
		// %2E during path resolution (RFC 3986 allows it).
		{"percent-encoded ..", "/v1/users/%2E%2E"},
		{"percent-encoded .. lowercase", "/v1/users/%2e%2e"},
		{"percent-encoded . segment", "/v1/users/%2E"},
		{"malformed percent escape", "/v1/users/%2"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := validatePath(tc.path); err == nil {
				t.Errorf("validatePath(%q) accepted; want rejection", tc.path)
			}
		})
	}
}

func TestEncodeBody_SkipsBodyForGET(t *testing.T) {
	body, ct, err := encodeBodyParts("GET", map[string]any{"hello": "world"}, nil, nil)
	if err != nil {
		t.Fatalf("encodeBody: %v", err)
	}
	if body != nil || ct != "" {
		t.Errorf("body/ct = %v/%q; want nil/empty for GET", body, ct)
	}
}

func TestEncodeBody_StringBody(t *testing.T) {
	body, ct, err := encodeBodyParts("POST", "raw text", nil, nil)
	if err != nil {
		t.Fatalf("encodeBody: %v", err)
	}
	if string(body) != "raw text" {
		t.Errorf("body = %q", string(body))
	}
	if !strings.HasPrefix(ct, "text/plain") {
		t.Errorf("content-type = %q; want text/plain*", ct)
	}
}

func TestEncodeBody_ObjectAsJSON(t *testing.T) {
	body, ct, err := encodeBodyParts("POST", map[string]any{"key": "value"}, nil, nil)
	if err != nil {
		t.Fatalf("encodeBody: %v", err)
	}
	if ct != "application/json" {
		t.Errorf("content-type = %q", ct)
	}
	if !strings.Contains(string(body), `"key":"value"`) {
		t.Errorf("body = %s", string(body))
	}
}

func TestEncodeBody_RejectsUnencodable(t *testing.T) {
	_, _, err := encodeBodyParts("POST", make(chan int), nil, nil)
	if err == nil {
		t.Error("encodeBody: want error for non-JSON-encodable body")
	}
}

func TestResolveTimeout(t *testing.T) {
	if got := resolveTimeout(0, 30*time.Second); got != 30*time.Second {
		t.Errorf("default not used: %v", got)
	}
	if got := resolveTimeout(5, time.Minute); got != 5*time.Second {
		t.Errorf("explicit not honored: %v", got)
	}
	if got := resolveTimeout(9999, time.Minute); got != maxTimeoutSeconds*time.Second {
		t.Errorf("not capped: %v", got)
	}
}

func TestReadBody_BelowCap(t *testing.T) {
	body, truncated, err := readBody(strings.NewReader("hello"), 100)
	if err != nil {
		t.Fatalf("readBody: %v", err)
	}
	if string(body) != "hello" || truncated {
		t.Errorf("body=%q truncated=%v", body, truncated)
	}
}

func TestReadBody_AtCap(t *testing.T) {
	body, truncated, err := readBody(strings.NewReader("12345"), 5)
	if err != nil {
		t.Fatalf("readBody: %v", err)
	}
	if string(body) != "12345" || truncated {
		t.Errorf("body=%q truncated=%v", body, truncated)
	}
}

func TestReadBody_OverCapTruncates(t *testing.T) {
	body, truncated, err := readBody(strings.NewReader("123456789"), 4)
	if err != nil {
		t.Fatalf("readBody: %v", err)
	}
	if string(body) != "1234" {
		t.Errorf("body=%q; want 1234", body)
	}
	if !truncated {
		t.Error("truncated = false; want true")
	}
}

func TestReadBody_ZeroCapDefaults(t *testing.T) {
	_, _, err := readBody(strings.NewReader("hi"), 0)
	if err != nil {
		t.Fatalf("readBody: %v", err)
	}
}

type errReader struct{}

func (errReader) Read(_ []byte) (int, error) { return 0, errors.New("boom") }

func TestReadBody_PropagatesError(t *testing.T) {
	if _, _, err := readBody(errReader{}, 100); err == nil {
		t.Error("readBody: want error from underlying reader")
	}
}

func TestDecodeBody_JSONContentType(t *testing.T) {
	got := responseDecoder{}.decode("application/json", []byte(`{"a":1}`))
	m, ok := got.body.(map[string]any)
	if !ok {
		t.Fatalf("got %#v; want map", got.body)
	}
	val, ok := m["a"].(float64)
	if !ok || val != 1 {
		t.Errorf("m[\"a\"] = %#v; want 1", m["a"])
	}
	if !got.json {
		t.Error("decoded.json = false; want true so the pagination probe runs")
	}
}

func TestDecodeBody_NonJSONReturnsString(t *testing.T) {
	got := responseDecoder{}.decode("text/html", []byte("<p>hi</p>"))
	if s, ok := got.body.(string); !ok || s != "<p>hi</p>" {
		t.Errorf("got %#v; want string", got.body)
	}
}

func TestDecodeBody_JSONFallsBackOnInvalid(t *testing.T) {
	got := responseDecoder{}.decode("application/json", []byte("not json"))
	if s, ok := got.body.(string); !ok || s != "not json" {
		t.Errorf("got %#v; want raw string fallback", got.body)
	}
	if got.json {
		t.Error("decoded.json = true on a body that is not JSON")
	}
}

func TestDecodeBody_EmptyReturnsNil(t *testing.T) {
	got := responseDecoder{}.decode("application/json", nil)
	if got.body != nil {
		t.Errorf("got %#v; want nil", got.body)
	}
}

func TestSelectResponseHeaders_OnlyPassesAllowList(t *testing.T) {
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	h.Set("Set-Cookie", "session=secret")
	h.Set("X-Custom", "ignored")
	h.Set("Link", "<next>; rel=\"next\"")

	out := selectResponseHeaders(h)
	if out["Content-Type"] == nil {
		t.Error("Content-Type dropped")
	}
	if out["Link"] == nil {
		t.Error("Link dropped")
	}
	if _, ok := out["Set-Cookie"]; ok {
		t.Error("Set-Cookie leaked")
	}
	if _, ok := out["X-Custom"]; ok {
		t.Error("X-Custom leaked")
	}
}

func TestSelectResponseHeaders_NilWhenEmpty(t *testing.T) {
	if out := selectResponseHeaders(http.Header{}); out != nil {
		t.Errorf("got %v; want nil", out)
	}
	h := http.Header{}
	h.Set("X-Nothing-Of-Interest", "1")
	if out := selectResponseHeaders(h); out != nil {
		t.Errorf("got %v; want nil for fully-filtered headers", out)
	}
}

// End-to-end: the integration-style test using httptest.Server. This
// is the test that actually proves the assembled invocation pipeline
// (URL build → request build → auth apply → execute → read → decode)
// works against a real HTTP transport.
func TestInvoke_EndToEnd_BearerAuth(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer tok-123" {
			t.Errorf("upstream saw Authorization=%q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `{"echo":"ok"}`)
	}))
	defer srv.Close()

	cfg := Config{
		BaseURL:          srv.URL,
		AuthMode:         AuthModeBearer,
		Credential:       "tok-123",
		ConnectTimeout:   2 * time.Second,
		CallTimeout:      5 * time.Second,
		MaxResponseBytes: DefaultMaxResponseBytes,
	}
	auth, err := NewAuthenticator(cfg)
	if err != nil {
		t.Fatalf("NewAuthenticator: %v", err)
	}
	out, err := invoke(context.Background(), invocation{
		cfg:    cfg,
		auth:   auth,
		client: newHTTPClient(cfg),
	}, InvokeInput{
		Connection: "test",
		Method:     "GET",
		Path:       "/items",
	})
	if err != nil {
		t.Fatalf("invoke: %v", err)
	}
	if out.Status != 200 {
		t.Errorf("status = %d", out.Status)
	}
	body, ok := out.Body.(map[string]any)
	if !ok || body["echo"] != "ok" {
		t.Errorf("body = %#v", out.Body)
	}
	if out.DurationMs < 0 {
		t.Errorf("duration_ms = %d", out.DurationMs)
	}
}

// TestInvoke_EndToEnd_StaticHeadersAlongsideBearer proves the
// Google-shaped requirement (x-goog-user-project alongside an OAuth
// bearer): the operator's static header lands on the wire alongside
// the OAuth/Bearer Authorization header, without the model being
// able to inject or override either. The model supplies an unrelated
// Accept-Language header to confirm static headers don't displace
// per-call ones that aren't reserved.
func TestInvoke_EndToEnd_StaticHeadersAlongsideBearer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer tok-xyz" {
			t.Errorf("Authorization = %q; want %q", got, "Bearer tok-xyz")
		}
		if got := r.Header.Get("X-Goog-User-Project"); got != "sub-secret" {
			t.Errorf("X-Goog-User-Project = %q; want %q", got, "sub-secret")
		}
		if got := r.Header.Get("Accept-Language"); got != "en-US" {
			t.Errorf("Accept-Language = %q; want %q", got, "en-US")
		}
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer srv.Close()

	cfg := Config{
		BaseURL:          srv.URL,
		AuthMode:         AuthModeBearer,
		Credential:       "tok-xyz",
		ConnectTimeout:   2 * time.Second,
		CallTimeout:      5 * time.Second,
		MaxResponseBytes: DefaultMaxResponseBytes,
		StaticHeaders: map[string]string{
			"X-Goog-User-Project": "sub-secret",
		},
	}
	auth, err := NewAuthenticator(cfg)
	if err != nil {
		t.Fatalf("NewAuthenticator: %v", err)
	}
	out, err := invoke(context.Background(), invocation{
		cfg:    cfg,
		auth:   auth,
		client: newHTTPClient(cfg),
	}, InvokeInput{
		Connection: "google",
		Method:     "GET",
		Path:       "/drive/v3/files",
		Headers:    map[string]string{"Accept-Language": "en-US"},
	})
	if err != nil {
		t.Fatalf("invoke: %v", err)
	}
	if out.Status != http.StatusOK {
		t.Errorf("status = %d", out.Status)
	}
}

// TestInvoke_SendsTheProductUserAgent is #1679: every request went out
// as Go-http-client/1.1, which a web application firewall refuses. The
// upstream records what arrived: the platform's product string, or the
// value the operator pinned under static_headers.
func TestInvoke_SendsTheProductUserAgent(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Header.Get("User-Agent"))
		mu.Unlock()
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer srv.Close()

	call := func(t *testing.T, static map[string]string, perCall map[string]string) {
		t.Helper()
		cfg := Config{
			BaseURL: srv.URL, AuthMode: AuthModeNone, ConnectTimeout: 2 * time.Second,
			CallTimeout: 5 * time.Second, MaxResponseBytes: DefaultMaxResponseBytes, StaticHeaders: static,
		}
		auth, err := NewAuthenticator(cfg)
		if err != nil {
			t.Fatalf("NewAuthenticator: %v", err)
		}
		if _, err := invoke(context.Background(), invocation{cfg: cfg, auth: auth, client: newHTTPClient(cfg)},
			InvokeInput{Connection: "c", Method: "GET", Path: "/v1/echo", Headers: perCall}); err != nil {
			t.Fatalf("invoke: %v", err)
		}
	}
	call(t, nil, nil)
	call(t, map[string]string{"User-Agent": "acme-integrations/2"}, nil)
	call(t, nil, map[string]string{"User-Agent": "per-call/1"})

	mu.Lock()
	defer mu.Unlock()
	want := []string{useragent.Product(), "acme-integrations/2", "per-call/1"}
	if len(seen) != len(want) {
		t.Fatalf("upstream saw %v; want %v", seen, want)
	}
	for i := range want {
		if seen[i] != want[i] {
			t.Errorf("call %d carried User-Agent %q; want %q", i, seen[i], want[i])
		}
	}
	if strings.HasPrefix(seen[0], "Go-http-client") {
		t.Error("the default request carried Go's User-Agent")
	}
}

// TestInvoke_ModelCannotOverrideStaticHeader proves the operator's
// static_headers entry beats a per-call attempt to spoof the same
// header; validateCustomHeaders should refuse the call.
func TestInvoke_ModelCannotOverrideStaticHeader(t *testing.T) {
	cfg := Config{
		BaseURL:          "https://api.example.com",
		AuthMode:         AuthModeNone,
		ConnectTimeout:   time.Second,
		CallTimeout:      time.Second,
		MaxResponseBytes: DefaultMaxResponseBytes,
		StaticHeaders:    map[string]string{"X-Goog-User-Project": "operator-key"},
	}
	auth, _ := NewAuthenticator(cfg)
	_, err := invoke(context.Background(), invocation{cfg: cfg, auth: auth, client: newHTTPClient(cfg)}, InvokeInput{
		Connection: "google",
		Method:     "GET",
		Path:       "/v1/anything",
		Headers:    map[string]string{"x-goog-user-project": "spoofed"},
	})
	if err == nil {
		t.Fatal("expected error refusing model override of static_header")
	}
}

func TestInvoke_EndToEnd_PostBodySent(t *testing.T) {
	var seenBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()

	cfg := Config{
		BaseURL: srv.URL, AuthMode: AuthModeNone,
		ConnectTimeout: time.Second, CallTimeout: 5 * time.Second,
		MaxResponseBytes: DefaultMaxResponseBytes,
	}
	auth, _ := NewAuthenticator(cfg)
	out, err := invoke(context.Background(), invocation{cfg: cfg, auth: auth, client: newHTTPClient(cfg)}, InvokeInput{
		Connection: "x", Method: "POST", Path: "/things",
		Body: map[string]any{"name": "alice"},
	})
	if err != nil {
		t.Fatalf("invoke: %v", err)
	}
	if out.Status != http.StatusCreated {
		t.Errorf("status = %d", out.Status)
	}
	if !bytes.Contains(seenBody, []byte(`"name":"alice"`)) {
		t.Errorf("body sent = %s", string(seenBody))
	}
}

// TestInvoke_EndToEnd_WebDAVReadsSendBody holds the two WebDAV reads to the
// same contract: the verb, the XML body and the Depth header reach the
// upstream unchanged. REPORT is how CalDAV asks for the events in a time range
// (calendar-query) or many events at once (calendar-multiget) (#2246).
func TestInvoke_EndToEnd_WebDAVReadsSendBody(t *testing.T) {
	cases := []struct {
		method, path, body string
	}{
		{"PROPFIND", "/dav/files/user/", `<?xml version="1.0"?><d:propfind xmlns:d="DAV:"><d:allprop/></d:propfind>`},
		{"REPORT", "/dav/calendars/user/work/", `<?xml version="1.0"?><c:calendar-query xmlns:d="DAV:" xmlns:c="urn:ietf:params:xml:ns:caldav">` +
			`<d:prop><c:calendar-data/></d:prop><c:filter><c:comp-filter name="VCALENDAR"><c:comp-filter name="VEVENT">` +
			`<c:time-range start="20261001T000000Z" end="20261101T000000Z"/></c:comp-filter></c:comp-filter></c:filter></c:calendar-query>`},
	}
	for _, tc := range cases {
		t.Run(tc.method, func(t *testing.T) {
			var seenMethod, seenDepth string
			var seenBody []byte
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				seenMethod = r.Method
				seenDepth = r.Header.Get("Depth")
				seenBody, _ = io.ReadAll(r.Body)
				w.Header().Set("Content-Type", "application/xml")
				w.WriteHeader(http.StatusMultiStatus)
				_, _ = io.WriteString(w, `<multistatus/>`)
			}))
			defer srv.Close()

			cfg := Config{
				BaseURL: srv.URL, AuthMode: AuthModeNone,
				ConnectTimeout: time.Second, CallTimeout: 5 * time.Second,
				MaxResponseBytes: DefaultMaxResponseBytes,
			}
			auth, _ := NewAuthenticator(cfg)
			out, err := invoke(context.Background(), invocation{cfg: cfg, auth: auth, client: newHTTPClient(cfg)}, InvokeInput{
				Connection: "x", Method: tc.method, Path: tc.path,
				Body:    tc.body,
				Headers: map[string]string{"Depth": "1", "Content-Type": "application/xml"},
			})
			if err != nil {
				t.Fatalf("invoke: %v", err)
			}
			if seenMethod != tc.method {
				t.Errorf("upstream method = %q; want %s", seenMethod, tc.method)
			}
			if seenDepth != "1" {
				t.Errorf("upstream Depth = %q; want 1", seenDepth)
			}
			if string(seenBody) != tc.body {
				t.Errorf("upstream body = %q; want the XML body", string(seenBody))
			}
			if out.Status != http.StatusMultiStatus {
				t.Errorf("status = %d; want 207", out.Status)
			}
		})
	}
}

func TestInvoke_EndToEnd_WebDAVMethodsWithoutBody(t *testing.T) {
	for _, method := range []string{"MKCOL", "MOVE", "COPY"} {
		t.Run(method, func(t *testing.T) {
			var seenMethod string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				seenMethod = r.Method
				w.WriteHeader(http.StatusCreated)
			}))
			defer srv.Close()

			cfg := Config{
				BaseURL: srv.URL, AuthMode: AuthModeNone,
				ConnectTimeout: time.Second, CallTimeout: 5 * time.Second,
				MaxResponseBytes: DefaultMaxResponseBytes,
			}
			auth, _ := NewAuthenticator(cfg)
			out, err := invoke(context.Background(), invocation{cfg: cfg, auth: auth, client: newHTTPClient(cfg)}, InvokeInput{
				Connection: "x", Method: method, Path: "/dav/files/user/folder",
			})
			if err != nil {
				t.Fatalf("invoke: %v", err)
			}
			if seenMethod != method {
				t.Errorf("upstream method = %q; want %q", seenMethod, method)
			}
			if out.Status != http.StatusCreated {
				t.Errorf("status = %d; want 201", out.Status)
			}
		})
	}
}

func TestEncodeBody_SkipsBodyForMKCOL(t *testing.T) {
	body, ct, err := encodeBodyParts("MKCOL", "should be dropped", nil, nil)
	if err != nil {
		t.Fatalf("encodeBody: %v", err)
	}
	if body != nil || ct != "" {
		t.Errorf("body/ct = %v/%q; want nil/empty for MKCOL", body, ct)
	}
}

func TestEncodeBody_AllowsBodyForMOVE(t *testing.T) {
	xmlBody := `<?xml version="1.0"?><d:propertybehavior xmlns:d="DAV:"><d:keepalive>*</d:keepalive></d:propertybehavior>`
	body, _, err := encodeBodyParts("MOVE", xmlBody, nil, nil)
	if err != nil {
		t.Fatalf("encodeBody: %v", err)
	}
	if string(body) != xmlBody {
		t.Errorf("body = %q; want XML propertybehavior", string(body))
	}
}

func TestEncodeBody_AllowsBodyForCOPY(t *testing.T) {
	xmlBody := `<?xml version="1.0"?><d:propertybehavior xmlns:d="DAV:"><d:keepalive>*</d:keepalive></d:propertybehavior>`
	body, _, err := encodeBodyParts("COPY", xmlBody, nil, nil)
	if err != nil {
		t.Fatalf("encodeBody: %v", err)
	}
	if string(body) != xmlBody {
		t.Errorf("body = %q; want XML propertybehavior", string(body))
	}
}

func TestEncodeBody_AllowsBodyForPROPFIND(t *testing.T) {
	xmlBody := `<?xml version="1.0"?><d:propfind xmlns:d="DAV:"><d:allprop/></d:propfind>`
	body, ct, err := encodeBodyParts("PROPFIND", xmlBody, nil, nil)
	if err != nil {
		t.Fatalf("encodeBody: %v", err)
	}
	if string(body) != xmlBody {
		t.Errorf("body = %q; want XML", string(body))
	}
	if !strings.HasPrefix(ct, "text/plain") {
		t.Errorf("content-type = %q; want text/plain* (string body default)", ct)
	}
}

// TestInvoke_NetworkError_DoesNotLeakAPIKeyInQueryPlacement is a
// regression test for the api_key + query-placement credential leak.
// When client.Do returns an error, Go's *url.Error stringifies the
// FULL request URL — including the query string the Authenticator
// added. Without scrubbing, the credential would land in
// InvokeOutput.Error, which is returned to the model and recorded
// in audit. The auth.go Authenticator contract explicitly forbids
// any credential appearing in error messages.
func TestInvoke_NetworkError_DoesNotLeakAPIKeyInQueryPlacement(t *testing.T) {
	const secret = "supersecret-credential-9b7"
	cfg := Config{
		BaseURL:             "http://192.0.2.1:80", // RFC 5737 unreachable
		AuthMode:            AuthModeAPIKey,
		Credential:          secret,
		CredentialPlacement: CredentialPlacementQuery,
		APIKeyParam:         "api_key",
		ConnectTimeout:      200 * time.Millisecond,
		CallTimeout:         time.Second,
		MaxResponseBytes:    DefaultMaxResponseBytes,
	}
	auth, err := NewAuthenticator(cfg)
	if err != nil {
		t.Fatalf("NewAuthenticator: %v", err)
	}
	out, err := invoke(context.Background(), invocation{cfg: cfg, auth: auth, client: newHTTPClient(cfg)}, InvokeInput{
		Connection: "x", Method: "GET", Path: "/foo",
	})
	if err != nil {
		t.Fatalf("invoke unexpected error: %v", err)
	}
	if out.Error == "" {
		t.Fatal("expected error envelope, got none")
	}
	if strings.Contains(out.Error, secret) {
		t.Errorf("CREDENTIAL LEAK: secret appears in InvokeOutput.Error: %q", out.Error)
	}
}

func TestScrubTransportError_StripsQueryAndUserInfo(t *testing.T) {
	cases := []struct {
		name string
		in   error
		bad  []string
	}{
		{
			name: "url.Error with credential in query",
			in: &url.Error{
				Op:  "Get",
				URL: "http://host.example/foo?api_key=SECRET&page=1",
				Err: errors.New("dial tcp: timeout"),
			},
			bad: []string{"SECRET", "api_key="},
		},
		{
			name: "url.Error with userinfo",
			in: &url.Error{
				Op:  "Get",
				URL: "http://user:PASSWORD@host.example/foo",
				Err: errors.New("dial tcp: refused"),
			},
			bad: []string{"PASSWORD", "user:"},
		},
		{
			name: "url.Error with malformed URL falls back",
			in: &url.Error{
				Op:  "Get",
				URL: "://broken?api_key=SECRET",
				Err: errors.New("malformed"),
			},
			bad: []string{"SECRET"},
		},
		{
			name: "non-url.Error is passed through",
			in:   errors.New("plain error message"),
			bad:  nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := scrubTransportError(context.Background(), tc.in)
			if got == "" {
				t.Fatal("scrubTransportError returned empty string")
			}
			for _, marker := range tc.bad {
				if strings.Contains(got, marker) {
					t.Errorf("scrubbed message %q still contains %q", got, marker)
				}
			}
		})
	}
}

func TestInvoke_NetworkErrorPopulatesError(t *testing.T) {
	cfg := Config{
		BaseURL: "http://127.0.0.1:1", AuthMode: AuthModeNone,
		ConnectTimeout: 100 * time.Millisecond, CallTimeout: 200 * time.Millisecond,
		MaxResponseBytes: DefaultMaxResponseBytes,
	}
	auth, _ := NewAuthenticator(cfg)
	out, err := invoke(context.Background(), invocation{cfg: cfg, auth: auth, client: newHTTPClient(cfg)}, InvokeInput{
		Connection: "x", Method: "GET", Path: "/",
	})
	if err != nil {
		t.Fatalf("invoke unexpected error: %v", err)
	}
	if out.Status != 0 || out.Error == "" {
		t.Errorf("got status=%d error=%q; want 0 + error", out.Status, out.Error)
	}
}

func TestInvoke_RejectsInvalidMethod(t *testing.T) {
	cfg := Config{BaseURL: "https://x", AuthMode: AuthModeNone, ConnectTimeout: time.Second, CallTimeout: time.Second, MaxResponseBytes: DefaultMaxResponseBytes}
	auth, _ := NewAuthenticator(cfg)
	_, err := invoke(context.Background(), invocation{cfg: cfg, auth: auth, client: newHTTPClient(cfg)}, InvokeInput{
		Connection: "x", Method: "PURGE", Path: "/",
	})
	if err == nil || !strings.Contains(err.Error(), "method") {
		t.Errorf("got %v; want method error", err)
	}
}

func TestInvoke_RejectsConflictingHeader(t *testing.T) {
	cfg := Config{BaseURL: "https://x", AuthMode: AuthModeBearer, Credential: "tok", ConnectTimeout: time.Second, CallTimeout: time.Second, MaxResponseBytes: DefaultMaxResponseBytes}
	auth, _ := NewAuthenticator(cfg)
	_, err := invoke(context.Background(), invocation{cfg: cfg, auth: auth, client: newHTTPClient(cfg)}, InvokeInput{
		Connection: "x", Method: "GET", Path: "/",
		Headers: map[string]string{"Authorization": "Bearer evil"},
	})
	if err == nil {
		t.Error("invoke: want error for spoofed Authorization")
	}
}

func TestInvoke_RedirectsAreNotFollowed(t *testing.T) {
	hit := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit++
		if r.URL.Path == "/start" {
			w.Header().Set("Location", "/elsewhere")
			w.WriteHeader(http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "should-not-reach")
	}))
	defer srv.Close()

	cfg := Config{BaseURL: srv.URL, AuthMode: AuthModeNone, ConnectTimeout: time.Second, CallTimeout: 2 * time.Second, MaxResponseBytes: DefaultMaxResponseBytes}
	auth, _ := NewAuthenticator(cfg)
	out, err := invoke(context.Background(), invocation{cfg: cfg, auth: auth, client: newHTTPClient(cfg)}, InvokeInput{
		Connection: "x", Method: "GET", Path: "/start",
	})
	if err != nil {
		t.Fatalf("invoke: %v", err)
	}
	if out.Status != http.StatusFound {
		t.Errorf("status = %d; want 302 (redirect not followed)", out.Status)
	}
	if hit != 1 {
		t.Errorf("upstream hit %d times; redirect was followed", hit)
	}
	// Location header must be surfaced so the model can choose to
	// follow the redirect manually with a fresh api_invoke_endpoint
	// call. Dropping Location would trap the model in a 3xx with no
	// way to know where the upstream wanted to redirect it.
	if loc := out.Headers["Location"]; len(loc) == 0 || loc[0] != "/elsewhere" {
		t.Errorf("Location header missing from response envelope: %v", out.Headers)
	}
}

func TestInvoke_TruncatesLargeResponse(t *testing.T) {
	big := strings.Repeat("x", 1000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, big)
	}))
	defer srv.Close()

	cfg := Config{BaseURL: srv.URL, AuthMode: AuthModeNone, ConnectTimeout: time.Second, CallTimeout: 2 * time.Second, MaxResponseBytes: 100}
	auth, _ := NewAuthenticator(cfg)
	out, err := invoke(context.Background(), invocation{cfg: cfg, auth: auth, client: newHTTPClient(cfg)}, InvokeInput{
		Connection: "x", Method: "GET", Path: "/",
	})
	if err != nil {
		t.Fatalf("invoke: %v", err)
	}
	if !out.BodyTruncated {
		t.Error("BodyTruncated = false; want true")
	}
	if s, _ := out.Body.(string); len(s) != 100 {
		t.Errorf("body length = %d; want 100", len(s))
	}
}
