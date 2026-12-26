//go:build integration

package acceptance

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"
)

// #3100: the people who already have access to an asset or a collection are
// those it belongs to or is shared with. An administrator opens the page of
// every asset (#3626) and collection (#3361), and that is not a share. So
// notify publish with access=share gives an administrator recipient a share, as
// it gives anyone else; and a mention or a reply on an item never tells an
// administrator it is not shared with.
//
// The administrator is a person signed in through Keycloak holding the
// dp_admin role, so the user directory records them under the admin persona,
// as the deployment's administrators are.
//
// Wire forms: notify's people is sent as a JSON list holding an address and as
// a string holding an address; access is sent as the string "share" and left
// out (its default is share). The thread routes take JSON objects whose body is
// a string naming people as @local(domain).

// admin3100 is a person on the admin persona with a portal session.
func admin3100(t *testing.T, admin *client, label string) externalSession {
	t.Helper()
	email := kcPerson2290(t, "dp_admin", "3100-"+label)
	t.Cleanup(func() { admin.rest(http.MethodDelete, "/api/v1/admin/users/"+email, http.NoBody) })
	s := signIn2290(t, email)
	issue2290Recorded(t, admin, email, "admin")
	return s
}

// status3100 is what the person's GET of a portal path answers.
func status3100(t *testing.T, s externalSession, path string) int {
	t.Helper()
	status, _ := s.do(t, http.MethodGet, path, nil)
	return status
}

// permission3100 is what a share gives the administrator on an asset they
// open, "" without a share.
func permission3100(t *testing.T, s externalSession, path string) string {
	t.Helper()
	status, asset := s.do(t, http.MethodGet, path, nil)
	if status != http.StatusOK || asset["is_owner"] != false {
		t.Fatalf("%s reading %s: %d %v; want an asset of somebody else", s.email, path, status, asset)
	}
	permission, _ := asset["share_permission"].(string)
	return permission
}

// about3100 is the person's Inbox rows about an item, by its id or its title.
func about3100(t *testing.T, s externalSession, id, title string) []map[string]any {
	t.Helper()
	status, body := s.do(t, http.MethodGet, "/api/v1/portal/notifications?per_page=200", nil)
	if status != http.StatusOK {
		t.Fatalf("%s reading their Inbox: %d %v", s.email, status, body)
	}
	var out []map[string]any
	for _, r := range asList(body["data"]) {
		if r["item_id"] == id || r["item_title"] == title {
			out = append(out, r)
		}
	}
	return out
}

// TestIssue3100_PublishGivesAnAdministratorAShare: an owner who is not an
// administrator publishes their asset to an administrator who holds no grant.
// The administrator is given a viewer share, is told, and opens the asset
// through the portal route as one it is shared with; an administrator the asset
// was not sent to opens it without a share.
func TestIssue3100_PublishGivesAnAdministratorAShare(t *testing.T) {
	m := newTeam3044(t, nil)
	owner := m.person("owner")
	bystander := admin3100(t, m.admin, "bystander")
	for name, args := range map[string]map[string]any{
		"people as a list, access share": {"access": "share"},
		"people as a string, no access":  {},
	} {
		t.Run(name, func(t *testing.T) {
			recipient := admin3100(t, m.admin, "recipient")
			assetID, title := asset2906(t, owner, "3100")
			path := "/api/v1/portal/assets/" + assetID
			if got := permission3100(t, recipient, path); got != "" {
				t.Fatalf("before the publish the administrator has %q on the asset, want no share", got)
			}

			args["action"], args["asset"] = "publish", assetID
			if _, isShare := args["access"]; isShare {
				args["people"] = []any{recipient.email}
			} else {
				args["people"] = recipient.email
			}
			out := owner.mcp.call("notify", args)
			if got := byPerson3044(out["recipients"])[recipient.email]; got["access"] != "given" {
				t.Errorf("notify answered %v; want the administrator given access", out)
			}
			if shares := shares3044(t, owner, assetID); shares[recipient.email] != "viewer" {
				t.Errorf("shares = %v; want a viewer share for %s", shares, recipient.email)
			}
			if got := permission3100(t, recipient, path); got != "viewer" {
				t.Errorf("after the publish the administrator has %q on the asset, want viewer", got)
			}
			awaitInbox(t, sessionInbox(t, recipient), recipient.email, title, 1)
			if got := permission3100(t, bystander, path); got != "" {
				t.Errorf("an administrator the asset was not sent to has %q on it", got)
			}
		})
	}
}

// TestIssue3100_AMentionNeverReachesAnAdministratorWithoutAShare: on an asset
// and on a collection, the owner opens a thread naming a person the item is
// shared with and an administrator it is not shared with. The person is told;
// the administrator is not, and finds the thread only on the item's page.
func TestIssue3100_AMentionNeverReachesAnAdministratorWithoutAShare(t *testing.T) {
	m := newTeam3044(t, nil)
	owner, reader := m.person("owner"), m.person("reader")
	outsider := admin3100(t, m.admin, "outsider")
	body := fmt.Sprintf("Please look at this %s and %s.", mentionOf(reader.email), mentionOf(outsider.email))

	assetID, title := asset2906(t, owner, "3100-mention", reader.email)
	assetThread := thread2906(t, owner.externalSession, assetID, body)
	awaitAbout3100(t, reader, assetID, title)
	if rows := about3100(t, outsider, assetID, title); len(rows) != 0 {
		t.Errorf("an administrator the asset is not shared with was told of its thread: %v", rows)
	}
	if got := status3100(t, outsider, "/api/v1/portal/threads/"+assetThread); got != http.StatusOK {
		t.Errorf("the administrator's GET of a thread on an asset they open answered %d, want 200", got)
	}

	collName := fmt.Sprintf("acc-3100 collection %d", time.Now().UnixNano())
	status, created := owner.do(t, http.MethodPost, "/api/v1/portal/collections", map[string]any{"name": collName, "description": "Acceptance #3100."})
	collID, _ := created["id"].(string)
	if status != http.StatusCreated || collID == "" {
		t.Fatalf("creating the collection: %d %v", status, created)
	}
	t.Cleanup(func() {
		// t.Context() is canceled by the time a cleanup runs.
		req, err := http.NewRequestWithContext(context.Background(), http.MethodDelete, baseURL()+"/api/v1/portal/collections/"+collID, nil)
		if err != nil {
			return
		}
		req.Header.Set("X-CSRF-Token", owner.csrf)
		if res, err := owner.hc.Do(req); err == nil {
			_ = res.Body.Close()
		}
	})
	if status, out := owner.do(t, http.MethodPost, "/api/v1/portal/collections/"+collID+"/shares", map[string]any{
		"shared_with_email": reader.email, "permission": "viewer",
	}); status != http.StatusCreated && status != http.StatusOK {
		t.Fatalf("sharing the collection: %d %v", status, out)
	}
	// An administrator opens every collection (#3361), and is told of a thread
	// on it no more than of one on an asset.
	if got := status3100(t, outsider, "/api/v1/portal/collections/"+collID); got != http.StatusOK {
		t.Fatalf("the administrator's GET of the collection answered %d, want 200", got)
	}
	status, thread := owner.do(t, http.MethodPost, "/api/v1/portal/threads", map[string]any{
		"kind": "comment", "target_type": "collection", "collection_id": collID, "body": body,
	})
	collThread, _ := thread["id"].(string)
	if status != http.StatusCreated || collThread == "" {
		t.Fatalf("opening a thread on the collection: %d %v", status, thread)
	}
	awaitAbout3100(t, reader, collID, collName)
	if rows := about3100(t, outsider, collID, collName); len(rows) != 0 {
		t.Errorf("an administrator the collection is not shared with was told of its thread: %v", rows)
	}
	if got := status3100(t, outsider, "/api/v1/portal/threads/"+collThread); got != http.StatusOK {
		t.Errorf("the administrator's GET of a thread on a collection they open answered %d, want 200", got)
	}
}

// awaitAbout3100 polls the person's Inbox until it holds a mention of them on
// the item. A share of the item writes a row of its own, so the mention is
// told apart by its category.
func awaitAbout3100(t *testing.T, p person2906, id, title string) {
	t.Helper()
	waitFor(t, fmt.Sprintf("%s told of the thread on %s", p.email, id), func() (bool, string) {
		rows := about3100(t, p.externalSession, id, title)
		return countCategory(rows, "mention") > 0, fmt.Sprintf("%d rows: %v", len(rows), rows)
	})
}
