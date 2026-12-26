//go:build integration

package acceptance

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3565: trino_export runs its query for the timeout the export
// resolved, not the Trino connection's own, and says which limit stopped it.
//
// The queries run on the dev stack's Trino. How long one takes there depends on
// the machine, so the connection reaches it through a server this test starts,
// which holds a statement carrying the mark for five seconds before it passes it
// on. The connection's own timeout is two.
//
// In the portal, a failed export is a row of the audit log with its message;
// the route that page reads is asked for it.
//
// Wire forms: sql, connection, format, name and purpose are strings, and
// timeout_seconds an integer. Each admits one JSON form and is sent in it, by
// the suite's client and by a client that takes the export as a task.

const (
	purpose3565 = "Acceptance #3565: an export runs for the timeout it was given."
	mark3565    = "held_3565"
	hold3565    = 5 * time.Second
	sql3565     = "SELECT x AS " + mark3565 + " FROM UNNEST(sequence(1, 25)) t(x) ORDER BY x"
	rows3565    = 25
	trino3565   = "http://localhost:9283"
)

// connect3565 registers a Trino connection with a two second timeout whose
// marked statements take five.
func connect3565(t *testing.T, c *client) string {
	t.Helper()
	return connectWith3565(t, c, map[string]any{"timeout": "2s"})
}

// connectWith3565 is connect3565 with other settings than the timeout.
func connectWith3565(t *testing.T, c *client, settings map[string]any) string {
	t.Helper()
	target, err := url.Parse(trino3565)
	if err != nil {
		t.Fatal(err)
	}
	// Trino writes the address of the next page from the request's Host, which
	// is passed on, so every page is read through this server too.
	proxy := &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
		r.SetURL(target)
		r.Out.Host = r.In.Host
	}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				return
			}
			if bytes.Contains(body, []byte(mark3565)) {
				select {
				case <-time.After(hold3565):
				case <-r.Context().Done():
					return
				}
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	at, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(at.Port())
	if err != nil {
		t.Fatal(err)
	}
	conn := "acc-3565-" + unique1579()
	route := "/api/v1/admin/connection-instances/trino/" + conn
	config := map[string]any{"host": at.Hostname(), "port": port, "user": "dev", "ssl": false, "catalog": "memory", "schema": "default"}
	maps.Copy(config, settings)
	if status := c.restJSON(http.MethodPut, route, map[string]any{
		"config": config, "description": "Acceptance #3565: a connection whose statements take five seconds.",
	}); !succeeded(status) {
		t.Fatalf("registering the connection: HTTP %d", status)
	}
	t.Cleanup(func() { c.rest(http.MethodDelete, route, http.NoBody) })
	return conn
}

// longest3565 is the most an export may ask for on this deployment, as
// platform_info reports it.
func longest3565(t *testing.T, c *client) int {
	t.Helper()
	limits, _ := c.info["limits"].(map[string]any)
	export, _ := limits["export"].(map[string]any)
	n := issue1915Int(export["max_timeout_seconds"])
	if n == 0 {
		t.Fatalf("platform_info reports no longest export: %v", limits)
	}
	return n
}

// assertStopped3565 holds the message of an export stopped at three seconds.
func assertStopped3565(t *testing.T, where, text string, longest int) {
	t.Helper()
	for _, want := range []string{"3 seconds", "timeout_seconds", strconv.Itoa(longest)} {
		if !strings.Contains(text, want) {
			t.Errorf("%s: %q does not say %q", where, text, want)
		}
	}
	for _, never := range []string{"context deadline exceeded", mark3565, "localhost", "127.0.0.1"} {
		if strings.Contains(text, never) {
			t.Errorf("%s: %q carries %q", where, text, never)
		}
	}
}

// TestIssue3565_AnExportRunsForItsOwnTimeout: with timeout_seconds and without
// it, an export outlives the connection's two seconds and its file holds every
// row; with three seconds it stops, saying so. In the call and as a task.
func TestIssue3565_AnExportRunsForItsOwnTimeout(t *testing.T) {
	c := connectFor(t, 5*time.Minute)
	conn, longest, w := connect3565(t, c), longest3565(t, c), wireFor(c)
	args := func(seconds int) map[string]any {
		a := map[string]any{
			"connection": conn, "sql": sql3565, "format": "csv", "purpose": purpose3565,
			"name": fmt.Sprintf("Acceptance 3565 %s", unique1579()),
		}
		if seconds > 0 {
			a["timeout_seconds"] = seconds
		}
		return a
	}
	inCall := func(t *testing.T, a map[string]any) (string, bool) {
		res, text, err := c.callRaw("trino_export", a)
		if err != nil {
			t.Fatal(err)
		}
		return text, res.IsError
	}
	asTask := func(t *testing.T, a map[string]any) (string, bool) {
		id := w.handle(w.callTool("trino_export", a, true), "dpt_")
		done := w.await(id, 90*time.Second, nil)
		result, _ := done["result"].(map[string]any)
		content, _ := result["content"].([]any)
		if len(content) == 0 {
			t.Fatalf("the task's result carries no content: %v", done)
		}
		block, _ := content[0].(map[string]any)
		return fmt.Sprint(block["text"]), result["isError"] == true
	}
	for how, export := range map[string]func(*testing.T, map[string]any) (string, bool){"in the call": inCall, "as a task": asTask} {
		for name, seconds := range map[string]int{"timeout_seconds 30": 30, "the deployment's default": 0} {
			t.Run(how+"/"+name, func(t *testing.T) {
				text, failed := export(t, args(seconds))
				if failed {
					t.Fatalf("the export failed: %s", text)
				}
				id := asString(issue2057Decode(t, text)["asset_id"])
				if id == "" {
					t.Fatalf("no asset: %s", text)
				}
				deleteAfter1875(t, c, id)
				lines := strings.Split(strings.TrimSpace(assetContent2127(t, c, id)), "\n")
				if len(lines) != rows3565+1 || strings.TrimSpace(lines[rows3565]) != strconv.Itoa(rows3565) {
					t.Errorf("the file holds %d lines ending %q; want a header and %d rows", len(lines), lines[len(lines)-1], rows3565)
				}
			})
		}
		t.Run(how+"/timeout_seconds 3", func(t *testing.T) {
			text, failed := export(t, args(3))
			if !failed {
				t.Fatalf("the export succeeded past its timeout: %s", text)
			}
			assertStopped3565(t, how, text, longest)
		})
	}
}

// TestIssue3565_TheAuditLogShowsTheSameMessage: a person reading the failed
// export in the portal's audit log reads what the caller was told.
func TestIssue3565_TheAuditLogShowsTheSameMessage(t *testing.T) {
	c := connectFor(t, 3*time.Minute)
	conn, longest := connect3565(t, c), longest3565(t, c)
	res, text, err := c.callRaw("trino_export", map[string]any{
		"connection": conn, "sql": sql3565, "format": "csv", "name": "Acceptance 3565 audit", "timeout_seconds": 3, "purpose": purpose3565,
	})
	if err != nil || !res.IsError {
		t.Fatalf("the export did not fail: %v %s", err, text)
	}
	var message string
	pollUntil(t, "the failed export in the audit log", 30*time.Second, func() (bool, string) {
		for _, row := range c.list("/api/v1/admin/audit/events?tool_name=trino_export&success=false&per_page=50&session_id=" + c.sessionID) {
			ev, _ := row.(map[string]any)
			if ev["connection"] == conn {
				message = asString(ev["error_message"])
			}
		}
		return message != "", "no row"
	})
	assertStopped3565(t, "the audit log", message, longest)
}

// TestIssue3565_AQueryKeepsItsOwnTimeout: trino_query runs under the timeout
// it always had, the call's or 120 seconds, and is stopped at the call's. On a
// connection that sets a timeout, that is the most a query gets, whatever the
// call asks for (#3472); an export is not held to it.
func TestIssue3565_AQueryKeepsItsOwnTimeout(t *testing.T) {
	c := connectFor(t, 3*time.Minute)
	held := connect3565(t, c)
	for _, args := range []map[string]any{{}, {"timeout_seconds": 30}} {
		maps.Copy(args, map[string]any{"connection": held, "sql": sql3565, "purpose": purpose3565})
		if res, text, err := c.callRaw("trino_query", args); err != nil || !res.IsError {
			t.Errorf("trino_query with timeout_seconds %v on a connection of two seconds: %v %s; want it stopped", args["timeout_seconds"], err, text)
		}
	}
	conn := connectWith3565(t, c, nil)
	args := map[string]any{"connection": conn, "sql": sql3565, "purpose": purpose3565, "timeout_seconds": 3}
	if res, text, err := c.callRaw("trino_query", args); err != nil || !res.IsError {
		t.Errorf("trino_query with timeout_seconds 3: %v %s; want it stopped", err, text)
	}
	for _, seconds := range []int{0, 30} {
		delete(args, "timeout_seconds")
		if seconds > 0 {
			args["timeout_seconds"] = seconds
		}
		if res, text, err := c.callRaw("trino_query", args); err != nil || res.IsError {
			t.Errorf("trino_query with timeout_seconds %d: %v %s", seconds, err, text)
		}
	}
}
