//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3043: the applications list is a page at a time.
//
// GET /api/v1/portal/applications answered every application at once, each
// with its parts, and took no paging. Read through api_invoke_endpoint on a
// deployment with enough of them it was cut, with no way to ask for the rest.
//
// Wire forms: api_invoke_endpoint's query_params values are untyped, so limit
// and offset are sent as numbers and as strings of digits, and refused values
// (negative, zero, a word, a fraction) in the form a caller would send them.
// manage_application takes command, name and description as JSON strings.

const (
	path3043 = "/api/v1/portal/applications"
	apps3043 = 30
)

// make3043 creates thirty applications whose names sort before every other
// one on the target, so a page boundary among them is moved by nothing the
// rest of the suite creates or deletes while this runs. Their descriptions are
// what a person writes about a real application, long enough that thirty do
// not fit one result.
func make3043(t *testing.T, c, admin *client) []string {
	t.Helper()
	prefix := "aaa3043-" + unique1579()
	names := make([]string, apps3043)
	for i := range names {
		names[i] = fmt.Sprintf("%s-%02d", prefix, i)
		name := names[i]
		t.Cleanup(func() {
			_, _, _ = admin.callRaw("manage_application", map[string]any{"command": "delete", "application": name})
		})
		c.call("manage_application", map[string]any{
			"command": "create", "name": name,
			"description": fmt.Sprintf("Acceptance #3043, application %d. ", i) + strings.Repeat("Takes bookings, confirms them by mail and reports them each morning. ", 18),
		})
	}
	return names
}

// page3043 invokes the list through the built-in connection to the
// platform's own API, as an agent does.
func page3043(t *testing.T, c *client, args map[string]any) (names []string, body, out map[string]any) {
	t.Helper()
	out = issue1915Invoke(t, c, args)
	if number(t, out, "status") != http.StatusOK {
		t.Fatalf("the list answered %v: %v", out["status"], out["body"])
	}
	body, _ = out["body"].(map[string]any)
	for _, a := range listOf(body, "applications") {
		names = append(names, asString(a["name"]))
		if _, has := a["parts"]; has {
			t.Errorf("%v carries its parts", a["name"])
		}
		if _, has := a["part_count"].(float64); !has {
			t.Errorf("%v does not say how many parts it has: %v", a["name"], a["part_count"])
		}
	}
	return names, body, out
}

func list3043(query map[string]any) map[string]any {
	args := map[string]any{"connection": issue1926AdminConn, "method": "GET", "path": path3043}
	if query != nil {
		args["query_params"] = query
	}
	return args
}

func TestIssue3043_TheListIsReadToItsEndThroughNextArguments(t *testing.T) {
	c, admin := connect(t), connect(t)
	want := make3043(t, c, admin)

	read := map[string]int{}
	args := list3043(nil)
	first, _, out := page3043(t, admin, args)
	if len(first) == 0 || len(first) >= apps3043 || out["next_arguments"] == nil {
		t.Fatalf("with no paging parameters: %d applications, next_arguments %v; want a first page and the way on", len(first), out["next_arguments"])
	}
	for range 200 {
		names, _, out := page3043(t, admin, args)
		for _, n := range names {
			read[n]++
		}
		next, ok := out["next_arguments"].(map[string]any)
		if !ok {
			break
		}
		args = next
	}
	for _, n := range want {
		if read[n] != 1 {
			t.Errorf("%s was read %d times; want once", n, read[n])
		}
	}
}

func TestIssue3043_LimitAndOffsetInEitherForm(t *testing.T) {
	c, admin := connect(t), connect(t)
	want := make3043(t, c, admin)
	for _, form := range []string{"number", "string"} {
		t.Run(form, func(t *testing.T) {
			got, body, _ := page3043(t, admin, list3043(map[string]any{
				"limit": issue1915Value(form, 10), "offset": issue1915Value(form, 20),
			}))
			if strings.Join(got, ",") != strings.Join(want[20:], ",") {
				t.Errorf("limit 10, offset 20 = %v; want the last ten of the thirty", got)
			}
			if total := number(t, body, "total"); total < apps3043 {
				t.Errorf("total = %v; want every application counted, at least %d", total, apps3043)
			}
		})
	}
}

func TestIssue3043_APagingValueItCannotReadIsRefusedByName(t *testing.T) {
	admin := connect(t)
	for _, tc := range []struct {
		name  string
		query map[string]any
	}{
		{"limit", map[string]any{"limit": -1}},
		{"limit", map[string]any{"limit": "-1"}},
		{"limit", map[string]any{"limit": 0}},
		{"limit", map[string]any{"limit": "ten"}},
		{"limit", map[string]any{"limit": 1.5}},
		{"offset", map[string]any{"offset": -1}},
		{"offset", map[string]any{"offset": "two"}},
	} {
		out := issue1915Invoke(t, admin, list3043(tc.query))
		if number(t, out, "status") != http.StatusBadRequest || !strings.Contains(asJSON(out["body"]), tc.name+" is") {
			t.Errorf("%v answered %v %v; want a 400 naming %s", tc.query, out["status"], out["body"], tc.name)
		}
	}
}

// The portal reads the list as its page does, a hundred at a time until the
// total, and every application is there with its counts, which is what the
// Needs attention filter reads.
func TestIssue3043_ThePortalsPagesCoverEveryApplication(t *testing.T) {
	c, admin := connect(t), connect(t)
	want := make3043(t, c, admin)
	counted := map[string]bool{}
	for offset, total := 0, 1; offset < total; offset += 100 {
		status, body := c.rest(http.MethodGet, fmt.Sprintf("%s?limit=100&offset=%d", path3043, offset), http.NoBody)
		if status != http.StatusOK {
			t.Fatalf("HTTP %d %v", status, body)
		}
		total = int(number(t, body, "total"))
		for _, a := range listOf(body, "applications") {
			counts, _ := a["counts"].(map[string]any)
			_, has := counts["known"].(bool)
			counted[asString(a["name"])] = has
		}
	}
	for _, n := range want {
		if !counted[n] {
			t.Errorf("%s is not on the portal's pages with its counts", n)
		}
	}
}
