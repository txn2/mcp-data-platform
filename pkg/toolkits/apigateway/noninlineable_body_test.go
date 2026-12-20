package apigateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/apiresponse"
)

func TestIsInlineableContentType(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
		want        bool
	}{
		{"empty preserves legacy path", "", true},
		{"unparseable preserves legacy path", "not a / media type;;;", true},
		{"text plain", "text/plain", true},
		{"text csv with charset", "text/csv; charset=utf-8", true},
		{"text html", "text/html", true},
		{"application json", "application/json", true},
		{"application json with charset", "application/json; charset=utf-8", true},
		{"application xml", "application/xml", true},
		{"vendor json suffix", "application/vnd.api+json", true},
		{"problem json suffix", "application/problem+json", true},
		{"soap xml suffix", "application/soap+xml", true},
		{"form urlencoded", "application/x-www-form-urlencoded", true},
		{"javascript", "application/javascript", true},
		{"zip refused", "application/zip", false},
		{"octet-stream refused", "application/octet-stream", false},
		{"pdf refused", "application/pdf", false},
		{"png refused", "image/png", false},
		{"audio refused", "audio/mpeg", false},
		{"video refused", "video/mp4", false},
		{"gzip refused", "application/gzip", false},
		{"multipart refused", "multipart/form-data; boundary=x", false},
		{"uppercase zip refused", "Application/ZIP", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isInlineableContentType(tt.contentType); got != tt.want {
				t.Errorf("isInlineableContentType(%q) = %v, want %v", tt.contentType, got, tt.want)
			}
		})
	}
}

// TestInvoke_RESTIsRefusedABinaryBodyUnread: the REST route's caller is
// refused a binary body before any of it is read, whatever size it declares.
func TestInvoke_RESTIsRefusedABinaryBodyUnread(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Length", "34603008") // ~33 MiB declared
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "PK\x03\x04 pretend this is a 33MB zip")
	}))
	defer srv.Close()

	cfg := Config{
		BaseURL:          srv.URL,
		AuthMode:         AuthModeNone,
		ConnectTimeout:   2 * time.Second,
		CallTimeout:      5 * time.Second,
		MaxResponseBytes: DefaultMaxResponseBytes,
		ConnectionName:   "files",
	}
	auth, err := NewAuthenticator(cfg)
	if err != nil {
		t.Fatalf("NewAuthenticator: %v", err)
	}
	inv := invocation{cfg: cfg, auth: auth, client: newHTTPClient(cfg)}
	callerLimits(WithBinaryRefused(context.Background()), &inv)
	out, err := invoke(context.Background(), inv, InvokeInput{Connection: "files", Method: "GET", Path: "/file.zip"})

	var nb *nonInlineableBodyError
	if !errors.As(err, &nb) {
		t.Fatalf("expected *nonInlineableBodyError, got err=%v out=%#v", err, out)
	}
	if nb.contentType != "application/zip" || nb.size != 34603008 || nb.connection != "files" {
		t.Errorf("refusal = %#v", nb)
	}
	if !strings.Contains(nb.Error(), ErrCodeBodyNotInlineable) || !strings.Contains(nb.Error(), "application/zip") {
		t.Errorf("Error() = %q, want the code and content type", nb.Error())
	}
}

// TestInvoke_AllowsInlineableBodyOfSameSizeClass confirms the guard is
// content-type-driven, not size-driven: a text/csv response on the same
// path still buffers and returns inline (the control case from the field
// report).
func TestInvoke_AllowsInlineableBodyOfSameSizeClass(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "a,b,c\n1,2,3\n")
	}))
	defer srv.Close()

	cfg := Config{
		BaseURL:          srv.URL,
		AuthMode:         AuthModeNone,
		ConnectTimeout:   2 * time.Second,
		CallTimeout:      5 * time.Second,
		MaxResponseBytes: DefaultMaxResponseBytes,
		ConnectionName:   "pbs-nextcloud",
	}
	auth, err := NewAuthenticator(cfg)
	if err != nil {
		t.Fatalf("NewAuthenticator: %v", err)
	}
	out, err := invoke(context.Background(), invocation{cfg: cfg, auth: auth, client: newHTTPClient(cfg)},
		InvokeInput{Connection: "pbs-nextcloud", Method: "GET", Path: "/file.csv"})
	if err != nil {
		t.Fatalf("invoke: %v", err)
	}
	if s, ok := out.Body.(string); !ok || !strings.Contains(s, "1,2,3") {
		t.Errorf("expected csv body inline, got %#v", out.Body)
	}
}

// TestInvoke_AllowsEmptyBinaryResponse proves a zero-length response is
// not refused regardless of Content-Type (HEAD / 204 / empty body).
func TestInvoke_AllowsEmptyBinaryResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Length", "0")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cfg := Config{
		BaseURL:          srv.URL,
		AuthMode:         AuthModeNone,
		ConnectTimeout:   2 * time.Second,
		CallTimeout:      5 * time.Second,
		MaxResponseBytes: DefaultMaxResponseBytes,
		ConnectionName:   "c",
	}
	auth, err := NewAuthenticator(cfg)
	if err != nil {
		t.Fatalf("NewAuthenticator: %v", err)
	}
	out, err := invoke(context.Background(), invocation{cfg: cfg, auth: auth, client: newHTTPClient(cfg)},
		InvokeInput{Connection: "c", Method: "GET", Path: "/empty.zip"})
	if err != nil {
		t.Fatalf("invoke: %v", err)
	}
	if out.Status != http.StatusOK {
		t.Errorf("status = %d", out.Status)
	}
	if out.Body != nil {
		t.Errorf("empty body should decode to nil, got %#v", out.Body)
	}
}

func TestNonInlineableBodyError_Result(t *testing.T) {
	e := &nonInlineableBodyError{connection: "files", path: "/file.zip", contentType: "application/zip", size: 34603008}
	text := resultText(t, budgetOrErrorResult(e))
	for _, want := range []string{ErrCodeBodyNotInlineable, "34603008", "raw passthrough"} {
		if !strings.Contains(text, want) {
			t.Errorf("the refusal lacks %q: %s", want, text)
		}
	}
	e.size = -1
	if text := resultText(t, e.result()); strings.Contains(text, "size_bytes") {
		t.Errorf("size_bytes must be omitted when undeclared: %s", text)
	}
}

// png is a body no text answer carries.
const png = "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"

// binaryUpstream answers each path with a binary body: /declared with its
// length, /chunked without, /missing as a 404, /busy as a 503 with a wait,
// /large past a 64-byte read cap, /broken shorter than it declares.
func binaryUpstream(t *testing.T) *Toolkit {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Etag", `"v7"`)
		w.Header().Set("Set-Cookie", "session=hidden")
		w.Header().Set("X-Internal", "hidden")
		switch r.URL.Path {
		case "/declared":
			w.Header().Set("Content-Length", strconv.Itoa(len(png)))
		case "/missing":
			w.WriteHeader(http.StatusNotFound)
		case "/busy":
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusServiceUnavailable)
		case "/large":
			_, _ = io.WriteString(w, strings.Repeat(png, 10))
			return
		case "/broken":
			w.Header().Set("Content-Length", "4096")
		}
		if f, ok := w.(http.Flusher); ok && r.URL.Path == "/chunked" {
			f.Flush()
		}
		_, _ = io.WriteString(w, png)
	}))
	t.Cleanup(srv.Close)
	tk := New("test")
	if err := tk.AddConnection("files", map[string]any{"base_url": srv.URL, "max_response_bytes": 64}); err != nil {
		t.Fatalf("AddConnection: %v", err)
	}
	return tk
}

// answered is one api_invoke_endpoint call's result as a client reads it.
func answered(t *testing.T, tk *Toolkit, in InvokeInput) (map[string]any, *mcp.CallToolResult) {
	t.Helper()
	in.Connection = "files"
	res, _, err := tk.handleInvoke(context.Background(), nil, in)
	if err != nil {
		t.Fatalf("handleInvoke: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(textContent(res)), &out); err != nil {
		t.Fatalf("result is not JSON: %v: %s", err, textContent(res))
	}
	return out, res
}

// TestHandleInvoke_DescribesABinaryBody is #3195: a body that is not text is
// a result carrying its status, the headers a text answer carries, its type,
// size and digest, and never its bytes.
func TestHandleInvoke_DescribesABinaryBody(t *testing.T) {
	tk := binaryUpstream(t)
	sum := sha256.Sum256([]byte(png))
	digest := hex.EncodeToString(sum[:])
	for path, want := range map[string]struct {
		status float64
		size   int
		digest any
		note   string
	}{
		"/declared": {200, len(png), digest, "/invoke-raw streams it"},
		"/chunked":  {200, len(png), digest, "/invoke-raw streams it"},
		"/missing":  {404, len(png), digest, "it was left out."},
		"/busy":     {503, len(png), digest, "it was left out."},
		"/large":    {200, 64, nil, "/invoke-raw streams it"},
	} {
		t.Run(path, func(t *testing.T) {
			out, res := answered(t, tk, InvokeInput{Method: "GET", Path: path, Find: "IHDR"})
			if res.IsError {
				t.Fatalf("a call that succeeded is an error: %v", out)
			}
			if out["status"] != want.status || out["body_bytes"] != float64(want.size) || out["body_sha256"] != want.digest || out["content_type"] != "image/png" {
				t.Errorf("answer = %v", out)
			}
			if least, _ := out["body_bytes_at_least"].(bool); least != (want.digest == nil) {
				t.Errorf("body_bytes_at_least = %v for a digest of %v", least, want.digest)
			}
			if note, _ := out["body_note"].(string); !strings.HasSuffix(strings.TrimSuffix(note, "."), strings.TrimSuffix(want.note, ".")) {
				t.Errorf("body_note = %q", note)
			}
			for _, absent := range []string{"body", "matches", "export_arguments", "error"} {
				if _, present := out[absent]; present {
					t.Errorf("the description carries %s: %v", absent, out[absent])
				}
			}
			headers, _ := out["headers"].(map[string]any)
			if headers["Etag"] == nil || strings.Contains(textContent(res), "hidden") || strings.Contains(textContent(res), "IHDR") {
				t.Errorf("headers or body leaked: %s", textContent(res))
			}
			if wait, _ := out["retry_after_seconds"].(float64); path == "/busy" && wait != 7 {
				t.Errorf("a 503's wait is %v", out)
			}
		})
	}
}

// A body that breaks off is reported as a read failure, as a text one is.
func TestHandleInvoke_ABrokenBinaryBody(t *testing.T) {
	out, _ := answered(t, binaryUpstream(t), InvokeInput{Method: "GET", Path: "/broken"})
	if msg, _ := out["error"].(string); out["status"] != float64(200) || !strings.Contains(msg, "reading the response") || out["body_sha256"] != nil {
		t.Errorf("answer = %v", out)
	}
}

// A HEAD names a type and sends no body, so there is nothing to describe.
func TestHandleInvoke_AHeadOfABinary(t *testing.T) {
	out, _ := answered(t, binaryUpstream(t), InvokeInput{Method: "HEAD", Path: "/declared"})
	if out["status"] != float64(200) || out["body_bytes"] != float64(0) || out["body_note"] != nil || out["headers"] == nil {
		t.Errorf("answer = %v", out)
	}
}

// With api_export the note says how the body is filed, and the arguments that
// do it ride along; an answer that failed has nothing worth filing.
func TestSteerToExport_ABinaryBody(t *testing.T) {
	in := InvokeInput{Connection: "files", Method: "GET", Path: "/logo.png", TimeoutSeconds: 9, Select: "a"}
	ok := InvokeOutput{Status: 200, Binary: &apiresponse.Binary{ContentType: "image/png"}}
	steerToExport(&ok, in, true)
	if !strings.Contains(ok.Note, "api_export") || ok.ExportArguments == nil || ok.ExportArguments.Path != "/logo.png" || ok.ExportArguments.Select != "" {
		t.Errorf("output = %#v", ok)
	}
	failed := InvokeOutput{Status: 404, Binary: &apiresponse.Binary{ContentType: "image/png"}}
	steerToExport(&failed, in, true)
	if strings.Contains(failed.Note, "api_export") || failed.ExportArguments != nil {
		t.Errorf("output = %#v", failed)
	}
}

func resultText(t *testing.T, r *mcp.CallToolResult) string {
	t.Helper()
	if r == nil || len(r.Content) == 0 {
		t.Fatalf("result has no content")
	}
	tc, ok := r.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("content[0] is %T, want *mcp.TextContent", r.Content[0])
	}
	if !r.IsError {
		t.Errorf("structured error result must have IsError=true")
	}
	return tc.Text
}
