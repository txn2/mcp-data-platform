//go:build integration

package acceptance

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3025: an upload link takes a list of types, extract takes
// a type per extension, and update changes a file's type in place.
//
// Wire forms: manage_resource takes action, path, reference, filename and
// content_type as strings, size_bytes and max_files as JSON numbers,
// content_types as a JSON array of strings and content_types_by_extension as
// a JSON object of strings, the one form its schema admits for each, sent as
// literal tools/call params; each PUT carries the file as its raw body with
// its type in Content-Type; the portal's Resources page reads
// GET /api/v1/resources/{id} and GET /api/v1/resources/{id}/versions, and
// changes a type with PATCH /api/v1/resources/{id} {"content_type": ...}.

const (
	svg3025 = `<svg xmlns="http://www.w3.org/2000/svg" width="1" height="1"></svg>`
	png3025 = "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89"
)

// put3025 PUTs body to link as contentType.
func put3025(t *testing.T, link, contentType string, body []byte) (int, map[string]any) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, link, bytes.NewReader(body)) // #nosec G704 -- the platform under test
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", contentType)
	req.ContentLength = int64(len(body))
	res, err := http.DefaultClient.Do(req) // #nosec G704 -- the platform under test
	if err != nil {
		t.Fatalf("PUT: %v", err)
	}
	defer res.Body.Close() //nolint:errcheck // read below
	var raw bytes.Buffer
	_, _ = raw.ReadFrom(res.Body)
	out := map[string]any{"_raw": raw.String()}
	_ = jsonUnmarshal3025(raw.Bytes(), &out)
	return res.StatusCode, out
}

// typeOf3025 is the type get reports for ref.
func typeOf3025(c *client, ref string) string {
	got := c.call("manage_resource", map[string]any{"action": "get", "reference": ref})
	res, _ := got["resource"].(map[string]any)
	return asString(res["content_type"])
}

// TestIssue3025_ALinkTakesTheTypesItWasIssuedFor: a link issued for PNG and
// SVG files logo.png and logo.svg under the types they were sent as, and
// refuses page.html sent as text/html with 415, filing nothing.
func TestIssue3025_ALinkTakesTheTypesItWasIssuedFor(t *testing.T) {
	c := connect(t)
	folder := "acc-3025/" + unique1579()
	out := c.call("manage_resource", map[string]any{
		"action": "upload_link", "path": folder, "size_bytes": 10000, "max_files": 3,
		"content_types": []any{"image/png", "image/svg+xml"},
	})
	link := strings.TrimSuffix(asString(out["upload_url"]), "/")
	if link == "" {
		t.Fatalf("upload_link: %v", out)
	}
	for _, f := range []struct{ name, ct, body string }{{"logo.png", "image/png", png3025}, {"logo.svg", "image/svg+xml", svg3025}} {
		status, got := put3025(t, link+"/"+f.name, f.ct, []byte(f.body))
		if status != http.StatusCreated {
			t.Fatalf("PUT %s answered %d: %v", f.name, status, got["_raw"])
		}
		ref := asString(got["reference"])
		t.Cleanup(func() { _, _, _ = c.callRaw("manage_resource", map[string]any{"action": "delete", "reference": ref}) })
		if typ := typeOf3025(c, ref); typ != f.ct {
			t.Errorf("%s was filed as %q, not as %s", f.name, typ, f.ct)
		}
	}
	status, got := put3025(t, link+"/page.html", "text/html", []byte("<!DOCTYPE html><html></html>"))
	if status != http.StatusUnsupportedMediaType || !strings.Contains(asString(got["_raw"]), "image/png") {
		t.Errorf("PUT page.html as text/html answered %d: %v", status, got["_raw"])
	}
	listed := c.call("manage_resource", map[string]any{"action": "list", "path": folder})
	if strings.Contains(jsonString3025(listed), "page.html") {
		t.Errorf("page.html was filed: %v", listed)
	}
}

// TestIssue3025_ExtractFilesEachExtensionAsTold: a zip of icons/a.svg and
// icons/b.png extracted with {".svg": "image/svg+xml"} files a.svg as an SVG
// and b.png as a PNG; without the map a.svg is text/plain as before.
func TestIssue3025_ExtractFilesEachExtensionAsTold(t *testing.T) {
	c := connect(t)
	folder := "acc-3025/" + unique1579()
	zipped := issue1879Zip(t, issue1879Entry{name: "icons/a.svg", body: svg3025}, issue1879Entry{name: "icons/b.png", body: png3025})
	out := c.call("manage_resource", map[string]any{
		"action": "create", "path": folder, "filename": "icons.zip", "display_name": "Acceptance 3025 icons",
		"description": "Icons to extract (#3025).", "content_base64": base64.StdEncoding.EncodeToString(zipped),
		"content_type": "application/zip",
	})
	archive := asString(out["reference"])
	if archive == "" {
		t.Fatalf("create: %v", out)
	}
	t.Cleanup(func() {
		_, _, _ = c.callRaw("manage_resource", map[string]any{"action": "delete", "reference": archive})
	})

	typesOf := func(extracted map[string]any) map[string]string {
		got := map[string]string{}
		for _, m := range listOf(extracted, "members") {
			ref := asString(m["reference"])
			t.Cleanup(func() { _, _, _ = c.callRaw("manage_resource", map[string]any{"action": "delete", "reference": ref}) })
			got[asString(m["filename"])] = asString(m["content_type"])
		}
		return got
	}
	told := typesOf(c.call("manage_resource", map[string]any{
		"action": "extract", "reference": archive, "path": folder + "/told",
		"content_types_by_extension": map[string]any{".svg": "image/svg+xml"},
	}))
	if told["a.svg"] != "image/svg+xml" || told["b.png"] != "image/png" {
		t.Errorf("with the map: %v", told)
	}
	plain := typesOf(c.call("manage_resource", map[string]any{"action": "extract", "reference": archive, "path": folder + "/plain"}))
	if plain["a.svg"] != "text/plain" {
		t.Errorf("without the map a.svg is %q, want text/plain as before", plain["a.svg"])
	}
}

// TestIssue3025_UpdateChangesATypeInPlace: update content_type=image/svg+xml
// on an SVG filed as text/plain changes its type with no new version, and
// the Resources page shows the new type; the same on a PNG is refused, and
// the page's own PATCH does the same.
func TestIssue3025_UpdateChangesATypeInPlace(t *testing.T) {
	c := connect(t)
	folder := "acc-3025/" + unique1579()
	create := func(name, ct, body string) (string, string) {
		out := c.call("manage_resource", map[string]any{
			"action": "create", "path": folder, "filename": name, "display_name": "Acceptance 3025 " + name,
			"description":    "A file filed under the wrong type (#3025).",
			"content_base64": base64.StdEncoding.EncodeToString([]byte(body)), "content_type": ct,
		})
		ref, id := asString(out["reference"]), asString(out["resource_id"])
		if ref == "" {
			t.Fatalf("create %s: %v", name, out)
		}
		t.Cleanup(func() { _, _, _ = c.callRaw("manage_resource", map[string]any{"action": "delete", "reference": ref}) })
		return ref, id
	}
	svgRef, svgID := create("art.svg", "text/plain", svg3025)
	if typ := typeOf3025(c, svgRef); typ != "text/plain" {
		t.Fatalf("the SVG starts as %q, want text/plain", typ)
	}
	_, before := c.rest(http.MethodGet, "/api/v1/resources/"+svgID+"/versions", http.NoBody)
	c.call("manage_resource", map[string]any{"action": "update", "reference": svgRef, "content_type": "image/svg+xml"})
	status, row := c.rest(http.MethodGet, "/api/v1/resources/"+svgID, http.NoBody)
	if status != http.StatusOK || row["mime_type"] != "image/svg+xml" {
		t.Errorf("the Resources page shows %v (status %d), want image/svg+xml", row["mime_type"], status)
	}
	_, after := c.rest(http.MethodGet, "/api/v1/resources/"+svgID+"/versions", http.NoBody)
	if len(listOf(after, "versions")) != len(listOf(before, "versions")) {
		t.Errorf("a type change wrote a version: %d before, %d after", len(listOf(before, "versions")), len(listOf(after, "versions")))
	}

	pngRef, pngID := create("dot.png", "image/png", png3025)
	res, text, err := c.callRaw("manage_resource", map[string]any{"action": "update", "reference": pngRef, "content_type": "image/svg+xml"})
	if err != nil || !res.IsError {
		t.Errorf("image/svg+xml on a PNG was not refused: %v %s", err, text)
	}
	status, _ = c.rest(http.MethodPatch, "/api/v1/resources/"+pngID, jsonBody(t, map[string]any{"content_type": "image/svg+xml"}))
	if status != http.StatusBadRequest {
		t.Errorf("the Resources page's PATCH answered %d, want 400", status)
	}
	if typ := typeOf3025(c, pngRef); typ != "image/png" {
		t.Errorf("the PNG is now %q", typ)
	}
}

func jsonUnmarshal3025(raw []byte, out *map[string]any) error { return json.Unmarshal(raw, out) }

func jsonString3025(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}
