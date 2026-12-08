//go:build integration

package acceptance

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #2944: a script passes a file's bytes to another tool through
// the base64 module.
//
// Wire forms: manage_script takes command, name and source as JSON strings and
// allow_writes as a JSON boolean; the tools a script calls take content_base64
// as a JSON string, as manage_resource's and inside a file part of
// api_invoke_endpoint's object body. base64.encode takes bytes and a string.

// file2944 files body in c's library and returns its id and SHA-256.
func file2944(t *testing.T, c *client, filename, contentType string, body []byte) (id, digest string) {
	t.Helper()
	out := c.call("manage_resource", map[string]any{
		"action": "create", "path": "acc-2944/" + unique1579(), "filename": filename, "content_type": contentType,
		"display_name": "Acceptance 2944", "description": "Acceptance #2944.", "content_base64": base64.StdEncoding.EncodeToString(body),
	})
	id, _ = out["resource_id"].(string)
	t.Cleanup(func() { c.rest(http.MethodDelete, "/api/v1/resources/"+id, http.NoBody) })
	return id, digest2944(t, c, id)
}

func digest2944(t *testing.T, c *client, id string) string {
	t.Helper()
	out := draft2944(c, `def main():
    """Reads a file's digest."""
    platform.result(platform.read_resource("mcp:resource:`+id+`").sha256)
`)
	d, _ := out["result"].(string)
	if len(d) != 64 {
		t.Fatalf("no digest of %s: %v", id, out)
	}
	return d
}

func draft2944(c *client, source string) map[string]any {
	c.t.Helper()
	return c.call("manage_script", map[string]any{"command": "run_draft", "name": "acc-2944-" + unique1579(), "source": source, "allow_writes": true})
}

func TestIssue2944_AScriptCopiesAStoredImage(t *testing.T) {
	c := connect(t)
	id, want := file2944(t, c, "logo.png", "image/png", pngBytes(t))
	out := draft2944(c, `def main():
    """Files a copy of a stored image."""
    res = platform.read_resource("mcp:resource:`+id+`")
    made = platform.call("manage_resource", {
        "action": "create", "path": "acc-2944/copy-`+unique1579()+`", "filename": "copy.png", "content_type": "image/png",
        "display_name": "Copy", "description": "Acceptance #2944.", "content_base64": base64.encode(res.bytes),
    })
    platform.result(made["resource_id"])
`)
	made, _ := out["result"].(string)
	if made == "" {
		t.Fatalf("the script filed no copy: %v", out)
	}
	t.Cleanup(func() { c.rest(http.MethodDelete, "/api/v1/resources/"+made, http.NoBody) })
	if got := digest2944(t, c, made); got != want {
		t.Errorf("the copy's digest is %s, the original's %s", got, want)
	}
}

const spec2944 = `{
  "openapi": "3.0.3", "info": {"title": "Fixture upload", "version": "1"},
  "paths": {"/v1/echo": {"post": {"operationId": "upload", "requestBody": {"content": {"multipart/form-data": {"schema": {
    "type": "object", "properties": {"file": {"type": "string", "format": "binary"}}}}}}, "responses": {"200": {"description": "ok"}}}}}
}`

// The upstream is the api-test fixture, which answers with the body it was
// sent as text, so the PDF is one whose bytes are all text.
func TestIssue2944_AScriptSendsAStoredPDFAsAFilePart(t *testing.T) {
	c := connect(t)
	pdf := "%PDF-1.4\n1 0 obj<</Type/Catalog>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF\n"
	id, _ := file2944(t, c, "report.pdf", "application/pdf", []byte(pdf))
	conn := "acc-2944-" + unique1579()
	catalog, path := "/api/v1/admin/api-catalogs", "/api/v1/admin/connection-instances/api/"+conn
	t.Cleanup(func() {
		c.rest(http.MethodDelete, path, http.NoBody)
		c.rest(http.MethodDelete, catalog+"/"+conn, http.NoBody)
	})
	for _, step := range []struct {
		method, path string
		body         map[string]any
	}{
		{http.MethodPost, catalog, map[string]any{"id": conn, "name": conn, "display_name": "Acceptance 2944"}},
		{http.MethodPut, catalog + "/" + conn + "/specs/upload", map[string]any{"source_kind": "inline", "content": spec2944}},
		{http.MethodPut, path, map[string]any{"config": fixtureConnectionConfig(conn, conn), "description": "Acceptance #2944"}},
	} {
		if status := c.restJSON(step.method, step.path, step.body); !succeeded(status) {
			t.Fatalf("%s %s: %d", step.method, step.path, status)
		}
	}
	out := draft2944(c, fmt.Sprintf(`def main():
    """Uploads a stored PDF as a multipart file part."""
    res = platform.read_resource("mcp:resource:%s")
    sent = platform.call("api_invoke_endpoint", {
        "connection": %q, "method": "POST", "path": "/v1/echo",
        "purpose": "Acceptance #2944: a stored file sent as a multipart part.",
        "body": {"file": {"filename": "sent.pdf", "content_type": "application/pdf", "content_base64": base64.encode(res.bytes)}},
    })
    platform.result(sent["body"]["body_raw_text"])
`, id, conn))
	if got, _ := out["result"].(string); !strings.Contains(got, "\r\n\r\n"+pdf+"\r\n--") || !strings.Contains(got, `filename="sent.pdf"`) {
		t.Errorf("the upstream did not receive the file's bytes: %v", out)
	}
}

func TestIssue2944_BothAlphabetsAndInvalidText(t *testing.T) {
	c := connect(t)
	out := draft2944(c, `def main():
    """Encodes and decodes both alphabets, padded and not."""
    raw = base64.decode("-_8")
    platform.result([
        base64.encode("hi"), base64.encode(raw), base64.encode(raw, urlsafe = True), base64.encode(raw, urlsafe = True, pad = False),
        raw == base64.decode("+/8="), str(base64.decode("aGk")),
    ])
`)
	if got := asJSON(out["result"]); got != `["aGk=","+/8=","-_8=","-_8",true,"hi"]` {
		t.Errorf("the encodings: %s (%v)", got, out["error"])
	}
	for text, want := range map[string]string{"not base64!": "not valid base64", "a+-b": "mixes"} {
		out := draft2944(c, "def main():\n    \"\"\"Decodes.\"\"\"\n    base64.decode(\""+text+"\")\n")
		if out["status"] == "succeeded" || !strings.Contains(asJSON(out["error"]), want) {
			t.Errorf("decoding %q: %v", text, out)
		}
	}
	help := asJSON(c.call("manage_script", map[string]any{"command": "help"}))
	if !strings.Contains(help, "base64.encode") && !strings.Contains(help, "base64") {
		t.Errorf("help does not name the module")
	}
}

// A value past the run's memory ends the run with cause memory.
func TestIssue2944_AValuePastTheRunsMemoryEndsIt(t *testing.T) {
	c := connect(t)
	out := draft2944(c, `def main():
    """Encodes more than a run may hold."""
    s = "x" * (64 * 1024 * 1024)
    held = []
    for i in range(400):
        held.append(base64.encode(s))
    platform.result(len(held))
`)
	if out["status"] == "succeeded" || !strings.Contains(strings.ToLower(asJSON(out)), "memory") {
		t.Errorf("the run was not stopped for memory: %.600s", asJSON(out))
	}
}
