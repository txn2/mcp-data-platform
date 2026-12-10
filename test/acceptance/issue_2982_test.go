//go:build integration

package acceptance

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Acceptance for #2982: no script run is claimed while the platform is still
// starting. A run claimed before the runtime wiring finished met an api
// connection with no stored-secret reader attached; the worker now waits for
// it. The observable is the ticket's: this tree's binary, started on a
// database of its own, logs the end of the runtime wiring before its run
// worker starts claiming. The run that meets the wiring failure is classified
// platform and retryable by internal/platform/scriptfail, held by its unit
// tests; no start the suite can provoke leaves a run unwired any longer.
//
// Wire forms: none. The criterion starts a process and reads its output; no
// MCP tool parameter is sent.

const config2982 = `
server:
  name: acceptance-2982
  transport: http
  address: "%%s"
auth:
  api_keys:
    enabled: true
    keys:
      - key: "acceptance-2982-key"
        name: "acceptance"
        roles: ["admin"]
personas:
  admin:
    display_name: "Administrator"
    roles: ["admin"]
    tools:
      allow: ["*"]
    connections:
      allow: ["*"]
database:
  dsn: "%s"
notifications:
  enabled: false
thumbnails:
  enabled: false
`

func TestIssue2982_TheWorkerClaimsOnlyOnceTheRuntimeIsWired(t *testing.T) {
	db := fmt.Sprintf("acceptance_2982_%d", time.Now().UnixNano())
	devPSQL(t, "mcp_platform", "CREATE DATABASE "+db)
	t.Cleanup(func() { devPSQL(t, "mcp_platform", "DROP DATABASE IF EXISTS "+db+" WITH (FORCE)") })
	dsn := "postgres://platform:platform_secret@localhost:" + devPostgresPort() + "/" + db + "?sslmode=disable"

	p := startPlatform(t, fmt.Sprintf(config2982, dsn))
	p.serving(t, 3*time.Minute)
	const wired, claiming = "platform: runtime wiring finished", "scripts: the run worker is claiming runs"
	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) && !strings.Contains(p.out.String(), claiming) {
		time.Sleep(250 * time.Millisecond)
	}
	out := p.out.String()
	w, c := strings.Index(out, wired), strings.Index(out, claiming)
	if w < 0 || c < 0 {
		t.Fatalf("the start logged wiring at %d and claiming at %d:\n%s", w, c, out)
	}
	if c < w {
		t.Errorf("the worker started claiming before the runtime was wired:\n%s", out)
	}
}
