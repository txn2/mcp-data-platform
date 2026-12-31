//go:build integration

package acceptance

import (
	"net/http"
	"os"
	"strings"
	"testing"
)

// Acceptance for #3747: the notification of a share, opened in the Inbox, shows
// what was shared: an asset, a collection, and an asset shared with a persona
// the reader has. The case clicks in a browser (ui/e2e/search-links), at the
// address the notification's link names, as on every deployment. That each kind
// of notification leads somewhere is ui/src/lib/portalRoutes.test.ts.
//
// Wire forms: a share is a JSON object of strings.

func TestIssue3747_TheNotificationOfAShareOpensWhatWasShared(t *testing.T) {
	c, peer := connect(t), connectAs(t, keyPeer2892)
	word := "acc3747x" + unique1579()
	_, me := peer.rest(http.MethodGet, "/api/v1/portal/me", http.NoBody)
	persona := asString(me["persona"])
	if persona == "" {
		t.Fatalf("the peer has no persona: %v", me)
	}
	report, summary := save2507(t, c, word+" report"), save2507(t, c, word+" summary")
	pack := collection1832(t, c, word+" pack", []any{map[string]any{"title": "Reports", "items": []any{map[string]any{"asset_id": report}}}})
	for path, with := range map[string]map[string]any{
		"assets/" + report:    {"shared_with_email": emailPeer2892, "permission": "viewer"},
		"collections/" + pack: {"shared_with_email": emailPeer2892, "permission": "viewer"},
		"assets/" + summary:   {"shared_with_persona": persona, "permission": "viewer"},
	} {
		if status, out := c.rest(http.MethodPost, "/api/v1/portal/"+path+"/shares", jsonBody(t, with)); status != http.StatusCreated {
			t.Fatalf("sharing %s: %d %v", path, status, out)
		}
	}

	port := os.Getenv("DEV_API_PORT")
	if port == "" {
		port = "8080"
	}
	base := "http://localhost:" + port
	waitFor(t, "the notifications of the three shares", func() (bool, string) {
		_, got := peer.rest(http.MethodGet, "/api/v1/portal/notifications?per_page=50", http.NoBody)
		at := 0
		for _, n := range rows(t, got, "data") {
			if strings.HasPrefix(asString(n["item_title"]), word) && strings.HasPrefix(asString(n["link"]), base+"/portal/view/") {
				at++
			}
		}
		return at == 3, firstRunes(asJSON(got), 900)
	})
	playwright3706(t, "search-links", "the notification of a share opens what was shared", "SEARCH_WORD="+word, "PORTAL_BASE_URL="+base, "PORTAL_API_KEY="+keyPeer2892)
}
