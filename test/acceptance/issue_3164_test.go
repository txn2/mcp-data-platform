//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

// Acceptance for #3164: platform.maintain in an application acts on the
// schema of the environment it runs in. In an application with dev and prod,
// analyze in dev analyzes dev's table and not prod's, and the same in prod;
// vacuum, vacuum_full, reindex and a command naming no table follow the same
// rule; a name the environment's schema does not hold is refused naming the
// schema looked in. Never: another environment's table, a table of a schema
// the application does not hold, a name the connection login's search path
// would find, and a quoted name that steps out of the schema. Run against the
// dev stack's order system, an application's own database.
//
// Wire forms: platform.maintain takes connection, command, table and on_error
// as strings, and table as None or left out, both sent below; an endpoint
// request is a GET whose query carries strings. No parameter admits a second
// form.

// maintain3164 is an endpoint running one maintenance command its caller
// names, and answering what the binding answered.
const maintain3164 = `def handle(req):
    """Maintains one table of the environment it is called in."""
    asked = req["query"]
    done = platform.maintain(
        "orders",
        asked.get("command", "analyze"),
        table = asked.get("table"),
        on_error = "return",
    )
    if type(done) == "dict":
        return {"json": {"env": platform.environment(), "error": done["error"]}}
    return {"json": {"env": platform.environment(), "statement": done.statement}}
`

// maintained3164 is what the endpoint answered for one command in env.
type maintained3164 struct {
	Env       string `json:"env"`
	Statement string `json:"statement"`
	Error     *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// maintainIn3164 calls the endpoint in env; table "" leaves the table out.
func (s *schemaApp2709) maintainIn3164(t *testing.T, env, endpoint, command, table string) maintained3164 {
	t.Helper()
	q := url.Values{"command": {command}}
	if table != "" {
		q.Set("table", table)
	}
	got := endpointRequest(t, s.admin.base, http.MethodGet,
		"/environments/"+env+"/endpoints/"+endpoint+"/?"+q.Encode(), bearer(s.admin.apiKey), "")
	var out maintained3164
	if got.status != http.StatusOK || json.Unmarshal([]byte(got.body), &out) != nil || out.Env != env {
		t.Fatalf("%s %q in %s answered %d %s", command, table, env, got.status, got.body)
	}
	return out
}

// analyzed3164 is how often a schema's invoices were analyzed.
func analyzed3164(t *testing.T, schema string) int {
	t.Helper()
	n, err := strconv.Atoi(targetStat(t, schema, "invoices", "analyze_count"))
	if err != nil {
		t.Fatalf("%s.invoices has no analyze count: %v", schema, err)
	}
	return n
}

func TestIssue3164_MaintenanceActsOnTheEnvironmentsOwnSchema(t *testing.T) {
	s := newSchemaApp2709(t)
	s.admin.application(map[string]any{"command": "add_environment", "application": s.name, "environment": "dev"})
	ep := endpointName("acc-3164")
	id := saveEndpointScript(t, s.admin, ep, stub2709, sample2696)
	bindEndpoint(t, s.admin, ep, "", map[string]any{"endpoint": ep, "methods": []string{"GET"}, "path": "/", "auth_mode": "authenticated", "callers": []string{"*"}})
	s.admin.application(map[string]any{"command": "add_part", "application": s.name, "kind": "script", "part_id": id})
	s.admin.saveEdit(map[string]any{"command": "update", "name": ep, "source": maintain3164 + draftMain(sample2696)}, nil)
	s.admin.application(map[string]any{"command": "release", "application": s.name, "note": "maintenance"})
	s.admin.application(map[string]any{"command": "promote", "application": s.name, "environment": "dev"})

	dev, prod := s.schema+"_dev", s.schema
	// A table only prod's schema holds, and the login's own public.orders,
	// which its search path finds for an unqualified name.
	targetPSQL(t, "CREATE TABLE "+prod+".payments (id int)")
	publicBefore := targetStat(t, "public", "orders", "analyze_count")

	// Criterion 1: dev's analyze is dev's alone.
	// Saving the endpoint drafts it, which analyzes dev's schema once, so each
	// count is read against the one before the call.
	devBefore, prodBefore := analyzed3164(t, dev), analyzed3164(t, prod)
	if got := s.maintainIn3164(t, "dev", ep, "analyze", "invoices"); got.Error != nil || got.Statement != `ANALYZE "`+dev+`"."invoices"` {
		t.Fatalf("analyze in dev answered %+v", got)
	}
	waitFor(t, "dev's table to be analyzed", func() (bool, string) {
		n := analyzed3164(t, dev)
		return n == devBefore+1, fmt.Sprint(n)
	})
	if n := analyzed3164(t, prod); n != prodBefore {
		t.Errorf("analyze in dev analyzed prod's table: %d, then %d", prodBefore, n)
	}

	// Criterion 2: prod's is prod's alone.
	if got := s.maintainIn3164(t, "prod", ep, "analyze", "invoices"); got.Error != nil || got.Statement != `ANALYZE "`+prod+`"."invoices"` {
		t.Fatalf("analyze in prod answered %+v", got)
	}
	waitFor(t, "prod's table to be analyzed", func() (bool, string) {
		n := analyzed3164(t, prod)
		return n == prodBefore+1, fmt.Sprint(n)
	})
	if n := analyzed3164(t, dev); n != devBefore+1 {
		t.Errorf("analyze in prod analyzed dev's table: %d, then %d", devBefore+1, n)
	}

	// Criterion 4: every other command, and a command naming no table.
	for _, tc := range []struct{ command, table, want string }{
		{"vacuum", "invoices", `VACUUM (ANALYZE) "` + dev + `"."invoices"`},
		{"vacuum_full", "invoices", `VACUUM (FULL, ANALYZE) "` + dev + `"."invoices"`},
		{"reindex", "invoices", `REINDEX TABLE CONCURRENTLY "` + dev + `"."invoices"`},
		{"analyze", dev + ".invoices", `ANALYZE "` + dev + `"."invoices"`},
		{"analyze", "", `ANALYZE "` + dev + `"."invoices"`},
		{"vacuum", "", `VACUUM (ANALYZE) "` + dev + `"."invoices"`},
	} {
		if got := s.maintainIn3164(t, "dev", ep, tc.command, tc.table); got.Error != nil || got.Statement != tc.want {
			t.Errorf("%s %q in dev ran %+v; want %s", tc.command, tc.table, got, tc.want)
		}
	}

	// Criterion 3 and the nevers: a name outside dev's schema runs nothing.
	for _, tc := range []struct{ table, want string }{
		{"payments", `schema "` + dev + `"`},
		{"orders", `schema "` + dev + `"`},
		{"public.orders", `schema "` + dev + `"`},
		{prod + ".invoices", `schema "` + dev + `"`},
		{`"` + prod + `"."invoices"`, "is not a table or schema.table"},
		{`invoices", "` + prod + `"."invoices`, "is not a table or schema.table"},
		{"invoices; ANALYZE " + prod + ".invoices", "is not a table or schema.table"},
	} {
		for _, command := range []string{"analyze", "vacuum", "reindex"} {
			got := s.maintainIn3164(t, "dev", ep, command, tc.table)
			if got.Statement != "" || got.Error == nil || !strings.Contains(got.Error.Message, tc.want) {
				t.Errorf("%s %q in dev answered %+v; want a refusal saying %q", command, tc.table, got, tc.want)
			}
		}
	}
	if n := analyzed3164(t, prod); n != prodBefore+1 {
		t.Errorf("a run in dev maintained prod's table: analyzed %d times, then %d", prodBefore+1, n)
	}
	if n := targetStat(t, prod, "invoices", "vacuum_count"); n != "0" {
		t.Errorf("a run in dev vacuumed prod's table %s times", n)
	}
	if n := targetStat(t, prod, "payments", "analyze_count"); n != "0" {
		t.Errorf("a run in dev analyzed a table only prod holds %s times", n)
	}
	if n := targetStat(t, "public", "orders", "analyze_count"); n != publicBefore {
		t.Errorf("a run in dev analyzed the login's own public.orders: %s then %s", publicBefore, n)
	}
}
