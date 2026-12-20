//go:build integration

package acceptance

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// Acceptance for #3195: api_invoke_endpoint answered with a body that is not
// text returns the upstream's status, the headers a text answer returns, and
// the body's type, size and SHA-256, and never its bytes. Past the
// connection's response limit it counts no further. handler_call describes an
// endpoint's binary answer the same way and hands over its bytes only when
// asked. The REST gateway's invoke route stays a 415.
//
// Wire forms: api_invoke_endpoint takes connection, method, path and purpose
// as JSON strings, and body, which its schema leaves untyped, is sent as an
// object and as a string of JSON to the same binary answer. handler_call takes
// binary_body as a JSON boolean, sent as true, as false and left out.

// limit3195 is the most the criterion's connection reads of one response.
const limit3195 = 64 << 10

// png3195 is a body that is not text: a PNG's signature and bytes after it.
var png3195 = append([]byte("\x89PNG\r\n\x1a\n"), []byte(strings.Repeat("\x00\xff\xfe\x80pixel-3195", 200))...)

// upstream3195 answers with binary, text and JSON bodies, each carrying
// headers a caller is never shown.
type upstream3195 struct {
	hidden map[string]string
	// streamed is how many bytes /endless has written.
	streamed atomic.Int64
}

// endless3195 is how much /endless would send a reader that took it all.
const endless3195 = 512 << 20

func (u *upstream3195) serve(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Set-Cookie", "session="+u.hidden["cookie"])
	h.Set("X-Internal-Token", u.hidden["token"])
	h.Set("X-Ratelimit-Remaining", "41")
	h.Set("Content-Type", "image/png")
	switch r.URL.Path {
	case "/missing":
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write(png3195)
	case "/chunked":
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(png3195[:100])
		w.(http.Flusher).Flush() //nolint:forcetypeassert // httptest's writer flushes
		_, _ = w.Write(png3195[100:])
	case "/endless":
		for u.streamed.Load() < endless3195 {
			n, err := w.Write(png3195)
			if err != nil {
				return
			}
			u.streamed.Add(int64(n))
		}
	case "/text":
		h.Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("plain words"))
	case "/json":
		h.Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"n":1}`))
	default:
		h.Set("ETag", `"v7"`)
		h.Set("Content-Length", fmt.Sprint(len(png3195)))
		_, _ = w.Write(png3195)
	}
}

// setup3195 registers an api connection over the upstream.
func setup3195(t *testing.T, c *client) (conn string, up *upstream3195) {
	t.Helper()
	up = &upstream3195{hidden: map[string]string{"cookie": "cookie-3195-" + unique1579(), "token": "token-3195-" + unique1579()}}
	srv := httptest.NewServer(http.HandlerFunc(up.serve))
	t.Cleanup(srv.Close)
	conn = endpointName("acc-3195")
	route := "/api/v1/admin/connection-instances/api/" + conn
	t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, route, http.NoBody) })
	cfg := fixtureConnectionConfig(conn, "")
	cfg["base_url"], cfg["max_response_bytes"] = srv.URL, limit3195
	if status := c.restJSON(http.MethodPut, route, map[string]any{"config": cfg, "description": "Acceptance #3195"}); !succeeded(status) {
		t.Fatalf("PUT %s: HTTP %d", route, status)
	}
	return conn, up
}

// call3195 is one api_invoke_endpoint call.
func call3195(c *client, conn, method, path string, body any) map[string]any {
	c.t.Helper()
	args := map[string]any{"connection": conn, "method": method, "path": path, "purpose": "Acceptance #3195: an answer that is not text."}
	if body != nil {
		args["body"] = body
	}
	return c.call("api_invoke_endpoint", args)
}

// described3195 fails unless out describes png3195 answered with status, and
// holds neither the body nor any run of it.
func described3195(t *testing.T, where string, out map[string]any, status int) {
	t.Helper()
	sum := sha256.Sum256(png3195)
	if out["status"] != float64(status) || out["content_type"] != "image/png" ||
		out["body_bytes"] != float64(len(png3195)) || out["body_sha256"] != hex.EncodeToString(sum[:]) {
		t.Errorf("%s answered %v", where, out)
	}
	if note, _ := out["body_note"].(string); !strings.Contains(note, "not text") {
		t.Errorf("%s does not say the body was left out: %v", where, out)
	}
	bytesless3195(t, where, out)
}

// bytesless3195 fails when out holds the body, or a part of it, as text or as
// base64.
func bytesless3195(t *testing.T, where string, out map[string]any) {
	t.Helper()
	text := asJSON(out)
	encoded := base64.StdEncoding.EncodeToString(png3195)
	for _, held := range []string{"pixel-3195", encoded[:40], encoded[40:80]} {
		if strings.Contains(text, held) {
			t.Errorf("%s holds the body's bytes: %s", where, firstRunes(text, 400))
		}
	}
	if out["body"] != nil || out["body_base64"] != nil {
		t.Errorf("%s carries a body: %s", where, firstRunes(text, 400))
	}
}

// Criteria 1 and 2, and the nevers: a PNG, with and without a Content-Length
// and under a 404, is described and not returned; a header a text answer
// leaves out is in none of the result, the audit row, the call record and the
// server log.
func TestIssue3195_ABinaryAnswerIsDescribed(t *testing.T) {
	c := connect(t)
	conn, up := setup3195(t, c)
	shown := []map[string]any{}
	for _, call := range []struct {
		where, method, path string
		body                any
		status              int
	}{
		{"a PNG", http.MethodGet, "/logo", nil, http.StatusOK},
		{"a PNG with no Content-Length", http.MethodGet, "/chunked", nil, http.StatusOK},
		{"a 404 with a binary body", http.MethodGet, "/missing", nil, http.StatusNotFound},
		{"a PNG rendered from an object", http.MethodPost, "/render", map[string]any{"size": 2}, http.StatusOK},
		{"a PNG rendered from a string of JSON", http.MethodPost, "/render", `{"size": 2}`, http.StatusOK},
	} {
		out := call3195(c, conn, call.method, call.path, call.body)
		described3195(t, call.where, out, call.status)
		if asJSON(asMap(out["headers"])["X-Ratelimit-Remaining"]) != `["41"]` {
			t.Errorf("%s leaves out a header a text answer returns: %v", call.where, out["headers"])
		}
		shown = append(shown, out)
	}
	if headers := asJSON(shown[0]["headers"]); !strings.Contains(headers, "v7") || !strings.Contains(headers, "image/png") {
		t.Errorf("the PNG's headers are %s", headers)
	}

	noCanary(t, "the results", []byte(asJSON(shown)), up.hidden)
	var audited, recorded string
	waitFor(t, "the calls' audit rows and records", func() (bool, string) {
		audited = platformText2539(t, `SELECT coalesce(string_agg(row_to_json(a)::text, ' '), '') FROM audit_logs a WHERE a.tool_name = 'api_invoke_endpoint' AND a.connection = $1`, conn)
		recorded = platformText2539(t, `SELECT coalesce(string_agg(row_to_json(r)::text, ' '), '') FROM call_records r WHERE r.connection = $1`, conn)
		return strings.Contains(audited, conn) && strings.Contains(recorded, conn), fmt.Sprintf("%d and %d bytes", len(audited), len(recorded))
	})
	for where, sink := range map[string]string{"the audit rows": audited, "the call records": recorded, "the server log": platformLogs2709(t)} {
		noCanary(t, where, []byte(sink), up.hidden)
		noCanary(t, where, []byte(sink), map[string]string{"body": "pixel-3195"})
	}
}

// Criterion 3: past the connection's limit the size is the least it can be,
// there is no hash, and the upstream is not read on.
func TestIssue3195_ABodyPastTheLimitIsNotReadOn(t *testing.T) {
	c := connect(t)
	conn, up := setup3195(t, c)
	out := call3195(c, conn, http.MethodGet, "/endless", nil)
	if size, _ := out["body_bytes"].(float64); out["status"] != float64(http.StatusOK) || size < limit3195 || out["body_bytes_at_least"] != true {
		t.Errorf("a body past the limit answered %v", out)
	}
	if _, hashed := out["body_sha256"]; hashed {
		t.Errorf("a body not read to its end has a hash: %v", out)
	}
	bytesless3195(t, "a body past the limit", out)
	// What was sent past the limit is what the sockets between held.
	if sent := up.streamed.Load(); sent > endless3195/4 {
		t.Errorf("the upstream sent %d bytes to a call that reads %d", sent, limit3195)
	}
}

// Criterion 4: text and JSON answers read as they did, and the REST route
// refuses a binary one.
func TestIssue3195_TextAnswersAndTheRESTRouteAreUnchanged(t *testing.T) {
	c := connect(t)
	conn, _ := setup3195(t, c)
	for path, want := range map[string]string{"/text": `"plain words"`, "/json": `{"n":1}`} {
		out := call3195(c, conn, http.MethodGet, path, nil)
		if asJSON(out["body"]) != want {
			t.Errorf("%s answered body %s; want %s", path, asJSON(out["body"]), want)
		}
		plain3195(t, path, out)
	}
	status, out := c.rest(http.MethodPost, "/api/v1/gateway/"+conn+"/invoke", jsonBody(t, map[string]any{"method": "GET", "path": "/logo"}))
	if status != http.StatusUnsupportedMediaType {
		t.Errorf("the REST route answered a PNG with %d %v", status, out)
	}
}

// plain3195 fails when an answer that is text carries a binary one's fields.
func plain3195(t *testing.T, where string, out map[string]any) {
	t.Helper()
	for _, field := range []string{"content_type", "body_sha256", "body_bytes_at_least", "body_note"} {
		if v, held := out[field]; held {
			t.Errorf("%s answered %s %v, which a text answer has not", where, field, v)
		}
	}
}

// logo3195 is an endpoint that serves a small binary image at /logo, words at
// /words and JSON everywhere else.
const logo3195 = `LOGO = b"\x89PNG\r\n\x1a\n\x00\xff\xfe pixel"


def handle(req):
    """Serves the logo, or what it is not."""
    if req["path"].endswith("/logo"):
        return {"headers": {"Content-Type": "image/png"}, "body": LOGO}
    if req["path"].endswith("/words"):
        return {"body": "plain words"}
    return {"json": {"n": 1}}


def main():
    """Serves one of each."""
    answers = [handle({"path": path}) for path in ["/logo", "/words", "/json"]]
    platform.result({"parts": [len(answer) for answer in answers]})
`

// Criterion 5: handler_call describes an endpoint's PNG, returns it as
// body_base64 when asked, and answers text and JSON as before.
func TestIssue3195_HandlerCallLeavesABinaryBodyOut(t *testing.T) {
	c := connect(t)
	name := endpointName("acc-3195-logo")
	c.saveScript(map[string]any{"command": "create", "name": name, "source": logo3195}, nil)
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	bindEndpoint(t, c, name, "", map[string]any{
		"endpoint": name, "methods": []string{"GET"}, "path": "/{part}", "auth_mode": "authenticated", "callers": []string{"persona:admin"},
	})
	logo := []byte("\x89PNG\r\n\x1a\n\x00\xff\xfe pixel")
	sum := sha256.Sum256(logo)

	for form, args := range map[string]map[string]any{"left out": {}, "false": {"binary_body": false}} {
		args["method"], args["path"] = "GET", "/logo"
		out := call3171(c, name, args)
		if out["status"] != float64(http.StatusOK) || out["content_type"] != "image/png" ||
			out["body_bytes"] != float64(len(logo)) || out["body_sha256"] != hex.EncodeToString(sum[:]) {
			t.Errorf("with binary_body %s the PNG answered %v", form, out)
		}
		if note, _ := out["body_note"].(string); !strings.Contains(note, "binary_body") {
			t.Errorf("with binary_body %s the note does not say how to get it: %v", form, out)
		}
		if out["body_base64"] != nil || out["body"] != nil || strings.Contains(asJSON(out), base64.StdEncoding.EncodeToString(logo)) {
			t.Errorf("with binary_body %s the answer carries the body: %v", form, out)
		}
	}
	out := call3171(c, name, map[string]any{"method": "GET", "path": "/logo", "binary_body": true})
	if out["body_base64"] != base64.StdEncoding.EncodeToString(logo) {
		t.Errorf("with binary_body true the PNG answered %v", out)
	}
	for path, want := range map[string]string{"/words": "plain words", "/json": `{"n":1}`} {
		out := call3171(c, name, map[string]any{"method": "GET", "path": path})
		if out["body"] != want {
			t.Errorf("handler_call %s answered %v; want body %s", path, out, want)
		}
		plain3195(t, "handler_call "+path, out)
	}
}
