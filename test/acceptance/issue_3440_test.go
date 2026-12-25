//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

// Issue #3440: Delivery history says what was sent where, and a message that
// was not sent is sent again.
//
// Wire forms: the routes take strings in the address and one JSON object. No
// parameter admits a second form. ids and reason of a resend are two ways to choose.

func TestIssue3440_AMessageThatWasNotSentIsSentAgain(t *testing.T) {
	c := connect(t)
	source := issue1996Source(t, c, 300)
	channel := issue1997Channel(t, c, issue1996Connection(t, c, issue1996SelfURL()+"/hooks/"+source, map[string]any{"hmac_preset": "platform"}), "json")
	issue2820On(t, c, channel)
	var ids []string
	issue2820Forget(t, &ids)
	trying := fmt.Sprintf("acc-3440 %d: read the orders table", time.Now().UnixNano())
	refused, text, out := issue2820Post(t, c, trying, "The catalog does not exist")
	if refused {
		t.Fatalf("the report was refused: %s", text)
	}
	ids = append(ids, fmt.Sprint(out["id"]))

	list := "/api/v1/admin/notifications/list?f.ch=" + channel
	message := func(status string) (one map[string]any) {
		waitFor(t, "the message to be "+status, func() (bool, string) {
			items := rows(t, c.got(list), "items")
			if len(items) == 0 {
				return false, "no message yet"
			}
			one = items[0]
			return one["status"] == status, fmt.Sprint(one)
		})
		return one
	}
	id := fmt.Sprint(message("sent")["id"])
	if place, _ := c.got("/api/v1/admin/notifications/" + id + "/page?f.ch=" + channel)["place"].(map[string]any); place["total"] != float64(1) {
		t.Errorf("the place of the message: %v", place)
	}
	if _, err := devDB(t).ExecContext(c.ctx, `UPDATE notifications SET status = 'failed', attempts = 5, sent_at = NULL, last_error = 'connection refused' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if one := message("failed"); one["reason_name"] == nil || one["can_resend"] != true {
		t.Errorf("the failed message reads %v", one)
	}
	status, sent := c.based(http.MethodPost, "/api/v1/admin/notifications/resend", "", map[string]any{"ids": []string{id, "999999999"}})
	if applied, _ := sent["applied"].([]any); status != http.StatusOK || len(applied) != 1 || len(rows(t, sent, "skipped")) != 1 {
		t.Fatalf("sending again: %d %v", status, sent)
	}
	message("sent")
	if batch := c.got("/api/v1/admin/notification-batches/" + fmt.Sprint(sent["batch"])); batch["total"] != float64(1) || batch["sent"] != float64(1) {
		t.Errorf("what became of them: %v", batch)
	}
	onlyAdministrators(t, list, "/api/v1/admin/notifications/"+id+"/page")
}
