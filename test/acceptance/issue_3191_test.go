//go:build integration

package acceptance

import (
	"fmt"
	"maps"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Acceptance for #3191: resources/read of an address answers by the rule
// manage_resource get and fetch answer by: a member of the library, a person
// the file is shared with and an administrator who may write there read it,
// and everyone else is told what they are told of an address with nothing at
// it. resources/list still lists by membership. A script reads what its run
// and its author may open, and never what the person who started it may.
//
// Wire forms: resources/read takes uri as a JSON string, the one form it
// admits; manage_resource takes action, reference, scope, scope_id, path,
// filename, content and content_type as strings; fetch takes reference as a
// string, sent as mcp:resource:<id> and as mcp://...; a share's body is a JSON
// object with shared_with_email and permission as strings; manage_script and
// run_script take name, source, command and owner_email as strings, args as
// an object and wait_seconds as a number.

// personaLibrary3191 is a persona the administrator's key does not hold and the
// owner's and the peer's do.
const personaLibrary3191 = "collaborator"

// file3191 is a file one criterion created.
type file3191 struct{ id, uri, content string }

// create3191 files content, in the caller's own library unless where names
// another.
func create3191(t *testing.T, c *client, content string, where map[string]any) file3191 {
	t.Helper()
	args := map[string]any{
		"action": "create", "path": "acceptance/issue-3191", "filename": "rates-" + unique1579() + ".json",
		"display_name": "Acceptance 3191", "description": "Acceptance #3191: a file read by its address.",
		"content": content, "content_type": "application/json",
	}
	maps.Copy(args, where)
	out := c.call("manage_resource", args)
	f := file3191{id: asString(out["resource_id"]), uri: asString(out["uri"]), content: content}
	if f.id == "" || f.uri == "" {
		t.Fatalf("filing the resource: %v", out)
	}
	t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, "/api/v1/resources/"+f.id, http.NoBody) })
	return f
}

// body3191 is a JSON document no other file holds.
func body3191(label string) string {
	return fmt.Sprintf(`{"acc-3191-%s":"%s"}`, label, unique1579())
}

// read3191 is resources/read at an address: the content, or what the refusal
// says with the address taken out of it.
func read3191(c *client, uri string) (content, refusal string) {
	c.t.Helper()
	res, err := c.session.ReadResource(c.ctx, &mcp.ReadResourceParams{URI: uri})
	if err != nil {
		return "", strings.ReplaceAll(err.Error(), uri, "<address>")
	}
	if len(res.Contents) != 1 || res.Contents[0].URI != uri {
		c.t.Fatalf("resources/read of %s: %v", uri, asJSON(res))
	}
	return res.Contents[0].Text + string(res.Contents[0].Blob), ""
}

// listed3191 is whether resources/list offers the address. Each replica lists
// the files it was told of as they were filed, so the stack behind the proxy is
// asked several times, another request in between moving to the next replica.
func listed3191(c *client, uri string) bool {
	c.t.Helper()
	const asks = 6
	for n := range asks {
		if n%2 == 1 {
			if _, err := c.session.ListPrompts(c.ctx, nil); err != nil {
				c.t.Fatalf("prompts/list: %v", err)
			}
		}
		for r, err := range c.session.Resources(c.ctx, nil) {
			if err != nil {
				c.t.Fatalf("resources/list: %v", err)
			}
			if r.URI == uri {
				return true
			}
		}
	}
	return false
}

// surfaces3191 is whether each surface answers the caller the file.
func surfaces3191(c *client, f file3191) map[string]bool {
	c.t.Helper()
	content, _ := read3191(c, f.uri)
	got := map[string]bool{"resources/read": content == f.content}
	if content != "" && content != f.content {
		c.t.Errorf("resources/read of %s answered %q", f.uri, content)
	}
	for name, ref := range map[string]string{"by reference": "mcp:resource:" + f.id, "by address": f.uri} {
		got["manage_resource get "+name] = c.call("manage_resource", map[string]any{"action": "get", "reference": ref})["found"] == true
		fetched := c.call("fetch", map[string]any{"reference": ref, "purpose": "Reading a file through every surface that serves it (acceptance 3191)."})
		got["fetch "+name] = fetched["found"] == true && strings.Contains(asJSON(fetched), strings.Trim(asJSON(f.content), `"`))
	}
	return got
}

// TestIssue3191_AnAdministratorReadsTheFileTheyFiled: an administrator files in
// the library of a persona they do not hold and reads the content at the
// address the create returned.
func TestIssue3191_AnAdministratorReadsTheFileTheyFiled(t *testing.T) {
	admin := connect(t)
	f := create3191(t, admin, body3191("admin"), map[string]any{"scope": "persona", "scope_id": personaLibrary3191})
	if content, refusal := read3191(admin, f.uri); content != f.content {
		t.Errorf("resources/read of %s answered %q, refused with %q", f.uri, content, refusal)
	}
	if listed3191(admin, f.uri) {
		t.Error("resources/list offers an administrator a file of a library they are not in")
	}
}

// TestIssue3191_AShareReadsUntilItIsRevoked: a person a file in someone else's
// library is shared with reads it at its address, and once the share is revoked
// is told what they are told of an address with nothing at it.
func TestIssue3191_AShareReadsUntilItIsRevoked(t *testing.T) {
	owner, peer := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	f := create3191(t, owner, body3191("shared"), nil)
	_, absent := read3191(peer, f.uri+"x")
	if content, refusal := read3191(peer, f.uri); content != "" || refusal != absent {
		t.Fatalf("before the share it answered %q, refused with %q; an absent address with %q", content, refusal, absent)
	}
	status, share := issue2258Share(t, owner, f.id, map[string]any{"shared_with_email": devPeerEmailAddr, "permission": "viewer"})
	if !succeeded(status) {
		t.Fatalf("sharing: %d %v", status, share)
	}
	if content, refusal := read3191(peer, f.uri); content != f.content {
		t.Errorf("the person it is shared with: %q, refused with %q", content, refusal)
	}
	if listed3191(peer, f.uri) {
		t.Error("resources/list offers a shared file of a library they are not in")
	}
	if !listed3191(owner, f.uri) {
		t.Error("resources/list no longer offers the owner their own file")
	}
	_, shares := owner.rest(http.MethodGet, "/api/v1/resources/"+f.id+"/shares", http.NoBody)
	live := rows3187(t, shares, "shares")
	if len(live) != 1 {
		t.Fatalf("the file's shares: %v", shares)
	}
	if status, out := owner.rest(http.MethodDelete, "/api/v1/resources/"+f.id+"/shares/"+asString(live[0]["id"]), http.NoBody); !succeeded(status) {
		t.Fatalf("revoking: %d %v", status, out)
	}
	if content, refusal := read3191(peer, f.uri); content != "" || refusal != absent {
		t.Errorf("after the revoke it answered %q, refused with %q; an absent address with %q", content, refusal, absent)
	}
}

// TestIssue3191_EverySurfaceAnswersACallerAlike: for a member, an
// administrator, a person it is shared with and a stranger, resources/read
// serves a file exactly when manage_resource get and fetch do, and
// resources/list offers it to a member alone.
func TestIssue3191_EverySurfaceAnswersACallerAlike(t *testing.T) {
	admin, owner, peer := connect(t), connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	persona := create3191(t, admin, body3191("persona"), map[string]any{"scope": "persona", "scope_id": personaLibrary3191})
	foreign := create3191(t, admin, body3191("foreign"), map[string]any{"scope": "persona", "scope_id": "finance-executive"})
	private := create3191(t, owner, body3191("private"), nil)
	shared := create3191(t, owner, body3191("share"), nil)
	if status, out := issue2258Share(t, owner, shared.id, map[string]any{"shared_with_email": devPeerEmailAddr, "permission": "viewer"}); !succeeded(status) {
		t.Fatalf("sharing: %d %v", status, out)
	}
	global := create3191(t, admin, body3191("global"), map[string]any{"scope": "global"})
	for _, tc := range []struct {
		who           string
		c             *client
		f             file3191
		opens, listed bool
	}{
		{"a member of the persona", owner, persona, true, true},
		{"an administrator outside the persona", admin, persona, true, false},
		{"a stranger to the persona", peer, foreign, false, false},
		{"the file's owner", owner, private, true, true},
		{"a stranger to the owner's library", peer, private, false, false},
		{"an administrator and a person's file", admin, private, true, false},
		{"a person it is shared with", peer, shared, true, false},
		{"anybody and a global file", peer, global, true, true},
	} {
		for surface, opens := range surfaces3191(tc.c, tc.f) {
			if opens != tc.opens {
				t.Errorf("%s, %s: opens is %v, want %v", tc.who, surface, opens, tc.opens)
			}
		}
		if got := listed3191(tc.c, tc.f.uri); got != tc.listed {
			t.Errorf("%s: resources/list offers it is %v, want %v", tc.who, got, tc.listed)
		}
	}
}

// TestIssue3191_AScriptReadsAndScansTheFileItFiled: a saved script files into
// the library of a persona its author does not hold and, in the same run,
// reads the bytes by address and by reference and gets a verdict on them.
func TestIssue3191_AScriptReadsAndScansTheFileItFiled(t *testing.T) {
	admin := connect(t)
	name := "acc-3191-files-" + unique1579()
	folder := "acceptance/issue-3191-" + unique1579()
	source := fmt.Sprintf(`BODY = '{"rate": 4.25}'

def main():
    """Files a rate card and reads it back."""
    made = platform.call("manage_resource", {
        "action": "create", "if_exists": "replace", "scope": "persona", "scope_id": %q,
        "path": %q, "filename": "rates.json", "display_name": "Rates", "description": "Acceptance #3191.",
        "content": BODY, "content_type": "application/json",
    })
    platform.result({
        "address": platform.read_resource(made["uri"]).bytes == bytes(BODY),
        "reference": platform.read_resource(made["reference"]).bytes == bytes(BODY),
        "scans": [platform.scan(resource=made["uri"])["verdict"], platform.scan(resource=made["reference"])["verdict"]],
    })
`, personaLibrary3191, folder)
	admin.saveScript(map[string]any{"command": "create", "name": name, "description": "Acceptance #3191.", "source": source}, nil)
	t.Cleanup(func() {
		_, _, _ = admin.callRaw("manage_script", map[string]any{"command": "delete", "name": name})
		_, _, _ = admin.callRaw("manage_resource", map[string]any{
			"action": "delete", "scope": "persona", "scope_id": personaLibrary3191, "path": folder, "filename": "rates.json",
		})
	})
	run := admin.call("run_script", map[string]any{"name": name, "wait_seconds": 120})
	got := asMap(run["result"])
	if run["status"] != "succeeded" || got["address"] != true || got["reference"] != true || asJSON(got["scans"]) != `["clean","clean"]` {
		t.Errorf("the run read and scanned: %v", run)
	}
}

// TestIssue3191_ARunReadsAsItsAuthorAndNotAsWhoStartedIt: an administrator
// starting another person's script gives it none of what they may open, by
// address, by reference or in a scan, and nothing of the file is in the run.
func TestIssue3191_ARunReadsAsItsAuthorAndNotAsWhoStartedIt(t *testing.T) {
	admin, owner := connect(t), connectAs(t, devOwnerAPIKey)
	secret := create3191(t, admin, body3191("admins"), nil)
	own := create3191(t, owner, body3191("owners"), nil)
	name := "acc-3191-starter-" + unique1579()
	owner.saveScript(map[string]any{
		"command": "create", "name": name, "description": "Acceptance #3191.",
		"source": "def main():\n    \"\"\"Scans and then reads a file.\"\"\"\n    print(platform.scan(resource=run.params[\"ref\"]))\n" +
			"    platform.result(str(platform.read_resource(run.params[\"ref\"]).bytes))\n",
		"params": []any{map[string]any{"name": "ref", "type": "string", "required": true, "description": "The file to read."}},
	}, map[string]any{"ref": own.uri})
	t.Cleanup(func() { _, _, _ = owner.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	start := func(ref string) map[string]any {
		return admin.call("run_script", map[string]any{"name": name, "owner_email": devOwnerEmail, "args": map[string]any{"ref": ref}, "wait_seconds": 120})
	}
	if run := start(own.uri); run["status"] != "succeeded" || run["result"] != own.content {
		t.Fatalf("the author's own file: %v", run)
	}
	for _, ref := range []string{secret.uri, "mcp:resource:" + secret.id} {
		run := start(ref)
		if run["status"] != "failed" || !strings.Contains(asJSON(run["log"]), `error`) {
			t.Errorf("a run of the owner's script opened the administrator's %s: %v", ref, run)
		}
		noCanary(t, "the run", []byte(asJSON(run)), map[string]string{"administrator's file": secret.content})
	}
}
