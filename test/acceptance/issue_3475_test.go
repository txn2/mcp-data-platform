//go:build integration

package acceptance

import (
	"testing"
)

// Acceptance for #3475: an MCP server is tried and its tools are listed with
// the names they get in the portal.
//
// Wire forms: check takes one JSON object. No parameter admits a second form.

func TestIssue3475_AnMCPServer(t *testing.T) {
	c := connect(t)
	free := "acc3475-" + unique1579()
	config := map[string]any{"endpoint": mcpTestFixture1967, "auth_mode": "api_key", "credential": fixtureKey1967(), "connection_name": "acc3475", "connect_timeout": "5s", "call_timeout": "10s"}
	out := c.tried("mcp", free, config)
	stateIs(t, "the fixture", out, "works")
	contains(t, "its tools", out["tools"], "acc3475__echo")
	stateIs(t, "an address nothing answers at", c.tried("mcp", free, with(config, map[string]any{"endpoint": "http://localhost:9/mcp"})), "down")
	c.notStored("mcp", free)
	for _, tool := range c.tools() {
		if containsAny(tool.Name, "acc3475__") {
			t.Errorf("a try registered %s", tool.Name)
		}
	}
}
