//go:build integration

package appsignin

import (
	"github.com/txn2/mcp-data-platform/internal/application"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	at := place{app: &application.Application{ID: "app_a"}, env: "prod"}
	return map[string]string{"live": live(at).Sample(personColumns...)}
}
