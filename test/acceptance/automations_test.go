//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"
)

// What the criteria of the Automations pages share (#3399 to #3423): an
// automation saved for one criterion, run, and read as its page reads it.

const (
	automationsAPI = "/api/v1/portal/scripts"
	handlersAPI    = "/api/v1/portal/handlers"
)

// regionReport writes one line for a region, whose form asks for it.
const regionReport = `def main():
    """Hands back the region it was asked for."""
    region = run.params.get("region", "north")
    platform.result({"region": region})
`

// automation saves an automation of c's, deleted at the end, and returns its id
// and its name in code. more are further arguments of manage_script create.
func (c *client) automation(label, source string, args, more map[string]any) (id, name string) {
	c.t.Helper()
	name = nonce(label + "-")
	create := map[string]any{"command": "create", "name": name, "display_name": "Report " + name, "source": source}
	for k, v := range more {
		create[k] = v
	}
	c.saveScript(create, args)
	c.t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	id, _ = c.call("manage_script", map[string]any{"command": "get", "name": name})["id"].(string)
	if id == "" {
		c.t.Fatalf("the automation %s has no id", name)
	}
	return id, name
}

// ran runs an automation to its end and returns the run's id.
func (c *client) ran(name, status string, args map[string]any) string {
	c.t.Helper()
	call := map[string]any{"name": name, "wait_seconds": 60}
	if args != nil {
		call["args"] = args
	}
	run := c.call("run_script", call)
	if run["status"] != status {
		c.t.Fatalf("the run of %s ended %v, want %s: %v", name, run["status"], status, run)
	}
	return fmt.Sprint(run["run_id"])
}

// starts adds a handler as the page does and returns it.
func (c *client) starts(scriptID string, handler map[string]any) map[string]any {
	c.t.Helper()
	out := c.does(http.StatusCreated, http.MethodPost, automationsAPI+"/"+scriptID+"/handlers", "", handler)
	c.t.Cleanup(func() { c.handlerOff(out["handler"]) })
	return out
}

// listed is the row of an automation in the list, nil when it is not there.
func (c *client) listed(id, query string) map[string]any {
	c.t.Helper()
	return named(rows(c.t, c.got(automationsAPI+"/list?f.automation="+id+query), "items"), "id", id)
}

// awaited asks until done or a minute passed.
func awaited(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(time.Minute); !done(); time.Sleep(500 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%s: still not after a minute", what)
		}
	}
}

func listIn(v any) []any { list, _ := v.([]any); return list }

func q(text string) string { return url.QueryEscape(text) }

// publicEndpoint saves an automation that answers requests at a public address
// of its own name, asks it once, and returns the name.
func publicEndpoint(t *testing.T, admin *client, prefix string) string {
	t.Helper()
	_, name := admin.automation(prefix, "def handle(_req):\n    \"\"\"Answers with one word.\"\"\"\n    return {\"json\": {\"open\": True}}\n"+draftMain("{}"), nil, nil)
	bindEndpoint(t, admin, name, "", map[string]any{"endpoint": name, "auth_mode": "public"})
	if got := endpointRequest(t, admin.base, http.MethodGet, "/endpoints/"+name, nil, ""); got.status != http.StatusOK {
		t.Fatalf("the endpoint answers %d %s", got.status, got.body)
	}
	return name
}
