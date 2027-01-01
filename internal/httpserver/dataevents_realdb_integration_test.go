//go:build integration

package httpserver

// The wiring proof for #2439: the assembled platform on a real Postgres, served
// over HTTP, driven by the MCP client and the portal's own routes. A new
// version of a file starts a run, the run waits for the version to be
// approved, one approval moves on every run that waits, and each reads the
// version approved.

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// objectStore is a bucket store held in memory: enough of its protocol for the
// platform to write, read and delete one object.
type objectStore struct {
	mu   sync.Mutex
	objs map[string][]byte
}

func (o *objectStore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	o.mu.Lock()
	defer o.mu.Unlock()
	body, ok := o.objs[r.URL.Path]
	switch r.Method {
	case http.MethodPut:
		raw, _ := io.ReadAll(r.Body)
		if strings.Contains(r.Header.Get("Content-Encoding"), "aws-chunked") || strings.HasPrefix(r.Header.Get("X-Amz-Content-Sha256"), "STREAMING-") {
			raw = unchunk(raw)
		}
		o.objs[r.URL.Path] = raw
		w.Header().Set("ETag", `"e"`)
	case http.MethodDelete:
		delete(o.objs, r.URL.Path)
		w.WriteHeader(http.StatusNoContent)
	default:
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `<Error><Code>NoSuchKey</Code></Error>`)
			return
		}
		w.Header().Set("ETag", `"e"`)
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
	}
}

// unchunk is a body sent in signed chunks, put back together.
func unchunk(raw []byte) []byte {
	in, out := bufio.NewReader(bytes.NewReader(raw)), []byte{}
	for {
		line, err := in.ReadString('\n')
		if err != nil {
			return out
		}
		size, _, _ := strings.Cut(strings.TrimSpace(line), ";")
		n, err := strconv.ParseInt(size, 16, 64)
		if err != nil || n == 0 {
			return out
		}
		chunk := make([]byte, n)
		_, _ = io.ReadFull(in, chunk)
		out = append(out, chunk...)
		_, _ = in.ReadString('\n')
	}
}

const eventsConfig = `
server: {name: events-it, version: "1"}
database: {dsn: %q, max_open_conns: 10}
semantic: {provider: noop}
query: {provider: noop}
auth:
  browser_session: {enabled: true, signing_key: "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="}
  oidc: {enabled: true, issuer: %q, client_id: platform, client_secret: s, audience: platform, role_claim_path: roles}
personas:
  admin: {display_name: Administrator, roles: [admin], tools: {allow: ["*"]}, connections: {allow: ["*"]}}
  analyst: {display_name: Analyst, roles: [analyst], tools: {allow: ["*"]}, connections: {allow: ["*"]}}
  operations: {display_name: Operations, roles: [operations], tools: {allow: ["*"]}, connections: {allow: ["*"]}}
  client: {display_name: Client, roles: [client], external: true}
toolkits:
  s3:
    enabled: true
    instances:
      store: {enabled: true, endpoint: %q, region: us-east-1, access_key_id: k, secret_access_key: s, use_path_style: true}
portal: {enabled: true, s3_connection: store, s3_bucket: portal-assets, public_base_url: "https://portal.example.com"}
resources: {managed: {enabled: true, s3_connection: store, s3_bucket: managed-resources, max_versions: 3}}
admin: {enabled: true, persona: admin}
`

// deployment is the platform serving, and its people signed in.
type deployment struct {
	t                    *testing.T
	base                 string
	db                   *sql.DB
	sam, dana, kim, root *person
	tokens               map[string]string
}

type person struct {
	d       *deployment
	key     string
	session *mcp.ClientSession
	sid     string
}

type bearer struct{ key string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.key)
	return http.DefaultTransport.RoundTrip(r)
}

func deploy(t *testing.T) *deployment {
	t.Helper()
	db, dsn := testdb.NewWithDSN(t)
	objects := httptest.NewServer(&objectStore{objs: map[string][]byte{}})
	t.Cleanup(objects.Close)
	// An approver is a person, and a key is not one (#3486).
	issuer, tokens := signIns{
		"sam":  signedIn("sub-sam", "sam@example.com", "analyst", true),
		"dana": signedIn("sub-dana", "dana@example.com", "operations", true),
		"kim":  signedIn("sub-kim", "kim@example.com", "analyst", true),
		"root": signedIn("sub-root", "root@example.com", "admin", true),
		"cleo": signedIn("sub-cleo", "cleo@example.com", "client", true),
	}.tokens(t)
	cfg, err := platform.LoadConfigFromBytes(fmt.Appendf(nil, eventsConfig, dsn, issuer, objects.URL))
	require.NoError(t, err)
	p, err := platform.New(platform.WithConfig(cfg))
	require.NoError(t, err)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	address := l.Addr().String()
	require.NoError(t, l.Close())

	ctx, cancel := context.WithCancel(context.Background())
	require.NoError(t, p.Start(ctx))
	require.NoError(t, p.WireRuntime(platform.RuntimeConfig{Transport: "http", Address: address}))
	served := make(chan struct{})
	go func() { defer close(served); _ = Serve(ctx, p.MCPServer(), p, address) }()
	t.Cleanup(func() { cancel(); <-served; _ = p.Stop(context.Background()); _ = p.Close() })

	d := &deployment{t: t, base: "http://" + address, db: db, tokens: tokens}
	require.Eventually(t, func() bool {
		res, err := http.Get(d.base + "/readyz") //nolint:noctx // polled to a bound
		if err != nil {
			return false
		}
		_ = res.Body.Close()
		return res.StatusCode == http.StatusOK
	}, 20*time.Second, 50*time.Millisecond)
	d.sam, d.dana, d.kim, d.root = d.person(tokens["sam"]), d.person(tokens["dana"]), d.person(tokens["kim"]), d.person(tokens["root"])
	return d
}

func (d *deployment) person(key string) *person {
	d.t.Helper()
	c := mcp.NewClient(&mcp.Implementation{Name: "it", Version: "1"}, nil)
	s, err := c.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: d.base, HTTPClient: &http.Client{Transport: bearer{key}}}, nil)
	require.NoError(d.t, err)
	d.t.Cleanup(func() { _ = s.Close() })
	p := &person{d: d, key: key, session: s}
	p.sid, _ = p.call("platform_info", nil)["session_id"].(string)
	require.NotEmpty(d.t, p.sid)
	return p
}

// try makes a tool call and answers what it said, and whether it was refused.
func (p *person) try(tool string, args map[string]any) (map[string]any, string) {
	p.d.t.Helper()
	if args == nil {
		args = map[string]any{}
	}
	if p.sid != "" {
		args["session_id"] = p.sid
	}
	res, err := p.session.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	require.NoError(p.d.t, err)
	text := ""
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			text += tc.Text
		}
	}
	if res.IsError {
		return nil, text
	}
	out, ok := res.StructuredContent.(map[string]any)
	if !ok {
		out = map[string]any{}
		_ = json.Unmarshal([]byte(text), &out)
	}
	return out, ""
}

func (p *person) call(tool string, args map[string]any) map[string]any {
	p.d.t.Helper()
	out, refused := p.try(tool, args)
	require.Empty(p.d.t, refused, tool)
	return out
}

func (p *person) get(path string) (int, map[string]any) { return p.http(http.MethodGet, path, nil) }

func (p *person) http(method, path string, body any) (int, map[string]any) {
	p.d.t.Helper()
	raw, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(context.Background(), method, p.d.base+path, bytes.NewReader(raw))
	require.NoError(p.d.t, err)
	req.Header.Set("Content-Type", "application/json")
	res, err := (&http.Client{Transport: bearer{p.key}}).Do(req)
	require.NoError(p.d.t, err)
	defer func() { _ = res.Body.Close() }()
	out := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

// file stores a resource and answers its reference.
func (p *person) file(name, content string) string {
	p.d.t.Helper()
	out := p.call("manage_resource", map[string]any{
		"action": "create", "filename": name, "display_name": name, "path": "data", "description": "Locations",
		"content": content, "content_type": "text/csv",
	})
	ref, _ := out["reference"].(string)
	require.NotEmpty(p.d.t, ref, out)
	return ref
}

// upload saves the next version of a file.
func (p *person) upload(ref, content string) {
	p.d.t.Helper()
	p.call("manage_resource", map[string]any{"action": "replace_content", "reference": ref, "content": content, "change_summary": "More locations"})
}

const syncScript = `def main():
    """Publishes a file's rows once somebody has approved them."""
    ref = "%[1]s"
    n = platform.require_approved(ref, approvers = ["dana@example.com"])
    f = platform.read_resource(ref)
    platform.result({"version": n, "text": f.text, "data": (run.data or {}).get("version")})

def test_main():
    """The result carries the version and what it holds."""
    testing.answer("approval.require", {}, {"version": 4})
    testing.answer("resource.read", {}, {"uri": "mcp://user/sam/data/a.csv", "content_type": "text/csv", "size": 1, "sha256": "x", "content": "eA=="})
    main()
    assert.eq(testing.outputs().result, {"version": 4, "text": "x", "data": None})
`

func (p *person) script(name, source string) {
	p.d.t.Helper()
	out := p.call("manage_script", map[string]any{"command": "create", "name": name, "description": "Publishes locations", "source": source})
	require.Equal(p.d.t, "created", out["status"], out)
}

// run starts a run and answers it once it has ended or waits.
func (p *person) run(name string) map[string]any {
	p.d.t.Helper()
	return p.call("run_script", map[string]any{"name": name, "wait_seconds": 60})
}

// decide decides the request a run waits on.
func (p *person) decide(run map[string]any, decision string) (refused string) {
	p.d.t.Helper()
	_, refused = p.try("manage_approval", map[string]any{"command": "decide", "id": run["request_id"], "decision": decision})
	return refused
}

// goesOn is the run an approval started in place of run, once it has ended.
func (p *person) goesOn(name string, run map[string]any) map[string]any {
	p.d.t.Helper()
	var next map[string]any
	p.runs(name, func(rs []map[string]any) bool {
		for _, r := range rs {
			if r["continues_run_id"] == run["run_id"] && r["finished_at"] != nil {
				next = r
				return true
			}
		}
		return false
	})
	return p.call("manage_script", map[string]any{"command": "get_run", "run_id": next["run_id"]})
}

// runs are a script's runs, newest first, once done says so.
func (p *person) runs(name string, done func([]map[string]any) bool) []map[string]any {
	p.d.t.Helper()
	var got []map[string]any
	require.Eventually(p.d.t, func() bool {
		got = nil
		list, _ := p.call("manage_script", map[string]any{"command": "runs", "name": name})["runs"].([]any)
		for _, r := range list {
			m, _ := r.(map[string]any)
			got = append(got, m)
		}
		return done(got)
	}, 60*time.Second, 200*time.Millisecond, "runs of %s", name)
	return got
}

func withStatus(runs []map[string]any, status string) (out []map[string]any) {
	for _, r := range runs {
		if r["status"] == status {
			out = append(out, r)
		}
	}
	return out
}

func (d *deployment) count(query string, args ...any) (n int) {
	d.t.Helper()
	require.NoError(d.t, d.db.QueryRow(query, args...).Scan(&n))
	return n
}

// TestRealDB_ANewVersionWaitsForItsApproval is #2439 end to end.
func TestRealDB_ANewVersionWaitsForItsApproval(t *testing.T) {
	d := deploy(t)
	ref := d.sam.file("locations.csv", "one")
	d.sam.script("sync-locations", fmt.Sprintf(syncScript, ref))
	set := d.sam.call("manage_script", map[string]any{"command": "handler_set", "name": "sync-locations", "kind": "data", "file": ref, "approvers": []any{"dana@example.com"}})
	h, _ := set["handler"].(map[string]any)
	if h == nil {
		h = set
	}
	assert.Equal(t, "locations.csv", h["file_name"], set)

	_, refused := d.kim.try("manage_script", map[string]any{"command": "handler_set", "name": "sync-locations", "kind": "data", "file": ref})
	assert.NotEmpty(t, refused)

	d.sam.upload(ref, "two")
	waiting := d.sam.runs("sync-locations", func(rs []map[string]any) bool { return len(withStatus(rs, "waiting")) == 1 })
	require.Len(t, waiting, 1)
	files, _ := waiting[0]["files"].([]any)
	require.Len(t, files, 1, waiting[0])
	assert.Equal(t, map[string]any{"name": "locations.csv", "reference": ref, "version": 2.0, "approved": false}, files[0])
	// Two more runs of it, and still one request, and one notice of it.
	for range 2 {
		out := d.sam.run("sync-locations")
		assert.Equal(t, "waiting", out["status"], out)
	}
	list := d.dana.call("manage_approval", map[string]any{"command": "list"})
	asked, _ := list["requests"].([]any)
	require.Len(t, asked, 1, list)
	req, _ := asked[0].(map[string]any)
	id, _ := req["id"].(string)
	assert.Equal(t, 1, d.count(`SELECT COUNT(*) FROM approval_requests WHERE subject_kind = 'file_version'`))
	assert.Equal(t, 1, d.count(`SELECT COUNT(*) FROM notifications WHERE recipient = 'dana@example.com'`))
	assert.Zero(t, d.count(`SELECT COUNT(*) FROM notifications WHERE recipient <> 'dana@example.com'`), "nobody else is told")
	var payload string
	require.NoError(t, d.db.QueryRow(`SELECT category || payload::text FROM notifications`).Scan(&payload))
	assert.Contains(t, payload, "version 2 of locations.csv")
	assert.Contains(t, payload, "https://portal.example.com/portal/approvals/"+id)

	// Newer versions arrive, past what the file keeps.
	d.sam.upload(ref, "three")
	d.sam.upload(ref, "four")
	d.sam.upload(ref, "five")

	// Sam's own approval is not one, by naming nobody or otherwise.
	_, refused = d.sam.try("manage_approval", map[string]any{"command": "decide", "id": id, "decision": "approve"})
	assert.NotEmpty(t, refused)

	d.dana.call("manage_approval", map[string]any{"command": "decide", "id": id, "decision": "approve", "comment": "ok"})
	done := d.sam.runs("sync-locations", func(rs []map[string]any) bool { return len(withStatus(rs, "succeeded")) == 3 })
	for _, r := range withStatus(done, "succeeded") {
		got := d.sam.call("manage_script", map[string]any{"command": "get_run", "run_id": r["run_id"]})
		res, _ := got["result"].(map[string]any)
		assert.EqualValues(t, 2, res["version"], got)
		assert.Equal(t, "two", res["text"], "the version approved, though newer ones were uploaded")
	}
	assert.Len(t, withStatus(done, "approved"), 3)

	// Each version uploaded since started a run too, though the file keeps three,
	// and each waits for an approval of its own.
	later := withStatus(d.sam.runs("sync-locations", func(rs []map[string]any) bool { return len(withStatus(rs, "waiting")) == 3 }), "waiting")
	var versions []any
	for _, r := range later {
		data, _ := r["data"].(map[string]any)
		versions = append(versions, data["version"])
	}
	assert.ElementsMatch(t, []any{3.0, 4.0, 5.0}, versions)
	out := d.sam.run("sync-locations")
	assert.Equal(t, "waiting", out["status"], "version 5 is not covered by version 2's approval: %v", out)

	code, states := d.sam.get("/api/v1/portal/approvals/files?reference=" + ref)
	require.Equal(t, http.StatusOK, code, states)
	first, _ := states["versions"].([]any)[0].(map[string]any)
	assert.Equal(t, []any{5.0, "pending"}, []any{first["version"], first["status"]})
	code, _ = d.kim.get("/api/v1/portal/approvals/files?reference=" + ref)
	assert.Equal(t, http.StatusNotFound, code)
}

// scripted is a script whose test answers what it asks and stops there: the
// criteria are what the platform does with it.
func scripted(body string) string {
	return "def main():\n    \"\"\"Reads a file once it is approved.\"\"\"\n    ref = run.params[\"ref\"]\n" + body
}

// saved saves a script that reads the file named by its parameter ref.
func (d *deployment) saved(p *person, name, body string) {
	d.t.Helper()
	d.script(p, name, `[{"name":"ref","type":"string","required":true,"description":"The file."}]`, scripted(body))
}

// script saves source without the tests a save asks for, which the platform's
// own save gate holds to elsewhere.
func (d *deployment) script(p *person, name, params, source string) {
	d.t.Helper()
	p.script(name, fmt.Sprintf(syncScript, "mcp:resource:none"))
	_, err := d.db.Exec(`UPDATE scripts SET source_code = $2, params = $3 WHERE name = $1`, name, source, params)
	require.NoError(d.t, err)
	_, err = d.db.Exec(`UPDATE script_versions v SET source_code = s.source_code, params = s.params FROM scripts s WHERE s.id = v.script_id AND s.name = $1`, name)
	require.NoError(d.t, err)
}

func (p *person) with(name, ref, want string) map[string]any {
	p.d.t.Helper()
	out := p.call("run_script", map[string]any{"name": name, "wait_seconds": 60, "args": map[string]any{"ref": ref}})
	require.Equal(p.d.t, want, out["status"], "%v", out)
	return out
}

// TestRealDB_WhatAnApprovalNeverDoes holds each "never" of #2439 through the
// assembled platform.
func TestRealDB_WhatAnApprovalNeverDoes(t *testing.T) {
	d := deploy(t)
	requests := func() int {
		return d.count(`SELECT COUNT(*) FROM approval_requests WHERE subject_kind = 'file_version'`)
	}

	t.Run("a script's owner approves nothing for themselves", func(t *testing.T) {
		ref := d.sam.file("own.csv", "one")
		d.saved(d.sam, "own", `    platform.result(platform.require_approved(ref, approvers = ["sam@example.com"]))
`)
		run := d.sam.with("own", ref, "waiting")
		assert.Contains(t, d.sam.decide(run, "approve"), "your automation needs this version")
		assert.NotEmpty(t, d.dana.decide(run, "approve"), "nor does somebody nobody named")
		assert.Empty(t, d.root.decide(run, "approve"))
		assert.EqualValues(t, 1, d.sam.goesOn("own", run)["result"])
	})
	t.Run("an administrator approves for their own script", func(t *testing.T) {
		ref := d.root.file("root.csv", "one")
		d.saved(d.root, "root-own", `    platform.result(platform.require_approved(ref, approvers = ["root@example.com"]))
`)
		run := d.root.with("root-own", ref, "waiting")
		assert.Empty(t, d.root.decide(run, "approve"))
		assert.EqualValues(t, 1, d.root.goesOn("root-own", run)["result"])
	})
	t.Run("nobody reads a file they could not", func(t *testing.T) {
		ref := d.sam.file("private.csv", "one")
		before := requests()
		d.saved(d.kim, "peek", `    platform.require_approved(ref, approvers = ["dana@example.com"])
    platform.result(platform.read_resource(ref).text)
`)
		theirs := d.kim.with("peek", ref, "failed")
		none := d.kim.with("peek", "mcp:resource:00000000000000000000000000000000", "failed")
		assert.Equal(t, strings.ReplaceAll(fmt.Sprint(theirs["error"]), ref, "X"),
			strings.ReplaceAll(fmt.Sprint(none["error"]), "mcp:resource:00000000000000000000000000000000", "X"), "told the same of one that is not there")
		assert.Equal(t, before, requests(), "and nobody is asked")

		d.saved(d.sam, "private", `    platform.result(platform.require_approved(ref, approvers = ["dana@example.com"]))
`)
		run := d.sam.with("private", ref, "waiting")
		assert.Empty(t, d.dana.decide(run, "approve"))
		_, refused := d.dana.try("manage_resource", map[string]any{"action": "get", "reference": ref})
		got, _ := d.dana.try("manage_resource", map[string]any{"action": "get", "reference": ref})
		assert.True(t, refused != "" || got["found"] == false, "approving opens nothing: %v", got)
		code, _ := d.dana.get("/api/v1/portal/approvals/files?reference=" + ref)
		assert.Equal(t, http.StatusNotFound, code)
	})
	t.Run("a run reads nothing newer than what was approved", func(t *testing.T) {
		ref := d.sam.file("held.csv", "one")
		d.saved(d.sam, "held", `    n = platform.require_approved(ref, approvers = ["dana@example.com"])
    same = platform.read_resource(ref, version = n).text
    older = platform.read_resource(ref, version = 1).text
    listed = platform.call("manage_resource", {"action": "get", "reference": ref})
    link = platform.call("manage_resource", {"action": "download_link", "reference": ref, "expires": "6h"})
    platform.result({"n": n, "text": platform.read_resource(ref).text, "same": same, "older": older, "listed": listed["resource"]["size_bytes"], "link": link["url"]})
`)
		d.saved(d.sam, "past", `    platform.require_approved(ref, approvers = ["dana@example.com"])
    platform.result(platform.read_resource(ref, version = 3).text)
`)
		d.sam.upload(ref, "two")
		held, past := d.sam.with("held", ref, "waiting"), d.sam.with("past", ref, "waiting")
		assert.Equal(t, held["request_id"], past["request_id"], "two scripts that ask the same people ask once")
		d.sam.upload(ref, "three!")
		assert.Empty(t, d.dana.decide(held, "approve"))
		got := d.sam.goesOn("held", held)
		result, _ := got["result"].(map[string]any)
		link, _ := result["link"].(string)
		delete(result, "link")
		assert.Equal(t, map[string]any{"n": 2.0, "text": "two", "same": "two", "older": "one", "listed": 3.0}, result, "%v", got)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, d.base+strings.TrimPrefix(link, "https://portal.example.com"), nil)
		require.NoError(t, err)
		res, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		body, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		assert.Equal(t, "two", string(body), "nor does a service it hands the file to")
		over := d.sam.goesOn("past", past)
		assert.Equal(t, "failed", over["status"], "%v", over)
		assert.Contains(t, fmt.Sprint(over["error"]), "the run cannot read version 3 of ")
		assert.NotContains(t, fmt.Sprint(over), "three!")
	})
	t.Run("a script asks before it writes", func(t *testing.T) {
		ref := d.sam.file("first.csv", "one")
		before := requests()
		d.saved(d.sam, "writes-first", `    platform.export("rows", [{"a": 1}], format = "csv")
    platform.require_approved(ref, approvers = ["dana@example.com"])
`)
		run := d.sam.with("writes-first", ref, "failed")
		assert.Contains(t, fmt.Sprint(run["error"]), "before")
		assert.Equal(t, before, requests())
	})
	t.Run("a declined version is not asked about again", func(t *testing.T) {
		ref := d.sam.file("bad.csv", "one")
		d.saved(d.sam, "declined", `    platform.result(platform.require_approved(ref, approvers = ["operations"]))
`)
		run := d.sam.with("declined", ref, "waiting")
		assert.Empty(t, d.dana.decide(run, "deny"), "a persona named is its people")
		d.sam.runs("declined", func(rs []map[string]any) bool { return len(withStatus(rs, "declined")) == 1 })
		again := d.sam.with("declined", ref, "failed")
		assert.Contains(t, fmt.Sprint(again["error"]), "was declined by dana@example.com")
		d.sam.upload(ref, "two")
		next := d.sam.with("declined", ref, "waiting")
		assert.NotEqual(t, run["request_id"], next["request_id"])
	})
	t.Run("a table is not approved", func(t *testing.T) {
		d.saved(d.sam, "table", `    platform.require_approved(ref)
`)
		run := d.sam.with("table", "mcp:table:t1", "failed")
		assert.Contains(t, fmt.Sprint(run["error"]), "the file it was made from")
	})
	t.Run("a draft goes on and says it would wait", func(t *testing.T) {
		ref := d.sam.file("draft.csv", "one")
		before := requests()
		out := d.sam.call("manage_script", map[string]any{
			"command": "run_draft", "name": "drafted", "args": map[string]any{"ref": ref},
			"params": []any{map[string]any{"name": "ref", "type": "string", "required": true, "description": "The file."}},
			"source": scripted("    platform.result(platform.require_approved(ref))\n"),
		})
		assert.Equal(t, "succeeded", out["status"], out)
		assert.Contains(t, fmt.Sprint(out["log"]), "a saved run would stop here and wait")
		assert.Equal(t, before, requests())
	})
}

// TestRealDB_AHandlersOwnRunStartsItNoMore runs a script that saves the file
// it watches: once, though it saves a version each time (#2439).
func TestRealDB_AHandlersOwnRunStartsItNoMore(t *testing.T) {
	d := deploy(t)
	ref := d.sam.file("tidy.csv", "one")
	d.sam.script("beside", fmt.Sprintf(syncScript, ref))
	d.script(d.sam, "tidy", `[]`, fmt.Sprintf(`def main():
    """Tidies the file it watches."""
    platform.call("manage_resource", {"action": "replace_content", "reference": "%s", "content": "tidied " + str(run.data["version"]), "change_summary": "Tidied"})
`, ref))
	for _, name := range []string{"tidy", "beside"} {
		d.sam.call("manage_script", map[string]any{"command": "handler_set", "name": name, "kind": "data", "file": ref})
	}
	d.sam.upload(ref, "two")
	d.sam.runs("beside", func(rs []map[string]any) bool { return len(rs) == 2 })
	d.sam.upload(ref, "four")
	d.sam.runs("beside", func(rs []map[string]any) bool { return len(rs) == 4 })
	tidied := d.sam.runs("tidy", func(rs []map[string]any) bool { return len(withStatus(rs, "succeeded")) == 2 })
	assert.Len(t, tidied, 2, "versions 2 and 4, which Sam saved, and neither 3 nor 5, which it saved")

	_, refused := d.kim.try("manage_script", map[string]any{"command": "handler_list", "name": "tidy"})
	assert.NotContains(t, refused, "tidy.csv")
}

const mailSpec = `
openapi: 3.0.3
info: {title: Mailing, version: "1"}
paths:
  /members:
    post:
      operationId: addMembers
      summary: Add people to a list
      requestBody: {content: {application/json: {schema: {type: object}}}}
      responses: {"200": {description: ok}}
  /letter:
    post:
      operationId: sendLetter
      summary: Send the letter itself
      requestBody: {content: {text/markdown: {schema: {type: string}}}}
      responses: {"200": {description: ok}}
`

// TestRealDB_AVersionThenAPlan runs a script a policy plans and that asks for
// an approved version of an asset: it waits once for each, sends nothing
// before both, and sends what the approved version holds.
func TestRealDB_AVersionThenAPlan(t *testing.T) {
	d := deploy(t)
	var mu sync.Mutex
	var sent []string
	mail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		sent = append(sent, string(body))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok": true}`)
	}))
	t.Cleanup(mail.Close)
	arrived := func() []string { mu.Lock(); defer mu.Unlock(); return append([]string{}, sent...) }
	for _, req := range []struct {
		method, path string
		body         map[string]any
	}{
		{http.MethodPost, "/api/v1/admin/api-catalogs", map[string]any{"id": "mail", "name": "mail", "display_name": "Mail", "description": "Mail."}},
		{http.MethodPut, "/api/v1/admin/api-catalogs/mail/specs/mail", map[string]any{"source_kind": "inline", "content": mailSpec}},
		{http.MethodPut, "/api/v1/admin/connection-instances/api/mail", map[string]any{"description": "Mail", "config": map[string]any{
			"connection_name": "mail", "base_url": mail.URL, "auth_mode": "none", "catalog_id": "mail", "allow_private_networks": true, "allow_plaintext_http": true,
		}}},
	} {
		code, out := d.root.http(req.method, req.path, req.body)
		require.Less(t, code, 300, "%s: %v", req.path, out)
	}

	saved := d.sam.call("save_asset", map[string]any{"name": "People", "content": "ann", "content_type": "text/markdown", "description": "Who to write to", "purpose": "Keeping the list of people to write to for the spring mailing."})
	id, _ := saved["asset_id"].(string)
	require.NotEmpty(t, id, saved)
	ref := "mcp:asset:" + id
	d.saved(d.sam, "write-to", `    n = platform.require_approved(ref, approvers = ["dana@example.com"])
    who = platform.call("manage_asset", {"action": "get_content", "asset_id": ref.split(":")[2]})
    platform.call("api_invoke_endpoint", {"connection": "mail", "operation_id": "addMembers", "body": {"members": [str(who["content"]).strip()] * 3}, "purpose": "Writes to people."})
    platform.call("api_invoke_endpoint", {"connection": "mail", "operation_id": "sendLetter", "body_ref": ref, "purpose": "Sends the file itself."})
    platform.result(n)
`)
	d.script(d.root, "limit", `[{"name":"call","type":"object","required":true,"description":"The call."}]`, `def decide(call):
    """Holds a caller past two people."""
    if platform.count(call["user"], "1h", call["items"]) > 2:
        return platform.require_approval(["administrators"], "More than two people.")
    return platform.allow()
`)
	d.root.call("manage_script", map[string]any{
		"command": "handler_set", "name": "limit", "kind": "policy", "connection": "mail", "operations": []any{"addMembers"}, "items_path": "members", "plan": true, "everyone": true,
	})

	d.sam.call("manage_asset", map[string]any{"action": "update", "asset_id": id, "content": "bob", "change_summary": "Bob", "purpose": "Writing to Bob rather than Ann from now on."})
	first := d.sam.with("write-to", ref, "waiting")
	assert.Equal(t, []any{map[string]any{"name": "People", "reference": ref, "version": 2.0, "approved": false}}, first["files"], "an asset is called what its page calls it")
	d.sam.call("manage_asset", map[string]any{"action": "update", "asset_id": id, "content": "eve", "change_summary": "Eve", "purpose": "Writing to Eve rather than Bob from now on."})
	assert.Empty(t, d.dana.decide(first, "approve"))
	second := d.sam.runs("write-to", func(rs []map[string]any) bool {
		return len(withStatus(rs, "waiting")) == 1 && len(withStatus(rs, "approved")) == 1
	})
	planned := withStatus(second, "waiting")[0]
	assert.Equal(t, first["run_id"], planned["continues_run_id"])
	assert.NotEqual(t, first["request_id"], planned["request_id"])
	assert.Empty(t, arrived(), "nothing is sent before both")
	assert.NotEmpty(t, d.dana.decide(planned, "approve"), "approving the version approves no plan")
	assert.Empty(t, d.root.decide(planned, "approve"))
	last := d.sam.goesOn("write-to", planned)
	require.Equal(t, "succeeded", last["status"], "%v", last)
	got := arrived()
	require.Len(t, got, 2)
	assert.Contains(t, got[0], "bob")
	assert.Equal(t, "bob", got[1], "the file a call names is the version approved too")
	assert.NotContains(t, got[0], "eve")
}
