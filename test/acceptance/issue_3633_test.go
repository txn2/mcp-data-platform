//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Issue #3633: a platform reads what its pages ask of the automations' sources
// after it starts, before anybody asks and without holding up the start, so the
// first request is about as fast as the next one.
//
// The test runs a platform of its own, since it has to be started twice.
//
// Wire forms: the routes take no parameters.

const (
	key3633    = "acc-3633-admin-key-0123456789"
	config3633 = `
server: {name: acceptance-3633, transport: http, address: "%%s"}
auth:
  api_keys:
    enabled: true
    keys: [{key: "` + key3633 + `", name: "admin", email: "admin-3633@example.com", roles: ["admin"]}]
personas:
  admin: {display_name: "Administrator", roles: ["admin"], tools: {allow: ["*"]}, connections: {allow: ["*"]}}
admin: {enabled: true, persona: admin}
portal: {enabled: true}
sessions: {store: database}
database: {dsn: "postgres://platform:platform_secret@localhost:%s/%s?sslmode=disable"}
scripts: {worker: {enabled: false}}
notifications: {enabled: false}
thumbnails: {enabled: false}
`
	read3633 = "automations: sources read ahead"
)

// source3633 is an automation of about 40 KB that names a secret and passes its
// values through many functions of its own.
func source3633(n int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "def fetch(path, day):\n    return platform.call(\"api_invoke_endpoint\", {\"connection\": \"shop\", \"method\": \"GET\", \"path\": path, \"query\": {\"day\": day}, \"headers\": {\"A\": \"{{secret:key-%d}}\"}})\n\n", n)
	for i := range 120 {
		fmt.Fprintf(&b, "def step_%d(day, rows, totals):\n    got = fetch(\"/orders/%d\", day)\n    for r in got:\n        if r.get(\"status\") == \"open\":\n            rows.append({\"id\": r[\"id\"], \"amount\": r[\"amount\"]})\n", i, i)
		fmt.Fprintf(&b, "    platform.call(\"trino_query\", {\"connection\": \"warehouse\", \"sql\": \"SELECT * FROM sales.orders_%d WHERE day = '\" + day + \"'\"})\n    totals[\"step_%d\"] = len(rows)\n    return rows\n\n", i, i)
	}
	b.WriteString("def main():\n    rows = []\n    totals = {}\n    for day in [\"2026-12-01\", \"2026-12-02\"]:\n")
	for i := range 120 {
		fmt.Fprintf(&b, "        rows = step_%d(day, rows, totals)\n", i)
	}
	b.WriteString("    platform.result({\"rows\": len(rows), \"totals\": totals})\n")
	return b.String()
}

func start3633(t *testing.T, db string) *platformProcess {
	t.Helper()
	p := startPlatform(t, fmt.Sprintf(config3633, devPostgresPort(), db))
	p.serving(t, 3*time.Minute)
	return p
}

func TestIssue3633_TheFirstRequestAfterAStartIsAsFastAsTheNext(t *testing.T) {
	db := "acc3633_" + strings.ToLower(unique1579())
	devPSQL(t, "postgres", "CREATE DATABASE "+db)
	t.Cleanup(func() { devPSQL(t, "postgres", "DROP DATABASE IF EXISTS "+db+" WITH (FORCE)") })
	start3633(t, db).stop(t) // makes the tables
	seed := "INSERT INTO applications (id, name, owner_email, created_by) VALUES ('shop', 'shop', 'admin-3633@example.com', 'admin-3633@example.com');"
	for n := range 25 {
		id, src := fmt.Sprintf("33633000-0000-0000-0000-%012d", n), "$src$"+source3633(n)+"$src$"
		seed += fmt.Sprintf("INSERT INTO scripts (id, name, owner_email, source_code) VALUES ('%s', 'orders-%d', 'admin-3633@example.com', %s);", id, n, src) +
			fmt.Sprintf("INSERT INTO script_versions (script_id, version, source_code) VALUES ('%s', 1, %s);", id, src) +
			fmt.Sprintf("INSERT INTO application_parts (application_id, kind, part_id, added_by) VALUES ('shop', 'script', '%s', '');", id)
	}
	load := exec.Command("docker", "exec", "-i", "acme-dev-postgres", "psql", "-q", "-v", "ON_ERROR_STOP=1", "-U", "platform", "-d", db) // #nosec G204 -- the dev stack's own container
	load.Stdin = strings.NewReader(seed)
	if out, err := load.CombinedOutput(); err != nil {
		t.Fatalf("seeding: %v: %.300s", err, out)
	}

	p := start3633(t, db)
	awaited(t, "the platform to read the sources", func() bool { return strings.Contains(p.out.String(), read3633) })
	log := p.out.String()
	if up := strings.Index(log, "Starting HTTP server"); up < 0 || up > strings.Index(log, read3633) {
		t.Error("the start waited for the sources")
	}
	if strings.Contains(log, "reading their sources ahead failed") {
		t.Errorf("a page's sources could not be read:\n%s", log)
	}
	for _, path := range []string{"/api/v1/admin/secrets/list", "/api/v1/portal/applications/shop/diagram"} {
		ask := func() time.Duration {
			began := time.Now()
			if status, out := restOn2559(t, p.base, key3633, http.MethodGet, path, nil); status != http.StatusOK {
				t.Fatalf("%s answers %d: %v", path, status, out)
			}
			return time.Since(began)
		}
		first, next := ask(), min(ask(), ask())
		t.Logf("%s: first %s, next %s", path, first, next)
		if first > next+next/2+100*time.Millisecond {
			t.Errorf("%s: the first request took %s and the next %s", path, first, next)
		}
	}
}
