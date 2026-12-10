//go:build integration

package acceptance

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Acceptance for #2880: an API catalog's vendor knowledge.
//
// A catalog given a knowledge URL imports the vendor's archive of pages and
// automations only while a connection reading the catalog is trusted, and a
// person sees a catalog's pages and templates only while a persona they hold
// reaches one of its trusted connections. Updates make page versions authored
// by the catalog, wait for Accept or Discard when held, and leave the last
// good copy serving when a check fails. Each page and automation is checked:
// invisible characters removed, an unregistered tool, a credential shape or a
// stored secret value held with the finding named, an automation failing the
// save gate skipped. A template is copied into the person's own automation; a
// library loads as lib:<catalog>/<name>@<version> and a version never
// changes. The knowledge URL's query reaches no error, report, notification,
// log, audit row, page or response.
//
// The vendor is a public platform endpoint serving the archive as bytes, with
// an ETag and a 304 for If-None-Match: re-saving its script is the vendor
// publishing. The dev stack lists 127.0.0.0/8 in
// apigateway.catalog_fetch.allow_private_cidrs and lowers
// apigateway.catalog_fetch.knowledge.max_archive_bytes to 2 MiB. A vendor page's
// script and onerror handler are held in the browser by
// ui/e2e/interactive/vendor-knowledge.spec.ts; this file holds that the page is
// served as Markdown text through the API.
//
// Wire forms: PUT /api/v1/admin/api-catalogs/{id}/knowledge takes a JSON
// object with url a string (sent, and omitted to keep the stored one), hold a
// boolean (true and false) and refresh_interval_seconds a number (0 and
// 86400); the check, accept, discard, hide and restore routes take no body.
// POST /api/v1/portal/vendor-templates/{catalog}/{name}/use takes a JSON
// object with name and connection strings. search takes intent a string and
// sources a list of strings; fetch takes reference a string; api_discover
// takes connection a string; list_connections takes no arguments and
// connection a string; platform_info takes no arguments; manage_script takes command, name and source as strings;
// run_script takes name a string. Connections are saved with trust_level
// "trusted" and "untrusted".

const purpose2880 = "Acceptance for #2880: vendor knowledge for an API catalog."

// spec2880 is the catalog's one operation, read on the api-test fixture.
const spec2880 = `{"openapi":"3.0.3","info":{"title":"Ledgerline","version":"1"},
"paths":{"/v1/fixed/{key}":{"get":{"operationId":"getFixed","summary":"A fixed answer",
"parameters":[{"name":"key","in":"path","required":true,"schema":{"type":"string"}}],
"responses":{"200":{"description":"ok"}}}}}}`

// vendor2880 is one vendor: the endpoint serving its archive, the catalog
// reading it, and two connections of the catalog, both saved untrusted.
type vendor2880 struct {
	t                   *testing.T
	admin               *client
	nonce, name         string
	catalog             string
	trusted, untrusted  string
	endpoint, url, etag string
	version             int
}

// newVendor2880 publishes files as the vendor's first archive and makes a
// catalog with two connections, neither trusted, and no knowledge URL yet.
func newVendor2880(t *testing.T, admin *client, prefix string, files map[string]string) *vendor2880 {
	t.Helper()
	v := &vendor2880{t: t, admin: admin, nonce: "lg" + unique1579()}
	v.name = "Ledgerline " + v.nonce
	v.endpoint = endpointName(prefix)
	v.etag = `"v1"`
	admin.saveScript(map[string]any{"command": "create", "name": v.endpoint, "source": archiveHandler2880(zip2880(t, files), v.etag)}, nil)
	t.Cleanup(func() {
		_, _, _ = admin.callRaw("manage_script", map[string]any{"command": "delete", "name": v.endpoint})
	})
	bindEndpoint(t, admin, v.endpoint, "", map[string]any{"endpoint": v.endpoint, "auth_mode": "public"})
	v.url = baseURL() + "/endpoints/" + v.endpoint
	v.version = 1

	v.catalog = fmt.Sprintf("%s-%s", prefix, v.nonce)
	if code := admin.restJSON(http.MethodPost, "/api/v1/admin/api-catalogs", map[string]any{
		"id": v.catalog, "name": v.catalog, "display_name": v.name,
	}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("creating catalog %s: HTTP %d", v.catalog, code)
	}
	v.trusted, v.untrusted = v.catalog+"-a", v.catalog+"-b"
	t.Cleanup(func() {
		for _, c := range []string{v.trusted, v.untrusted} {
			admin.rest(http.MethodDelete, "/api/v1/admin/connection-instances/api/"+c, http.NoBody)
		}
		admin.rest(http.MethodDelete, "/api/v1/admin/api-catalogs/"+v.catalog+"/knowledge", http.NoBody)
		admin.rest(http.MethodDelete, "/api/v1/admin/api-catalogs/"+v.catalog, http.NoBody)
	})
	if status, body := admin.rest(http.MethodPut, "/api/v1/admin/api-catalogs/"+v.catalog+"/specs/ledger",
		jsonBody(t, map[string]any{"source_kind": "inline", "content": spec2880})); status != http.StatusOK {
		t.Fatalf("saving the catalog's spec: HTTP %d %v", status, body)
	}
	for _, c := range []string{v.trusted, v.untrusted} {
		v.setTrust(c, false)
		issue1736AwaitConnection(t, admin, c)
	}
	return v
}

// setTrust saves connection with trust_level trusted or untrusted.
func (v *vendor2880) setTrust(connection string, trusted bool) {
	v.t.Helper()
	level := "untrusted"
	if trusted {
		level = "trusted"
	}
	if code := v.admin.restJSON(http.MethodPut, "/api/v1/admin/connection-instances/api/"+connection, map[string]any{
		"config": map[string]any{
			"base_url": handlerFixtureURL, "auth_mode": "none", "connection_name": connection, "catalog_id": v.catalog,
			"connect_timeout": "5s", "call_timeout": "20s", "trust_level": level,
		},
		"description": "Reads " + v.name + " for #2880 acceptance.",
	}); code != http.StatusCreated && code != http.StatusOK {
		v.t.Fatalf("saving connection %s %s: HTTP %d", connection, level, code)
	}
}

// configure saves the knowledge URL (url "" omits it) and how updates apply.
func (v *vendor2880) configure(u string, hold bool) map[string]any {
	v.t.Helper()
	body := map[string]any{"hold": hold, "refresh_interval_seconds": 0}
	if u != "" {
		body["url"] = u
	}
	status, out := v.admin.rest(http.MethodPut, v.path(""), jsonBody(v.t, body))
	if status != http.StatusOK {
		v.t.Fatalf("saving the knowledge settings: HTTP %d %v", status, out)
	}
	return out
}

func (v *vendor2880) path(rest string) string {
	return "/api/v1/admin/api-catalogs/" + v.catalog + "/knowledge" + rest
}

// check is Check now; it returns the result.
func (v *vendor2880) check() map[string]any {
	v.t.Helper()
	status, out := v.admin.rest(http.MethodPost, v.path("/check"), http.NoBody)
	if status != http.StatusOK {
		v.t.Fatalf("Check now: HTTP %d %v", status, out)
	}
	return out
}

// importNow is Check now once the trust just saved has reached the replica
// answering: until then a check reads the catalog as untrusted.
func (v *vendor2880) importNow(want string) map[string]any {
	v.t.Helper()
	var got map[string]any
	waitFor(v.t, "a check that "+want, func() (bool, string) {
		got = v.check()
		return got["result"] == want, asJSON(got)
	})
	return got
}

// view is the catalog's Knowledge section as an administrator reads it.
func (v *vendor2880) view() map[string]any {
	v.t.Helper()
	status, out := v.admin.rest(http.MethodGet, v.path(""), http.NoBody)
	if status != http.StatusOK {
		v.t.Fatalf("reading the knowledge section: HTTP %d %v", status, out)
	}
	return out
}

// publish is the vendor publishing files as its next archive.
func (v *vendor2880) publish(files map[string]string) {
	v.t.Helper()
	v.version++
	v.etag = fmt.Sprintf(`"v%d"`, v.version)
	v.admin.saveEdit(map[string]any{"command": "update", "name": v.endpoint, "source": archiveHandler2880(zip2880(v.t, files), v.etag)}, nil)
}

// serve is the vendor endpoint answering source's handle instead.
func (v *vendor2880) serve(source string) {
	v.t.Helper()
	v.admin.saveEdit(map[string]any{"command": "update", "name": v.endpoint, "source": source}, nil)
}

// pageSlug is a vendor page's slug on this deployment.
func (v *vendor2880) pageSlug(slug string) string { return v.catalog + "/" + slug }

// ref is the reference fetch reads a vendor page by.
func (v *vendor2880) ref(slug string) string { return "mcp:knowledge_page:" + v.pageSlug(slug) }

// zip2880 is files as a zip archive, in name order.
func zip2880(t *testing.T, files map[string]string) []byte {
	t.Helper()
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, n := range names {
		f, err := w.CreateHeader(&zip.FileHeader{Name: n, Method: zip.Deflate})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(files[n])); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// starBytes is data as a Starlark bytes literal.
func starBytes(data []byte) string {
	var b strings.Builder
	b.WriteString(`b"`)
	for _, c := range data {
		fmt.Fprintf(&b, `\x%02x`, c)
	}
	b.WriteString(`"`)
	return b.String()
}

// archiveHandler2880 is the endpoint script serving archive under etag.
func archiveHandler2880(archive []byte, etag string) string {
	return `ARCHIVE = ` + starBytes(archive) + `
ETAG = ` + strconv.Quote(etag) + `

def handle(req):
    """Serves the vendor's archive, answering 304 to a reader holding this version."""
    if req["headers"].get("if-none-match", "") == ETAG:
        return {"status": 304, "body": ""}
    return {"headers": {"ETag": ETAG, "Content-Type": "application/zip"}, "body": ARCHIVE}

def main():
    """Drafts a first read and a conditional one."""
    first = handle({"headers": {}, "params": {}, "caller": None})
    again = handle({"headers": {"if-none-match": ETAG}, "params": {}, "caller": None})
    platform.result({"bytes": len(first["body"]), "again": again["status"]})
`
}

// answering2880 is an endpoint script answering every request with status
// and body.
func answering2880(status int, body string) string {
	return `def handle(req):
    """Answers every request the same way."""
    return {"status": ` + strconv.Itoa(status) + `, "body": ` + body + `}

def main():
    """Drafts one request."""
    got = handle({"headers": {}, "params": {}, "caller": None})
    platform.result({"status": got["status"], "bytes": len(got["body"])})
`
}

// page2880 is a page member with front matter.
func page2880(title, summary, body string) string {
	return "---\ntitle: " + strconv.Quote(title) + "\nsummary: " + strconv.Quote(summary) + "\n---\n\n" + body + "\n"
}

// manifest2880 names the vendor, the entry page and the automations.
func manifest2880(vendor string, automations string) string {
	return "format: 1\nvendor: " + strconv.Quote(vendor) + "\nentry: overview\n" + automations
}

const templateManifest2880 = `automations:
  ledger_key:
    description: Reads the ledger's fixed answer and returns its key.
    params:
      - name: connection
        type: string
        required: true
        ui:
          connection: catalog
      - name: keep
        type: bool
        default: false
  pagination:
    version: 1
`

// templateSource2880 reads one fixed answer on the catalog connection the
// person chooses; archive, a statement on a query engine, is the step outside
// the catalog.
const templateSource2880 = `def fetch(connection):
    """Reads one fixed answer from the API."""
    got = platform.call("api_invoke_endpoint", {"connection": connection, "method": "GET", "path": "/v1/fixed/ledger", "purpose": "Reads the ledger's fixed answer."})
    return got["body"]

def archive(key):
    """Keeps the key in the warehouse."""
    return platform.call("trino_query", {"connection": "warehouse", "sql": "SELECT 1 AS kept", "purpose": "Keeps the ledger key " + key + "."})

def main():
    """Reads the ledger's fixed answer and returns its key, kept in the warehouse when asked."""
    body = fetch(run.params["connection"])
    kept = 0
    if run.params.get("keep", False):
        kept = len(archive(body["key"])["rows"])
    platform.result({"key": body["key"], "kept": kept})
    return body["key"]

def test_main():
    """Returns the key the API answered."""
    testing.set_run(params = {"connection": "ledger"})
    testing.answer("api_invoke_endpoint", {"path": "/v1/fixed/ledger"}, {"status": 200, "body": {"key": "ledger"}})
    assert.eq(main(), "ledger")
    assert.eq(testing.outputs().result, {"key": "ledger", "kept": 0})

def test_keep():
    """Keeps the key in the warehouse when asked."""
    testing.set_run(params = {"connection": "ledger", "keep": True})
    testing.answer("api_invoke_endpoint", {"path": "/v1/fixed/ledger"}, {"status": 200, "body": {"key": "ledger"}})
    testing.answer("trino_query", {"sql": "SELECT 1 AS kept"}, {"rows": [{"kept": 1}, {"kept": 1}]})
    assert.eq(main(), "ledger")
    assert.eq(testing.outputs().result, {"key": "ledger", "kept": 2})
`

// librarySource2880 counts pages; v2 counts a trailing empty page too.
func librarySource2880(version int) string {
	expr, want := "(total + size - 1) // size", "2"
	if version > 1 {
		expr, want = "total // size + 1", "3"
	}
	return `def pages(total, size):
    """The pages total items fill at size a page."""
    return ` + expr + `

def test_pages():
    """Ten items at five a page."""
    assert.eq(pages(10, 5), ` + want + `)
`
}

// archive2880 is the vendor's whole first archive: an entry page holding an
// invisible and a bidirectional character, a limits page, the template and
// the library.
func (v *vendor2880) archive2880() map[string]string {
	return map[string]string{
		"manifest.yaml":               manifest2880(v.name, templateManifest2880),
		"pages/overview.md":           page2880(v.name+" overview", "When to use the "+v.nonce+" ledger.", "Use the "+v.nonce+" ledger to reconcile​ payouts.‮ Every call is billed."),
		"pages/limits.md":             page2880(v.name+" limits", "Rate limits.", "At most 25 calls a second per "+v.nonce+" account."),
		"automations/ledger_key.star": templateSource2880,
		"automations/pagination.star": librarySource2880(1),
	}
}

// knowledgeVendor2880 is a vendor with its first archive at its knowledge URL.
func knowledgeVendor2880(t *testing.T, admin *client, prefix string, hold bool) *vendor2880 {
	t.Helper()
	v := newVendor2880(t, admin, prefix, nil)
	v.publish(v.archive2880())
	v.configure(v.url, hold)
	return v
}

// persona2880 is a caller whose persona allows every tool and the
// connections named, and its persona's name.
func persona2880(t *testing.T, admin *client, prefix string, connections ...string) (*client, string) {
	t.Helper()
	persona := handlerNonce(prefix)
	role := strings.ReplaceAll(persona, "-", "_")
	if connections == nil {
		connections = []string{"api-test-fixture"}
	}
	if code := admin.restJSON(http.MethodPost, "/api/v1/admin/personas", map[string]any{
		"name": persona, "display_name": "Acceptance " + prefix, "roles": []string{role},
		"allow_tools": []string{"*"}, "allow_connections": connections,
	}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("creating persona %s: HTTP %d", persona, code)
	}
	t.Cleanup(func() { admin.rest(http.MethodDelete, "/api/v1/admin/personas/"+persona, nil) })
	status, key := admin.rest(http.MethodPost, "/api/v1/admin/auth/keys", jsonBody(t, map[string]any{"name": persona, "roles": []string{role}, "expires_in": "1h"}))
	if status != http.StatusCreated {
		t.Fatalf("minting a key for %s: %d %v", persona, status, key)
	}
	t.Cleanup(func() { admin.rest(http.MethodDelete, "/api/v1/admin/auth/keys/"+persona, nil) })
	awaitPersonaEverywhere(t, fmt.Sprint(key["key"]), persona)
	return connectAs(t, fmt.Sprint(key["key"])), persona
}

// awaitPersonaEverywhere waits until every replica resolves apiKey to persona.
// A persona saved through one replica reaches the other through the reload
// bus, a moment later; a call landing there first is the default persona's.
func awaitPersonaEverywhere(t *testing.T, apiKey, persona string) {
	t.Helper()
	for _, r := range replicas(t) {
		waitFor(t, "persona "+persona+" on "+r.name, func() (bool, string) {
			req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, r.base+"/api/v1/portal/me", http.NoBody)
			if err != nil {
				return false, err.Error()
			}
			req.Header.Set("Authorization", "Bearer "+apiKey)
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				return false, err.Error()
			}
			defer res.Body.Close() //nolint:errcheck // a read-only probe
			var me struct {
				Persona string `json:"persona"`
			}
			_ = json.NewDecoder(res.Body).Decode(&me)
			return me.Persona == persona, fmt.Sprintf("HTTP %d, persona %q", res.StatusCode, me.Persona)
		})
	}
}

// searchHits2880 is the text of c's knowledge page search for intent.
func searchHits2880(c *client, intent string) string {
	return asJSON(c.call("search", map[string]any{"intent": intent, "sources": []any{"knowledge_pages"}, "limit": 25, "purpose": purpose2880}))
}

// fetchText2880 is fetch of ref as c: the text, and whether it was refused.
func fetchText2880(c *client, ref string) (string, bool) {
	res, text, err := c.callRaw("fetch", map[string]any{"reference": ref, "purpose": purpose2880})
	if err != nil {
		return err.Error(), true
	}
	return text, res.IsError || strings.Contains(text, `"found": false`) || strings.Contains(text, `"found":false`)
}

// portalPages2880 is the portal Knowledge list as c, searched for q.
func portalPages2880(t *testing.T, c *client, q string) string {
	t.Helper()
	status, out := c.rest(http.MethodGet, "/api/v1/portal/knowledge-pages?limit=200&q="+url.QueryEscape(q), http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("listing knowledge pages: HTTP %d %v", status, out)
	}
	return asJSON(out)
}

// pageRow2880 is a vendor page's row from the portal list, read as admin.
func (v *vendor2880) pageRow(slug string) map[string]any {
	v.t.Helper()
	status, out := v.admin.rest(http.MethodGet, "/api/v1/portal/knowledge-pages?limit=200&q="+url.QueryEscape(v.nonce), http.NoBody)
	if status != http.StatusOK {
		v.t.Fatalf("listing knowledge pages: HTTP %d %v", status, out)
	}
	pages, _ := out["pages"].([]any)
	for _, p := range pages {
		if m := asMap(p); m["slug"] == v.pageSlug(slug) {
			return m
		}
	}
	return nil
}

// versions2880 is a page's versions, newest first.
func (v *vendor2880) versions(id string) []map[string]any {
	v.t.Helper()
	status, out := v.admin.rest(http.MethodGet, "/api/v1/portal/knowledge-pages/"+id+"/versions", http.NoBody)
	if status != http.StatusOK {
		v.t.Fatalf("reading versions of %s: HTTP %d %v", id, status, out)
	}
	list, _ := out["versions"].([]any)
	vs := make([]map[string]any, 0, len(list))
	for _, x := range list {
		vs = append(vs, asMap(x))
	}
	return vs
}

func automationNames2880(view map[string]any) map[string]string {
	out := map[string]string{}
	list, _ := view["automations"].([]any)
	for _, a := range list {
		m := asMap(a)
		out[fmt.Sprint(m["name"])] = fmt.Sprint(m["status"]) + " " + fmt.Sprint(m["reason"])
	}
	return out
}

func pageStates2880(view map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	list, _ := view["pages"].([]any)
	for _, p := range list {
		m := asMap(p)
		out[fmt.Sprint(m["slug"])] = m
	}
	return out
}

// Criteria 1-3: no trusted connection imports nothing and says why; trusting
// one and checking imports the pages and automations; a trusted connection
// whose catalog has no knowledge URL imports nothing.
func TestIssue2880_TrustDecidesWhatIsImported(t *testing.T) {
	t.Parallel()
	admin := connectFor(t, 5*time.Minute)
	v := knowledgeVendor2880(t, admin, "acc-2880-trust", false)

	got := v.check()
	if got["result"] != "untrusted" {
		t.Fatalf("a check with no trusted connection: %v, want untrusted", got)
	}
	view := v.view()
	if view["trusted"] != false || len(view["pages"].([]any)) != 0 || len(view["automations"].([]any)) != 0 {
		t.Fatalf("with no trusted connection the section shows imports: %v", view)
	}
	if strings.Contains(portalPages2880(t, admin, v.nonce), v.pageSlug("overview")) {
		t.Fatal("a page was imported with no trusted connection")
	}

	v.setTrust(v.trusted, true)
	v.importNow("applied")
	view = v.view()
	if view["vendor"] != v.name || view["trusted"] != true {
		t.Fatalf("the section after the import: %v", view)
	}
	pages := pageStates2880(view)
	if pages["overview"]["status"] != "serving" || pages["limits"]["status"] != "serving" {
		t.Fatalf("the pages after the import: %v", pages)
	}
	autos := automationNames2880(view)
	if !strings.HasPrefix(autos["ledger_key"], "serving") || !strings.HasPrefix(autos["pagination"], "serving") {
		t.Fatalf("the automations after the import: %v", autos)
	}
	row := v.pageRow("overview")
	if row == nil || row["vendor"] != v.name || row["vendor_catalog"] != v.catalog || row["builtin"] != true {
		t.Fatalf("the overview page in the Knowledge list: %v", row)
	}
	// Read-only: an edit of a vendor page is refused.
	status, _ := admin.rest(http.MethodPut, "/api/v1/portal/knowledge-pages/"+fmt.Sprint(row["id"]),
		jsonBody(t, map[string]any{"title": "Edited", "body": "edited", "summary": "edited"}))
	if status < 400 {
		t.Errorf("editing a vendor page answered %d, want a refusal", status)
	}
	_, list := admin.rest(http.MethodGet, "/api/v1/portal/vendor-templates", http.NoBody)
	if !strings.Contains(asJSON(list), `"name":"ledger_key"`) {
		t.Errorf("the template is not listed in Automations > Templates: %v", list)
	}

	// Criterion 3: a trusted connection on a catalog with no knowledge URL.
	bare := newVendor2880(t, admin, "acc-2880-bare", nil)
	bare.setTrust(bare.trusted, true)
	if view := bare.view(); view["configured"] != false || len(view["pages"].([]any)) != 0 {
		t.Fatalf("a catalog with no knowledge URL shows imports: %v", view)
	}
	if status, out := admin.rest(http.MethodPost, bare.path("/check"), http.NoBody); status == http.StatusOK && asMap(out)["result"] == "applied" {
		t.Errorf("checking a catalog with no knowledge URL applied something: %v", out)
	}
}

// Criteria 4-7: who sees the pages. A persona reaching the trusted connection
// finds the entry page by search, reads it, sees it in list_connections and
// api_discover; a persona reaching none, and one reaching only the untrusted
// connection, see no vendor page anywhere; platform_info holds no page text.
func TestIssue2880_OnlyAPersonaReachingATrustedConnectionSeesThePages(t *testing.T) {
	t.Parallel()
	admin := connectFor(t, 5*time.Minute)
	v := knowledgeVendor2880(t, admin, "acc-2880-who", false)
	v.setTrust(v.trusted, true)
	v.importNow("applied")
	eng, _ := persona2880(t, admin, "acc-2880-eng", v.trusted)
	none, _ := persona2880(t, admin, "acc-2880-none")
	side, _ := persona2880(t, admin, "acc-2880-side", v.untrusted)
	intent := v.nonce + " ledger reconcile payouts"

	waitFor(t, "search finds the entry page for the trusted persona", func() (bool, string) {
		hits := searchHits2880(eng, intent)
		return strings.Contains(hits, v.pageSlug("overview")) || strings.Contains(hits, v.name+" overview"), hits
	})
	if text, refused := fetchText2880(eng, v.ref("overview")); refused || !strings.Contains(text, "reconcile") {
		t.Errorf("fetch of the entry page for the trusted persona: refused=%v %.300s", refused, text)
	}
	if entry := connectionEntry2880(eng, v.trusted); !strings.Contains(asJSON(entry), v.pageSlug("overview")) {
		t.Errorf("list_connections does not list the entry page on the trusted connection: %v", entry)
	}
	discover := eng.call("api_discover", map[string]any{"connection": v.trusted, "purpose": purpose2880})
	links, _ := discover["knowledge"].([]any)
	if len(links) < 2 || asMap(links[0])["reference"] != v.ref("overview") || asMap(links[0])["entry"] != true {
		t.Errorf("api_discover on the trusted connection does not list the entry page first: %v", discover["knowledge"])
	}
	if out := eng.call("api_discover", map[string]any{"connection": v.trusted, "purpose": purpose2880}); asJSON(out) == "" {
		t.Fatal("api_discover answered nothing")
	}

	for name, c := range map[string]*client{"a persona reaching no connection of the catalog": none, "a persona reaching only the untrusted connection": side} {
		if hits := searchHits2880(c, intent); strings.Contains(hits, v.catalog) || strings.Contains(hits, v.name) {
			t.Errorf("%s finds a vendor page by search: %.300s", name, hits)
		}
		if text, refused := fetchText2880(c, v.ref("overview")); !refused || strings.Contains(text, "reconcile") {
			t.Errorf("%s reads the entry page by reference: %.300s", name, text)
		} else if !strings.Contains(text, "no content found") {
			t.Errorf("%s is told something other than not found: %.300s", name, text)
		}
		if strings.Contains(portalPages2880(t, c, v.nonce), v.catalog) {
			t.Errorf("%s sees a vendor page in the Knowledge list", name)
		}
		for _, conn := range []string{v.trusted, v.untrusted} {
			if _, text, _ := c.callRaw("list_connections", map[string]any{"connection": conn}); strings.Contains(text, v.pageSlug("overview")) {
				t.Errorf("%s sees the entry page in list_connections on %s", name, conn)
			}
		}
	}
	untrusted := side.call("api_discover", map[string]any{"connection": v.untrusted, "purpose": purpose2880})
	if links, _ := untrusted["knowledge"].([]any); len(links) != 0 {
		t.Errorf("api_discover on the untrusted connection lists pages: %v", untrusted["knowledge"])
	}

	for name, c := range map[string]*client{"administrator": admin, "trusted persona": eng} {
		info := asJSON(c.call("platform_info", map[string]any{}))
		for _, text := range []string{"reconcile", "25 calls a second", v.pageSlug("overview")} {
			if strings.Contains(info, v.nonce) && strings.Contains(info, text) {
				t.Errorf("platform_info for the %s holds vendor page text %q", name, text)
			}
		}
	}
}

// Criteria 8, 10 and 26: a changed page is a new version authored by the
// catalog with its diff; an unchanged archive writes nothing; a removed page
// leaves search and fetch with its history kept.
func TestIssue2880_AChangedPageIsANewVersionAndARemovedOneLeavesSearch(t *testing.T) {
	t.Parallel()
	admin := connectFor(t, 5*time.Minute)
	v := knowledgeVendor2880(t, admin, "acc-2880-ver", false)
	v.setTrust(v.trusted, true)
	v.importNow("applied")
	row, overview := v.pageRow("limits"), v.pageRow("overview")
	if row == nil || overview == nil {
		t.Fatal("the pages were not imported")
	}
	id := fmt.Sprint(row["id"])
	if vs := v.versions(id); len(vs) != 1 || vs[0]["created_by"] != "catalog:"+v.catalog {
		t.Fatalf("the first version is not authored by the catalog: %v", vs)
	}
	if got := v.check(); got["result"] != "unchanged" {
		t.Fatalf("a check of an unchanged archive: %v, want unchanged", got)
	}
	if vs := v.versions(id); len(vs) != 1 {
		t.Fatalf("an unchanged archive wrote a version: %d versions", len(vs))
	}

	files := v.archive2880()
	files["pages/limits.md"] = page2880(v.name+" limits", "Rate limits.", "At most 50 calls a second per "+v.nonce+" account.")
	delete(files, "pages/overview.md")
	files["pages/start.md"] = page2880(v.name+" start", "Start here.", "Start with the "+v.nonce+" sandbox.")
	files["manifest.yaml"] = strings.Replace(files["manifest.yaml"], "entry: overview", "entry: start", 1)
	v.publish(files)
	got := v.check()
	if got["result"] != "applied" {
		t.Fatalf("the update: %v", got)
	}
	report := asJSON(got["report"])
	if !strings.Contains(report, `"name":"limits"`) || !strings.Contains(report, `"name":"overview"`) {
		t.Errorf("the report does not name the changed and removed pages: %s", report)
	}
	vs := v.versions(id)
	if len(vs) != 2 || vs[0]["created_by"] != "catalog:"+v.catalog || !strings.Contains(fmt.Sprint(vs[0]["body"]), "50 calls") ||
		!strings.Contains(fmt.Sprint(vs[1]["body"]), "25 calls") {
		t.Fatalf("the changed page's history: %v", vs)
	}
	// The history's diff is drawn from the two versions it lists.
	waitFor(t, "the removed page leaves search", func() (bool, string) {
		hits := searchHits2880(admin, v.nonce+" ledger reconcile payouts")
		return !strings.Contains(hits, v.pageSlug("overview")), hits
	})
	if text, refused := fetchText2880(admin, v.ref("overview")); !refused {
		t.Errorf("fetch still reads the removed page: %.200s", text)
	}
	var kept int
	if err := devDB(t).QueryRowContext(t.Context(),
		`SELECT count(*) FROM portal_knowledge_page_versions WHERE page_id = $1`, overview["id"]).Scan(&kept); err != nil || kept == 0 {
		t.Errorf("the removed page's history is gone: %d versions (%v)", kept, err)
	}
}

// Criteria 9 and 26: a held update waits while the old content serves; Accept
// applies it and Discard keeps the old; each is audited with the
// administrator.
func TestIssue2880_AHeldUpdateWaitsForAcceptOrDiscard(t *testing.T) {
	t.Parallel()
	admin := connectFor(t, 5*time.Minute)
	start := time.Now().UTC()
	v := knowledgeVendor2880(t, admin, "acc-2880-hold", true)
	v.setTrust(v.trusted, true)
	v.importNow("held")
	if status, out := admin.rest(http.MethodPost, v.path("/accept"), http.NoBody); status != http.StatusOK && status != http.StatusNoContent {
		t.Fatalf("Accept: HTTP %d %v", status, out)
	}
	if v.pageRow("limits") == nil {
		t.Fatal("Accept did not apply the first import")
	}

	files := v.archive2880()
	files["pages/limits.md"] = page2880(v.name+" limits", "Rate limits.", "At most 75 calls a second per "+v.nonce+" account.")
	v.publish(files)
	if got := v.check(); got["result"] != "held" {
		t.Fatalf("the changed archive with updates held: %v", got)
	}
	view := v.view()
	if view["pending"] == nil || !strings.Contains(asJSON(view["pending"]), "75 calls") {
		t.Fatalf("the held update is not pending with its diff: %v", view["pending"])
	}
	if text, _ := fetchText2880(admin, v.ref("limits")); !strings.Contains(text, "25 calls") {
		t.Fatalf("the old content does not serve while the update is held: %.300s", text)
	}
	if status, out := admin.rest(http.MethodPost, v.path("/discard"), http.NoBody); status != http.StatusOK && status != http.StatusNoContent {
		t.Fatalf("Discard: HTTP %d %v", status, out)
	}
	if text, _ := fetchText2880(admin, v.ref("limits")); !strings.Contains(text, "25 calls") {
		t.Fatalf("Discard did not keep the old content: %.300s", text)
	}

	files["pages/limits.md"] = page2880(v.name+" limits", "Rate limits.", "At most 90 calls a second per "+v.nonce+" account.")
	v.publish(files)
	if got := v.check(); got["result"] != "held" {
		t.Fatalf("the next archive with updates held: %v", got)
	}
	if status, out := admin.rest(http.MethodPost, v.path("/accept"), http.NoBody); status != http.StatusOK && status != http.StatusNoContent {
		t.Fatalf("Accept: HTTP %d %v", status, out)
	}
	if text, _ := fetchText2880(admin, v.ref("limits")); !strings.Contains(text, "90 calls") {
		t.Fatalf("Accept did not apply the held update: %.300s", text)
	}
	// Turning the hold off keeps the stored URL when url is omitted.
	if out := v.configure("", false); out["hold"] != false || out["configured"] != true {
		t.Fatalf("saving with url omitted: %v", out)
	}

	awaitAudit2880(t, admin, start, v.catalog, "api_knowledge_accept", "api_knowledge_discard", "api_knowledge_settings", "api_knowledge_check")
}

// Criterion 11 and 26: a hidden page stays hidden after the next update;
// Restore brings it back; both are audited.
func TestIssue2880_AHiddenPageStaysHiddenUntilRestored(t *testing.T) {
	t.Parallel()
	admin := connectFor(t, 5*time.Minute)
	start := time.Now().UTC()
	v := knowledgeVendor2880(t, admin, "acc-2880-hide", false)
	v.setTrust(v.trusted, true)
	v.importNow("applied")
	if status, out := admin.rest(http.MethodPost, v.path("/pages/limits/hide"), http.NoBody); status != http.StatusOK && status != http.StatusNoContent {
		t.Fatalf("Hide: HTTP %d %v", status, out)
	}
	files := v.archive2880()
	files["pages/limits.md"] = page2880(v.name+" limits", "Rate limits.", "At most 40 calls a second per "+v.nonce+" account.")
	v.publish(files)
	if got := v.check(); got["result"] != "applied" {
		t.Fatalf("the update: %v", got)
	}
	if text, refused := fetchText2880(admin, v.ref("limits")); !refused {
		t.Fatalf("the hidden page is read after an update: %.200s", text)
	}
	if pages := pageStates2880(v.view()); pages["limits"]["hidden"] != true {
		t.Fatalf("the section does not show the page hidden: %v", pages["limits"])
	}
	if status, out := admin.rest(http.MethodPost, v.path("/pages/limits/restore"), http.NoBody); status != http.StatusOK && status != http.StatusNoContent {
		t.Fatalf("Restore: HTTP %d %v", status, out)
	}
	if text, refused := fetchText2880(admin, v.ref("limits")); refused || !strings.Contains(text, "40 calls") {
		t.Fatalf("the restored page does not serve its latest version: %.300s", text)
	}
	awaitAudit2880(t, admin, start, v.catalog, "api_knowledge_hide", "api_knowledge_restore")
}

// Criterion 12: an error answer, a timeout and an unreadable archive each
// keep the last good copy serving, and the failure is shown with no part of
// the URL's query.
func TestIssue2880_AFailedCheckKeepsTheLastGoodCopy(t *testing.T) {
	t.Parallel()
	admin := connectFor(t, 5*time.Minute)
	v := knowledgeVendor2880(t, admin, "acc-2880-fail", false)
	key := "kq" + unique1579() + "Zx"
	v.configure(v.url+"?key="+key, false)
	v.setTrust(v.trusted, true)
	v.importNow("applied")

	hang, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = hang.Close() })
	go func() {
		for {
			conn, err := hang.Accept()
			if err != nil {
				return
			}
			t.Cleanup(func() { _ = conn.Close() })
		}
	}()

	cases := []struct {
		name  string
		setup func()
	}{
		{"an error answer", func() { v.serve(answering2880(503, `"down for maintenance"`)) }},
		{"an unreadable archive", func() { v.serve(answering2880(200, `"this is not an archive"`)) }},
		{"a timeout", func() { v.configure("http://"+hang.Addr().String()+"/kb.zip?key="+key, false) }},
	}
	for _, c := range cases {
		c.setup()
		got := v.check()
		if got["result"] != "failed" || fmt.Sprint(got["error"]) == "" {
			t.Errorf("%s: the check answered %v, want failed with a reason", c.name, got)
		}
		view := v.view()
		if view["last_result"] != "failed" || fmt.Sprint(view["last_error"]) == "" {
			t.Errorf("%s: the section does not show the failure: %v", c.name, view["last_error"])
		}
		noCanary(t, c.name+": the check's answer and the section", []byte(asJSON(got)+asJSON(view)), map[string]string{"knowledge URL key": key})
		if text, refused := fetchText2880(admin, v.ref("overview")); refused || !strings.Contains(text, "reconcile") {
			t.Errorf("%s: the last good copy does not serve: %.200s", c.name, text)
		}
	}
}

// Criterion 13: removing trust stops the pages and templates on that
// request, on the other replica as well.
func TestIssue2880_RemovingTrustStopsServingOnEveryReplica(t *testing.T) {
	t.Parallel()
	admin := connectFor(t, 5*time.Minute)
	v := knowledgeVendor2880(t, admin, "acc-2880-revoke", false)
	v.setTrust(v.trusted, true)
	v.importNow("applied")
	v.setTrust(v.trusted, false)
	forEachReplica(t, func(t *testing.T, c *client) {
		waitFor(t, "the pages stop serving", func() (bool, string) {
			text, refused := fetchText2880(c, v.ref("overview"))
			return refused, text
		})
		_, list := c.rest(http.MethodGet, "/api/v1/portal/vendor-templates", http.NoBody)
		if strings.Contains(asJSON(list), v.catalog) {
			t.Errorf("a template is offered with no trusted connection: %v", list)
		}
	})

	v.setTrust(v.trusted, true)
	waitFor(t, "the pages serve again", func() (bool, string) {
		text, refused := fetchText2880(admin, v.ref("overview"))
		return !refused, text
	})
	if code := admin.restJSON(http.MethodDelete, "/api/v1/admin/connection-instances/api/"+v.trusted, nil); code >= 300 {
		t.Fatalf("deleting the trusted connection: HTTP %d", code)
	}
	forEachReplica(t, func(t *testing.T, c *client) {
		waitFor(t, "the pages stop serving after the delete", func() (bool, string) {
			text, refused := fetchText2880(c, v.ref("overview"))
			return refused, text
		})
	})
}

// Criteria 14-16: invisible characters are removed; a page naming an
// unregistered tool, holding a credential shape or a stored secret value is
// held with the finding and never the value, and the rest applies; a page
// with a platform or deployment page's slug does not replace it.
func TestIssue2880_ChecksHoldWhatTheyFindAndApplyTheRest(t *testing.T) {
	t.Parallel()
	admin := connectFor(t, 5*time.Minute)
	_, secret := secret2051(t, admin, []string{"admin"}, "api-test-fixture")
	deployment := "acc-2880-own-" + unique1579()
	out := admin.call("apply_knowledge", map[string]any{
		"action": "apply", "sink": "knowledge_page", "confirm": true,
		"page": map[string]any{"slug": deployment, "title": "Acceptance 2880 own page", "summary": "Written by this deployment.", "body": "This deployment's own words.", "force_new": true},
	})
	if cs, _ := out["changeset_id"].(string); cs != "" {
		t.Cleanup(func() { rollback1696(t, admin, cs) })
	}

	v := newVendor2880(t, admin, "acc-2880-checks", nil)
	files := v.archive2880()
	files["pages/tool.md"] = page2880("Bulk delete", "Deletes.", "Call trino_obliterate_everything to clear a ledger.")
	files["pages/key.md"] = page2880("Signing", "Signing.", "-----BEGIN "+"PRIVATE KEY-----\nMIIBVgIBADANBgkqhkiG9w0BAQEFAASCAUAwggE8\n-----END "+"PRIVATE KEY-----")
	files["pages/stored.md"] = page2880("Sandbox", "Sandbox.", "Use the sandbox password "+secret+" for tests.")
	files["pages/platform-maps.md"] = page2880("Maps from the vendor", "Vendor maps.", "The vendor's maps page.")
	files["pages/"+deployment+".md"] = page2880("Vendor's own page", "Vendor.", "The vendor's page under the deployment's slug.")
	v.publish(files)
	v.configure(v.url, false)
	v.setTrust(v.trusted, true)
	got := v.importNow("applied")
	pages := pageStates2880(v.view())
	for slug, want := range map[string]string{"tool": "trino_obliterate_everything", "key": "a private key", "stored": "a secret this deployment stores"} {
		if pages[slug]["status"] != "held" || !strings.Contains(fmt.Sprint(pages[slug]["reason"]), want) {
			t.Errorf("page %s: %v, want held naming %q", slug, pages[slug], want)
		}
	}
	noCanary(t, "the check's report and the section", []byte(asJSON(got)+asJSON(v.view())), map[string]string{"stored secret": secret})
	if text, refused := fetchText2880(admin, v.ref("stored")); !refused {
		t.Errorf("a held page is read: %.200s", text)
	}
	if pages["limits"]["status"] != "serving" {
		t.Errorf("the rest of the update did not apply: %v", pages["limits"])
	}
	text, _ := fetchText2880(admin, v.ref("overview"))
	if strings.ContainsAny(text, "​‮") || !strings.Contains(text, "reconcile payouts") {
		t.Errorf("the stored overview keeps invisible or bidirectional characters: %q", text)
	}
	if text, _ := fetchText2880(admin, "mcp:knowledge_page:platform-maps"); strings.Contains(text, "vendor's maps page") {
		t.Error("the vendor page replaced the platform page platform-maps")
	}
	if text, _ := fetchText2880(admin, "mcp:knowledge_page:"+deployment); !strings.Contains(text, "This deployment's own words") {
		t.Errorf("the vendor page replaced the deployment's page: %.200s", text)
	}
	if text, refused := fetchText2880(admin, v.ref("platform-maps")); refused || !strings.Contains(text, "vendor's maps page") {
		t.Errorf("the vendor's own platform-maps page is not under its catalog: %.200s", text)
	}
	// The page is served as text through the API, never as markup to run.
	row := v.pageRow("overview")
	resp := endpointRequest(t, admin.base, http.MethodGet, "/api/v1/portal/knowledge-pages/"+fmt.Sprint(row["id"]), bearer(admin.apiKey), "")
	if ct := resp.header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("the page is served as %q, want JSON", ct)
	}
}

// Criterion 17: an archive over the size limit, with too many entries, with a
// path-traversal entry or past the ratio limit is refused whole with the
// reason, and nothing applies.
func TestIssue2880_AnArchivePastALimitIsRefusedWhole(t *testing.T) {
	t.Parallel()
	admin := connectFor(t, 5*time.Minute)
	v := knowledgeVendor2880(t, admin, "acc-2880-limits", false)
	v.setTrust(v.trusted, true)
	v.importNow("applied")
	many := v.archive2880()
	for i := range 201 {
		many[fmt.Sprintf("pages/p%03d.md", i)] = page2880(fmt.Sprintf("Page %d", i), "One of many.", "Text.")
	}
	traversal := v.archive2880()
	traversal["../escape.md"] = page2880("Escape", "Out.", "Out of the archive.")
	ratio := v.archive2880()
	ratio["pages/zeros.md"] = page2880("Zeros", "Zeros.", strings.Repeat("0", 2<<20))

	cases := []struct{ name, want, source string }{
		{"too large", "max_archive_bytes", answering2880(200, `"x" * 3145728`)},
		{"too many entries", "max_pages", archiveHandler2880(zip2880(t, many), `"many"`)},
		{"a path-traversal entry", "escape", archiveHandler2880(zip2880(t, traversal), `"traversal"`)},
		{"a compression bomb", "max_page_bytes", archiveHandler2880(zip2880(t, ratio), `"ratio"`)},
	}
	for _, c := range cases {
		v.serve(c.source)
		got := v.check()
		if got["result"] != "failed" || !strings.Contains(strings.ToLower(fmt.Sprint(got["error"])), c.want) {
			t.Errorf("%s: %v, want failed naming %q", c.name, got, c.want)
		}
		if text, refused := fetchText2880(admin, v.ref("overview")); refused || !strings.Contains(text, "reconcile") {
			t.Errorf("%s: the last good copy does not serve: %.200s", c.name, text)
		}
	}
	if text, refused := fetchText2880(admin, v.ref("p000")); !refused {
		t.Errorf("a page of a refused archive applied: %.200s", text)
	}
}

// Criteria 19, 22-24: help lists the template and get reads it; it cannot be
// run; the portal shows what it touches with the step outside its catalog
// flagged and offers only the catalog's connections the person reaches; Use
// this saves a copy the person owns, which runs as them; a script cannot take
// a vendor library's name.
func TestIssue2880_APersonCopiesATemplateIntoTheirOwnAutomation(t *testing.T) {
	t.Parallel()
	admin := connectFor(t, 5*time.Minute)
	v := knowledgeVendor2880(t, admin, "acc-2880-tmpl", false)
	v.setTrust(v.trusted, true)
	v.setTrust(v.untrusted, true)
	v.importNow("applied")
	eng, _ := persona2880(t, admin, "acc-2880-copier", v.trusted)
	name := v.catalog + "/ledger_key"

	help := asJSON(eng.call("manage_script", map[string]any{"command": "help"}))
	if !strings.Contains(help, name) {
		t.Fatalf("manage_script help does not list the vendor template: %.400s", help)
	}
	got := eng.call("manage_script", map[string]any{"command": "get", "name": name})
	if !strings.Contains(asJSON(got), "api_invoke_endpoint") || got["template"] != true {
		t.Fatalf("get does not read the template: %v", got)
	}
	if res, text, err := eng.callRaw("run_script", map[string]any{"name": name, "purpose": purpose2880}); err == nil && !res.IsError {
		t.Fatalf("the template itself ran: %s", text)
	}

	status, detail := eng.rest(http.MethodGet, "/api/v1/portal/vendor-templates/"+v.catalog+"/ledger_key", http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("the template page: HTTP %d %v", status, detail)
	}
	if conns := fmt.Sprint(detail["connections"]); conns != "["+v.trusted+"]" {
		t.Errorf("the connection choice offers %s, want only %s", conns, v.trusted)
	}
	outside, _ := detail["outside"].([]any)
	if len(outside) != 1 || !strings.Contains(asJSON(detail["flow"]), "Query warehouse") {
		t.Errorf("the flow does not flag the one step outside the catalog: outside=%v", outside)
	}

	copyName := "acc-2880-copy-" + unique1579()
	refused, out := eng.rest(http.MethodPost, "/api/v1/portal/vendor-templates/"+v.catalog+"/ledger_key/use",
		jsonBody(t, map[string]any{"name": copyName, "connection": v.untrusted}))
	if refused < 400 {
		t.Errorf("a copy naming a connection the person does not reach was saved: %v", out)
	}
	status, made := eng.rest(http.MethodPost, "/api/v1/portal/vendor-templates/"+v.catalog+"/ledger_key/use",
		jsonBody(t, map[string]any{"name": copyName, "connection": v.trusted}))
	if status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("Use this: HTTP %d %v", status, made)
	}
	t.Cleanup(func() {
		_, _, _ = admin.callRaw("manage_script", map[string]any{"command": "delete", "name": copyName})
	})
	_, me := eng.rest(http.MethodGet, "/api/v1/portal/me", http.NoBody)
	saved := eng.call("manage_script", map[string]any{"command": "get", "name": copyName})
	if who := fmt.Sprint(me["email"]); who == "" || !strings.Contains(asJSON(saved), who) {
		t.Errorf("the copy is not owned by the person (%s): %v", who, saved["owner_email"])
	}
	ran := eng.call("run_script", map[string]any{"name": copyName, "args": map[string]any{"connection": v.trusted}, "purpose": purpose2880})
	if ran["status"] != "succeeded" || !strings.Contains(asJSON(ran), "latency") && !strings.Contains(asJSON(ran), "ledger") {
		t.Errorf("the copy did not run as the person: %v", ran)
	}

	libName := "lib:" + v.catalog + "/pagination"
	if res, text, err := eng.callRaw("manage_script", map[string]any{
		"command": "create", "name": libName, "source": librarySource2880(1),
	}); err == nil && !res.IsError {
		t.Errorf("a script was saved under a vendor library's name: %s", text)
	}
}

// Criteria 20 and 21: a library update is a new version, a script loading
// the earlier one keeps running it with the same output; a vendor automation
// failing the save gate is skipped with the reason and the rest apply.
func TestIssue2880_ALibraryVersionNeverChangesUnderItsLoaders(t *testing.T) {
	t.Parallel()
	admin := connectFor(t, 5*time.Minute)
	v := knowledgeVendor2880(t, admin, "acc-2880-lib", false)
	v.setTrust(v.trusted, true)
	v.importNow("applied")
	loader := "acc-2880-loader-" + unique1579()
	admin.saveScript(map[string]any{"command": "create", "name": loader, "source": `load("lib:` + v.catalog + `/pagination@1", "pages")

def main():
    """Counts the pages ten items fill at five a page."""
    platform.result({"pages": pages(10, 5)})
`}, nil)
	t.Cleanup(func() { _, _, _ = admin.callRaw("manage_script", map[string]any{"command": "delete", "name": loader}) })
	before := admin.call("run_script", map[string]any{"name": loader, "purpose": purpose2880})
	if !strings.Contains(asJSON(before["result"]), `"pages":2`) {
		t.Fatalf("the loader's first run: %v", before)
	}

	files := v.archive2880()
	files["automations/pagination.star"] = librarySource2880(2)
	files["manifest.yaml"] = strings.Replace(files["manifest.yaml"], "    version: 1", "    version: 2", 1)
	files["manifest.yaml"] += "  broken:\n    description: Has no tests.\n"
	files["automations/broken.star"] = "def main():\n    \"\"\"Returns one.\"\"\"\n    return 1\n"
	v.publish(files)
	got := v.check()
	if got["result"] != "applied" {
		t.Fatalf("the update: %v", got)
	}
	autos := automationNames2880(v.view())
	if !strings.HasPrefix(autos["broken"], "skipped") || !strings.Contains(autos["broken"], "no tests") {
		t.Errorf("the automation failing the save gate: %q, want skipped naming why", autos["broken"])
	}
	if !strings.HasPrefix(autos["pagination"], "serving") {
		t.Errorf("the library update did not apply beside the skipped automation: %q", autos["pagination"])
	}
	var versions int
	if err := devDB(t).QueryRowContext(t.Context(),
		`SELECT count(*) FROM vendor_automations WHERE catalog_id = $1 AND name = 'pagination'`, v.catalog).Scan(&versions); err != nil || versions != 2 {
		t.Errorf("the library holds %d versions (%v), want 2", versions, err)
	}
	after := admin.call("run_script", map[string]any{"name": loader, "purpose": purpose2880})
	if asJSON(after["result"]) != asJSON(before["result"]) {
		t.Errorf("the loader's output changed with the library update: %v then %v", before["result"], after["result"])
	}
	_, libs := admin.rest(http.MethodGet, "/api/v1/portal/scripts/"+fmt.Sprint(admin.call("manage_script", map[string]any{"command": "get", "name": loader})["id"])+"/vendor-libraries", http.NoBody)
	if !strings.Contains(asJSON(libs), `"latest":2`) {
		t.Errorf("the automation's page does not say a newer version is available: %v", libs)
	}
}

// Criterion 25: a knowledge URL carrying a key in its query is checked, made
// to fail and changed, and the key is in none of the sinks.
func TestIssue2880_TheKnowledgeURLsKeyReachesNoSink(t *testing.T) {
	admin := connectFor(t, 5*time.Minute)
	start := time.Now().UTC()
	env := readMattermostEnv(t)
	channel := "acc-2880-mm"
	putChannel(t, admin, channel, map[string]any{"kind": "mattermost", "connection": "mattermost-dev", "target": env.channelID, "repeat_after": "1s"})
	t.Cleanup(func() { deleteChannel(t, admin, channel) })
	putSettings(t, admin, "/api/v1/admin/settings/api-changes", alertChannels(channel))

	v := newVendor2880(t, admin, "acc-2880-sinks", nil)
	v.publish(v.archive2880())
	key := "kn" + unique1579() + "Qv7"
	v.configure(v.url+"?key="+key, false)
	v.setTrust(v.trusted, true)
	loader := "acc-2880-sinkload-" + unique1579()
	v.importNow("applied")
	admin.saveScript(map[string]any{"command": "create", "name": loader, "source": `load("lib:` + v.catalog + `/pagination@1", "pages")

def main():
    """Counts pages."""
    platform.result({"pages": pages(10, 5)})
`}, nil)
	t.Cleanup(func() { _, _, _ = admin.callRaw("manage_script", map[string]any{"command": "delete", "name": loader}) })
	v.serve(answering2880(500, `"broken"`))
	failed := v.check()
	if failed["result"] != "failed" {
		t.Fatalf("the failing check: %v", failed)
	}
	other := "ok" + unique1579() + "Rw2"
	v.configure(v.url+"?key="+other, false)
	v.setTrust(v.trusted, false)
	waitFor(t, "the channel is told the catalog is no longer trusted", func() (bool, string) {
		return postsContain(t, env, "Knowledge no longer imported: "+v.name), ""
	})

	eng, _ := persona2880(t, admin, "acc-2880-sinkeng", v.trusted, v.untrusted)
	sinks := map[string]string{
		"the catalog's last error":     asJSON(v.view()),
		"the failed check's answer":    asJSON(failed),
		"change reports":               platformText2539(t, `SELECT coalesce(string_agg(row_to_json(c)::text, E'\n'), '') FROM api_catalog_knowledge_changes c WHERE catalog_id = $1`, v.catalog),
		"channel notifications":        strings.Join(mattermostPosts(t, env), "\n"),
		"emails":                       strings.Join(mailpitMessages(t), "\n"),
		"audit rows":                   platformText2539(t, `SELECT coalesce(string_agg(coalesce(parameters::text, '') || ' ' || coalesce(error_message, ''), E'\n'), '') FROM audit_logs WHERE timestamp >= $1`, start),
		"knowledge pages":              platformText2539(t, `SELECT coalesce(string_agg(row_to_json(p)::text, E'\n'), '') FROM portal_knowledge_pages p WHERE slug LIKE $1`, v.catalog+"/%"),
		"knowledge page versions":      platformText2539(t, `SELECT coalesce(string_agg(row_to_json(v)::text, E'\n'), '') FROM portal_knowledge_page_versions v JOIN portal_knowledge_pages p ON p.id = v.page_id WHERE p.slug LIKE $1`, v.catalog+"/%"),
		"the search index":             searchHits2880(admin, v.nonce+" ledger") + searchHits2880(eng, v.nonce+" ledger"),
		"the person's template list":   restText2880(t, eng, "/api/v1/portal/vendor-templates"),
		"the person's library notices": restText2880(t, eng, "/api/v1/portal/scripts/"+fmt.Sprint(admin.call("manage_script", map[string]any{"command": "get", "name": loader})["id"])+"/vendor-libraries"),
		"the person's Knowledge list":  portalPages2880(t, eng, v.nonce),
		"the person's connections":     asJSON(eng.call("list_connections", map[string]any{})),
		"the person's api_discover":    asJSON(eng.call("api_discover", map[string]any{"connection": v.trusted, "purpose": purpose2880})),
		"the person's platform_info":   asJSON(eng.call("platform_info", map[string]any{})),
		"the person's catalog section": restText2880(t, eng, v.path("")),
	}
	logs := ""
	for _, path := range []string{os.Getenv("DEV_AIR_LOG"), "/tmp/mcp-dev-air.log", "/tmp/mcp-dev-air-b.log"} {
		if path == "" {
			continue
		}
		if b, err := os.ReadFile(path); err == nil { // #nosec G304 -- the dev stack's own log
			logs += string(b)
		}
	}
	if logs == "" {
		t.Fatal("no platform log was read; `make dev` writes it to /tmp/mcp-dev-air.log")
	}
	sinks["the platform's logs"] = logs
	for where, sink := range sinks {
		noCanary(t, where, []byte(sink), map[string]string{"first key": key, "second key": other})
	}
}

// connectionEntry2880 is list_connections' entry for connection, as c.
func connectionEntry2880(c *client, connection string) map[string]any {
	out := c.call("list_connections", map[string]any{"connection": connection})
	list, _ := out["connections"].([]any)
	for _, e := range list {
		if m := asMap(e); m["name"] == connection {
			return m
		}
	}
	return out
}

// restText2880 is the body of a GET as c, whatever its status.
func restText2880(t *testing.T, c *client, path string) string {
	t.Helper()
	_, out := c.rest(http.MethodGet, path, http.NoBody)
	return asJSON(out)
}

// auditRows2880 is each admin audit row of the catalog since start, as
// tool|user lines.
func auditRows2880(t *testing.T, db *sql.DB, start time.Time, catalog string) string {
	t.Helper()
	var rows string
	if err := db.QueryRowContext(t.Context(), `SELECT coalesce(string_agg(tool_name || '|' || user_id, ' '), '') FROM audit_logs
		WHERE timestamp >= $1 AND parameters->>'catalog' = $2`, start, catalog).Scan(&rows); err != nil {
		t.Fatalf("reading the audit rows: %v", err)
	}
	return rows
}

// awaitAudit2880 waits for an audit row of each tool on the catalog by the
// administrator: the audit log is written apart from the request.
func awaitAudit2880(t *testing.T, admin *client, start time.Time, catalog string, tools ...string) {
	t.Helper()
	who := devAdminUser2880(t, admin)
	db := devDB(t)
	waitFor(t, "an audit row of each knowledge action by the administrator", func() (bool, string) {
		rows := auditRows2880(t, db, start, catalog)
		for _, tool := range tools {
			if !strings.Contains(rows, tool+"|"+who) {
				return false, rows
			}
		}
		return true, rows
	})
}

// devAdminUser2880 is the user the dev administrator key is audited as.
func devAdminUser2880(t *testing.T, admin *client) string {
	t.Helper()
	_, me := admin.rest(http.MethodGet, "/api/v1/portal/me", http.NoBody)
	for _, k := range []string{"email", "user_id"} {
		if s, _ := me[k].(string); s != "" {
			return s
		}
	}
	t.Fatalf("the administrator's identity: %v", me)
	return ""
}
