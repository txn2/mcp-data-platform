//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #2941: a script somebody else owns is found by its name
// alone. Reading it is everyone's; running it stays the owner's and an
// administrator's; changing it asks for owner_email rather than choosing.
//
// Wire forms: manage_script and run_script take command, name and owner_email
// as JSON strings; name is sent as a script's name and as its mcp:script:<id>
// reference; find is a string and edits a JSON array of objects.

// script2941 is c's script of that name, removed at the end.
func script2941(t *testing.T, c *client, name string, v int) (ref string) {
	t.Helper()
	out := c.call("manage_script", map[string]any{"command": "create", "name": name, "description": "Acceptance #2941.", "source": source2919(v, v)})
	if out["status"] != "created" {
		t.Fatalf("%s was not saved: %v", name, out)
	}
	got := c.call("manage_script", map[string]any{"command": "get", "name": name})
	id, _ := got["id"].(string)
	t.Cleanup(func() { _, _ = connect(t).rest(http.MethodDelete, "/api/v1/portal/scripts/"+id, http.NoBody) })
	return "mcp:script:" + id
}

func TestIssue2941_AUniquelyNamedScriptIsFoundByItsNameAlone(t *testing.T) {
	owner, peer, admin := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey), connect(t)
	name := "acc-2941-" + unique1579()
	ref := script2941(t, owner, name, 1)

	for _, key := range []string{name, ref} {
		for command, args := range map[string]map[string]any{"get": {}, "outline": {}, "locate": {"find": "platform.result"}, "versions": {}} {
			args["command"], args["name"] = command, key
			out := peer.call("manage_script", args)
			if command == "get" && out["owner_email"] != devOwnerEmail {
				t.Errorf("get by %s does not name the owner: %v", key, out)
			}
		}
		res, text, err := peer.callRaw("run_script", map[string]any{"name": key, "wait_seconds": 5})
		if err != nil || !res.IsError || strings.Contains(text, "not found") || !strings.Contains(text, devOwnerEmail+"'s, not yours") {
			t.Errorf("someone else's run_script by %s: %v %s", key, err, text)
		}
		run := admin.call("run_script", map[string]any{"name": key, "wait_seconds": 60})
		if run["status"] != "succeeded" || !strings.Contains(asJSON(run), devOwnerEmail) {
			t.Errorf("an administrator's run by %s: %v", key, run)
		}
	}

	res, text, err := admin.callRaw("manage_script", map[string]any{"command": "patch", "name": name, "edits": []any{edit2919("a number", "one number")}})
	if err != nil || !res.IsError || !strings.Contains(text, `owner_email "`+devOwnerEmail+`"`) {
		t.Errorf("a patch with no owner_email: %v %s", err, text)
	}
	for _, args := range []map[string]any{{"command": "delete"}, {"command": "handler_set", "kind": "schedule", "cron": "0 3 * * *"}} {
		args["name"] = name
		if res, text, _ := admin.callRaw("manage_script", args); !res.IsError {
			t.Errorf("%v with no owner_email went ahead: %s", args["command"], text)
		}
	}
	if v, src := owner.saved2919(name); v != 1 || strings.Contains(src, "one number") {
		t.Errorf("the patch changed the script: version %v", v)
	}
}

func TestIssue2941_ANameSeveralPeopleHave(t *testing.T) {
	owner, peer, admin := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey), connect(t)
	name := "acc-2941-two-" + unique1579()
	script2941(t, owner, name, 1)
	script2941(t, peer, name, 2)

	for tool, args := range map[string]map[string]any{"manage_script": {"command": "get"}, "run_script": {"wait_seconds": 5}} {
		args["name"] = name
		res, text, err := admin.callRaw(tool, args)
		if err != nil || !res.IsError || !strings.Contains(text, devOwnerEmail) || !strings.Contains(text, devPeerEmailAddr) {
			t.Errorf("%s of a name two people have: %v %s", tool, err, text)
		}
	}
	// A caller's own script of the name wins.
	if got := peer.call("manage_script", map[string]any{"command": "get", "name": name}); got["owner_email"] != devPeerEmailAddr {
		t.Errorf("the caller's own script did not win: %v", got["owner_email"])
	}
	res, text, _ := admin.callRaw("manage_script", map[string]any{"command": "get", "name": "acc-2941-nobody-" + unique1579()})
	if !res.IsError || !strings.Contains(text, "not found") {
		t.Errorf("a name nobody has: %s", text)
	}
}
