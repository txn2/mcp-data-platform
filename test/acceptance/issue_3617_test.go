//go:build integration

package acceptance

import (
	"net/http"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Issue #3617: a person's prompts and memory records are theirs however their
// address is written, in the portal and over MCP, and nobody else's.
//
// Wire forms: manage_prompt and memory_manage take their command, name and id as
// strings; nothing used here admits a second form.

// written3617 is the owner's address as an identity provider can also send it.
const written3617 = "Asset.Owner@Example.COM"

// TestIssue3617_APromptKeepsItsOwner: the owner lists, reads and changes a
// prompt kept under their address in capitals, in the portal and over MCP, and
// the peer does none of it.
func TestIssue3617_APromptKeepsItsOwner(t *testing.T) {
	owner, peer, db := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey), issue1904DB(t)
	name := nonce("acc3617-")
	id := asString(owner.promptMade(name, "Say hello.", nil)["id"])
	issue1904Exec(t, db, `UPDATE prompts SET owner_email = $2 WHERE id = $1`, id, written3617)

	if status, out := owner.rest(http.MethodGet, promptsAPI+"/"+id+"/versions", http.NoBody); status != http.StatusOK {
		t.Errorf("the owner's versions in the portal: %d %v", status, out)
	}
	if got := owner.promptText("personal-"+name, nil); got != "Say hello." {
		t.Errorf("prompts/get answers %q", got)
	}
	if !lists3617(owner, "personal-"+name) || lists3617(peer, "personal-"+name) {
		t.Errorf("prompts/list: the owner %v, the peer %v; want true and false", lists3617(owner, "personal-"+name), lists3617(peer, "personal-"+name))
	}
	if status, out := peer.rest(http.MethodGet, promptsAPI+"/"+id+"/versions", http.NoBody); status == http.StatusOK {
		t.Errorf("the peer reads the versions: %v", out)
	}
	if res, _, err := peer.callRaw("manage_prompt", map[string]any{"command": "update", "name": name, "content": "Mine now."}); err == nil && !res.IsError {
		t.Error("the peer changed the prompt")
	}
	owner.call("manage_prompt", map[string]any{"command": "update", "name": name, "content": "Say good day."})
	if got := owner.promptText("personal-"+name, nil); got != "Say good day." {
		t.Errorf("after the owner's change prompts/get answers %q", got)
	}
}

// lists3617 reports whether prompts/list gives the person a prompt.
func lists3617(c *client, name string) bool {
	c.t.Helper()
	for p, err := range c.session.Prompts(c.ctx, &mcp.ListPromptsParams{}) {
		if err != nil {
			c.t.Fatalf("prompts/list: %v", err)
		}
		if p.Name == name {
			return true
		}
	}
	return false
}

// TestIssue3617_AMemoryKeepsItsOwner: the same for a memory record.
func TestIssue3617_AMemoryKeepsItsOwner(t *testing.T) {
	owner, peer, db := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey), issue1904DB(t)
	id := captureMemory1625(t, owner, "The north store closes early on Sunday, "+nonce("acc3617")+".", "personal_preference", nil)
	issue1904Exec(t, db, `UPDATE memory_records SET created_by = $2 WHERE id = $1`, id, written3617)

	for who, tc := range map[string]struct {
		c    *client
		want bool
	}{"the owner": {owner, true}, "the peer": {peer, false}} {
		status, _ := tc.c.rest(http.MethodGet, "/api/v1/portal/memory/records/"+id, http.NoBody)
		if got := status == http.StatusOK; got != tc.want {
			t.Errorf("%s opens the record in the portal: %d", who, status)
		}
		found := named(listOf(tc.c.call("memory_manage", map[string]any{"command": "list", "limit": 100}), "records"), "id", id) != nil
		if found != tc.want {
			t.Errorf("%s has the record in memory_manage list: %v, want %v", who, found, tc.want)
		}
	}
	if res, _, err := peer.callRaw("memory_manage", map[string]any{"command": "forget", "id": id}); err == nil && !res.IsError {
		t.Error("the peer made the platform forget the record")
	}
	owner.call("memory_manage", map[string]any{"command": "forget", "id": id})
}
