//go:build integration

package acceptance

import (
	"net/http"
	"testing"
	"time"
)

// Acceptance for #3495: a mailbox source's page reminds the person who has the
// password, counts the messages a re-read would read, and says who it waits
// for.
//
// Wire forms: remind and reread/stop take no body; reread/count takes a query
// of strings. No parameter admits a second form.

func TestIssue3495_ThePersonIsReminded(t *testing.T) {
	c := connect(t)
	folder, run := folder3129(t)
	name := "acc3495-" + run
	issue1870Create(t, c, source3129(t, name, folder, "asset.owner@example.com"))
	path := adminWebhooks + "sources/" + name
	if page := c.got(path + "/page"); page["waits_for"] != "asset.owner@example.com" || page["reminded_at"] != nil {
		t.Fatalf("a source that waits for its password: %v", page)
	}
	status, out := c.rest(http.MethodPost, path+"/remind", http.NoBody)
	if status != http.StatusOK || out["to"] != "asset.owner@example.com" {
		t.Fatalf("reminding: %d %v", status, out)
	}
	if status, _ := c.rest(http.MethodPost, path+"/remind", http.NoBody); status != http.StatusTooManyRequests {
		t.Errorf("a second reminder at once: %d", status)
	}
	if page := c.got(path + "/page"); page["reminded_at"] == nil {
		t.Errorf("the page does not say when: %v", page)
	}
	db := devDB(t)
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM notifications WHERE recipient = 'asset.owner@example.com' AND payload::text LIKE '%' || $1 || '%'`, name).Scan(&n); err != nil || n != 1 {
		t.Errorf("the messages to the person: %d %v", n, err)
	}
	recorded(t, "webhook_password_reminder", name, "")
}

func TestIssue3495_TheMessagesOfAReReadAreCounted(t *testing.T) {
	c := connect(t)
	name, folder, _ := issue2247Setup(t, c)
	path := adminWebhooks + "sources/" + name
	since := time.Now().UTC().AddDate(0, 0, -1).Format(time.DateOnly)
	if out := c.got(path + "/reread/count?folder=" + folder + "&since=" + since); out["messages"] != float64(4) {
		t.Errorf("the messages since yesterday: %v", out)
	}
	if status, _ := c.rest(http.MethodPost, path+"/reread/stop", http.NoBody); status != http.StatusConflict {
		t.Errorf("stopping a re-read that does not run: %d", status)
	}
	unreadable := c.got(adminWebhooks + "refused?f.source=" + name + "&f.outcome=unreadable")
	if listIn(unreadable["items"]) == nil {
		t.Errorf("the messages that could not be read are not a list: %v", unreadable)
	}
	onlyAdministrators(t, path+"/reread/count?folder="+folder+"&since="+since)
}
