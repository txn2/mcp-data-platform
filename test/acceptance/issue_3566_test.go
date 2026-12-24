//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// Acceptance for #3566: a page walk reads its next page from the response field
// the call names, and one that ended beside a field it does not know says so.
//
// The api-test fixture keeps its cursor where the walk already looks, so the
// collections here are a server the test starts, called through the running
// platform's MCP tools and its REST route.
//
// There is nothing to see in the portal: this is an argument of one call.
//
// Wire forms: paginate is an object and its cursor_field, cursor_param and items
// are strings, the one form each admits.

const purpose3566 = "Acceptance #3566: walk a collection whose cursor is in a field of its own."

// cursors3566 are what the second and third page are asked for by. The number
// is past what a float holds exactly.
var cursors3566 = map[string][]any{
	"text":   {"NTA=", "MTAw"},
	"number": {json.Number("9007199254740993"), json.Number("9007199254740995")},
}

// upstream3566 serves three pages of two items, the way to the next in a field
// of each path's own.
type upstream3566 struct {
	mu   sync.Mutex
	sent []string // the after parameter of each request, by path
	url  string
}

func (u *upstream3566) serve(w http.ResponseWriter, r *http.Request) {
	after := r.URL.Query().Get("after")
	u.mu.Lock()
	u.sent = append(u.sent, r.URL.Path+" "+after)
	u.mu.Unlock()

	cursors := cursors3566["text"]
	if r.URL.Path == "/number" {
		cursors = cursors3566["number"]
	}
	page := 0
	for i, cursor := range cursors {
		if after == fmt.Sprint(cursor) {
			page = i + 1
		}
	}
	body := map[string]any{"results": []any{map[string]any{"id": 2*page + 1}, map[string]any{"id": 2*page + 2}}}
	more := page < len(cursors)
	switch {
	case r.URL.Path == "/one":
	case r.URL.Path == "/repeats":
		body["paging"] = map[string]any{"next": map[string]any{"after": cursors[0]}}
	case r.URL.Path == "/elsewhere":
		body["nav"] = map[string]any{"more": "https://elsewhere.example.net/results?after=2"}
	case !more:
	case r.URL.Path == "/top":
		body["continuation"] = cursors[page]
	case r.URL.Path == "/link":
		body["nav"] = map[string]any{"more": fmt.Sprintf("%s/link?after=%v", u.url, cursors[page])}
	default:
		body["paging"] = map[string]any{"next": map[string]any{"after": cursors[page]}}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(body)
}

// received is what each request to path sent as after.
func (u *upstream3566) received(path string) []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	var out []string
	for _, s := range u.sent {
		if after, ok := strings.CutPrefix(s, path+" "); ok {
			out = append(out, after)
		}
	}
	return out
}

func connect3566(t *testing.T, c *client) (*upstream3566, string) {
	t.Helper()
	up := &upstream3566{}
	srv := httptest.NewServer(http.HandlerFunc(up.serve))
	t.Cleanup(srv.Close)
	up.url = srv.URL
	conn := "acc-3566-" + unique1579()
	cfg := fixtureConnectionConfig(conn, "")
	cfg["base_url"] = up.url
	route := "/api/v1/admin/connection-instances/api/" + conn
	if status := c.restJSON(http.MethodPut, route, map[string]any{"config": cfg, "description": "Acceptance #3566"}); !succeeded(status) {
		t.Fatalf("register connection: HTTP %d", status)
	}
	t.Cleanup(func() { c.rest(http.MethodDelete, route, http.NoBody) })
	return up, conn
}

func walk3566(conn, path string, paginate map[string]any) map[string]any {
	paginate["items"] = "results"
	return map[string]any{"connection": conn, "method": "GET", "path": path, "paginate": paginate, "purpose": purpose3566}
}

func assertItems3566(t *testing.T, rows []map[string]any, want int) {
	t.Helper()
	if len(rows) != want {
		t.Fatalf("read %d items; want %d", len(rows), want)
	}
	for i, row := range rows {
		if issue1915Int(row["id"]) != i+1 {
			t.Fatalf("item %d is %v; want each once, in order", i, row["id"])
		}
	}
}

// TestIssue3566_ANamedFieldWalksEveryPage: a nested field, a top-level one, a
// numeric cursor and a link each reach the end, through both tools and the REST
// route, and each cursor is sent back as it was given.
func TestIssue3566_ANamedFieldWalksEveryPage(t *testing.T) {
	c := connect(t)
	up, conn := connect3566(t, c)
	for _, tc := range []struct {
		path, field, form string
	}{
		{"/nested", "paging.next.after", "text"},
		{"/number", "paging.next.after", "number"},
		{"/top", "continuation", "text"},
		{"/link", "nav.more", "text"},
	} {
		paginate := func() map[string]any {
			p := map[string]any{"cursor_field": tc.field}
			if tc.path != "/link" {
				p["cursor_param"] = "after"
			}
			return p
		}
		check := func(t *testing.T, out map[string]any, before int) {
			t.Helper()
			if issue1915Int(out["pages_fetched"]) != 3 || out["stopped_by"] != "end" || out["pagination_note"] != nil {
				t.Errorf("pages_fetched %v, stopped_by %v, note %v; want 3, end and none", out["pages_fetched"], out["stopped_by"], out["pagination_note"])
			}
			want := []string{"", fmt.Sprint(cursors3566[tc.form][0]), fmt.Sprint(cursors3566[tc.form][1])}
			if got := up.received(tc.path)[before:]; strings.Join(got, "|") != strings.Join(want, "|") {
				t.Errorf("the upstream was sent %q; want %q", got, want)
			}
		}
		t.Run("api_invoke_endpoint"+tc.path, func(t *testing.T) {
			before := len(up.received(tc.path))
			out := c.call("api_invoke_endpoint", walk3566(conn, tc.path, paginate()))
			check(t, out, before)
			assertItems3566(t, listOf(out, "body"), 6)
		})
		t.Run("api_export"+tc.path, func(t *testing.T) {
			before := len(up.received(tc.path))
			args := walk3566(conn, tc.path, paginate())
			args["name"], args["async"] = "acc-3566.json", false
			out := c.call("api_export", args)
			id := asString(out["asset_id"])
			if id == "" {
				t.Fatalf("no asset: %v", out)
			}
			deleteAfter1875(t, c, id)
			check(t, out, before)
			var rows []map[string]any
			if err := json.Unmarshal([]byte(assetContent2127(t, c, id)), &rows); err != nil {
				t.Fatal(err)
			}
			assertItems3566(t, rows, 6)
		})
		t.Run("REST"+tc.path, func(t *testing.T) {
			before := len(up.received(tc.path))
			p := paginate()
			p["items"] = "results"
			status, out := c.rest(http.MethodPost, "/api/v1/gateway/"+conn+"/invoke", jsonBody(t, map[string]any{
				"method": "GET", "path": tc.path, "paginate": p,
			}))
			if status != http.StatusOK {
				t.Fatalf("HTTP %d: %v", status, out)
			}
			check(t, out, before)
			assertItems3566(t, listOf(out, "body"), 6)
		})
	}
}

// TestIssue3566_AnUnknownCursorIsNoted: without the field the walk is one page
// and names the field it did not follow, never what was in it; so does a call
// that walks nothing. A collection of one page has no note.
func TestIssue3566_AnUnknownCursorIsNoted(t *testing.T) {
	c := connect(t)
	_, conn := connect3566(t, c)
	assertNote := func(t *testing.T, note any) {
		t.Helper()
		text := asString(note)
		if !strings.Contains(text, "paging.next.after") || !strings.Contains(text, "cursor_field") {
			t.Errorf("note %q does not name the field and what to pass", text)
		}
		if strings.Contains(text, "NTA=") {
			t.Errorf("note %q repeats the cursor", text)
		}
	}
	out := c.call("api_invoke_endpoint", walk3566(conn, "/nested", map[string]any{"cursor_param": "after"}))
	if issue1915Int(out["pages_fetched"]) != 1 {
		t.Errorf("pages_fetched = %v; want 1", out["pages_fetched"])
	}
	assertNote(t, out["pagination_note"])

	args := walk3566(conn, "/nested", map[string]any{"cursor_param": "after"})
	args["name"], args["async"] = "acc-3566-one.json", false
	exported := c.call("api_export", args)
	deleteAfter1875(t, c, asString(exported["asset_id"]))
	assertNote(t, exported["pagination_note"])
	assertNote(t, exported["message"])

	single := c.call("api_invoke_endpoint", map[string]any{"connection": conn, "method": "GET", "path": "/nested", "purpose": purpose3566})
	pagination, _ := single["pagination"].(map[string]any)
	assertNote(t, pagination["note"])

	one := c.call("api_invoke_endpoint", walk3566(conn, "/one", map[string]any{"cursor_param": "after"}))
	if one["pagination_note"] != nil {
		t.Errorf("a collection of one page is noted: %v", one["pagination_note"])
	}
	if plain := c.call("api_invoke_endpoint", map[string]any{"connection": conn, "method": "GET", "path": "/one", "purpose": purpose3566}); plain["pagination"] != nil {
		t.Errorf("a response of one page reports pagination: %v", plain["pagination"])
	}
}

// TestIssue3566_AWrongPathIsReported: a field no page has is named.
func TestIssue3566_AWrongPathIsReported(t *testing.T) {
	c := connect(t)
	_, conn := connect3566(t, c)
	out := c.call("api_invoke_endpoint", walk3566(conn, "/nested", map[string]any{"cursor_param": "after", "cursor_field": "paging.nxt.after"}))
	if note := asString(out["pagination_note"]); issue1915Int(out["pages_fetched"]) != 1 || !strings.Contains(note, "paging.nxt.after") {
		t.Errorf("pages_fetched %v, note %q; want one page and the path that was not there", out["pages_fetched"], note)
	}
}

// TestIssue3566_AWalkThatCannotGoOnFails: the same cursor twice fails naming
// the page, and a link to another host is refused, without either being repeated
// to the caller or sent to.
func TestIssue3566_AWalkThatCannotGoOnFails(t *testing.T) {
	c := connect(t)
	up, conn := connect3566(t, c)
	for _, tc := range []struct {
		path     string
		paginate map[string]any
		want     string
		requests int
	}{
		{"/repeats", map[string]any{"cursor_param": "after", "cursor_field": "paging.next.after"}, "page 2", 2},
		{"/elsewhere", map[string]any{"cursor_field": "nav.more"}, "pinned", 1},
	} {
		res, text, err := c.callRaw("api_invoke_endpoint", walk3566(conn, tc.path, tc.paginate))
		if err != nil || !res.IsError || !strings.Contains(text, tc.want) {
			t.Errorf("%s: %v %s; want a failure saying %q", tc.path, err, text, tc.want)
		}
		if strings.Contains(text, "NTA=") {
			t.Errorf("%s: %q repeats the cursor", tc.path, text)
		}
		if got := up.received(tc.path); len(got) != tc.requests {
			t.Errorf("%s: the upstream received %d requests; want %d", tc.path, len(got), tc.requests)
		}
	}
}
