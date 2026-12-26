//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Issue #3533: the page behind the line under an email stops nothing by being
// opened, stops one kind or all, makes it one email a day, and takes each back.
//
// Wire forms: the page takes a form of strings; a mail program's one-click POST
// carries List-Unsubscribe=One-Click. No parameter touched admits a second form.
func TestIssue3533_EmailsAreStoppedAndTurnedOnAgain(t *testing.T) {
	c := connect(t)
	const channel = "acc-3533-mail"
	stamp := time.Now().UnixNano()
	to := fmt.Sprintf("acc-3533-%d@client.example", stamp)
	putChannel(t, c, channel, map[string]any{"kind": "email", "recipients": []string{to}})
	t.Cleanup(func() { deleteChannel(t, c, channel) })
	marker := fmt.Sprintf("acc-3533 %d", stamp)
	c.call("notify", map[string]any{"action": "send", "channel": channel, "title": marker, "body": "Totals"})
	link := unsubscribeLink2906(t, mailTo2743(t, marker, to))

	press := func(act, from string) string {
		t.Helper()
		form := url.Values{"act": {act}}
		if from != "" {
			form.Set("from", from)
		}
		status, page := unsubscribe2906(t, http.MethodPost, link, form)
		if status != http.StatusOK {
			t.Fatalf("pressing %s: %d\n%.600s", act, status, page)
		}
		return page
	}
	open := func() string {
		t.Helper()
		status, page := unsubscribe2906(t, http.MethodGet, link, nil)
		if status != http.StatusOK {
			t.Fatalf("opening the page: %d", status)
		}
		oneCard(t, "the page", page)
		return page
	}

	for range 2 { // a mail scanner opens it first
		says3532(t, "the question", open(), "Stop emails about messages in channels?", to)
	}
	says3532(t, "one kind stopped", press("one", ""), "These emails are turned off", "Turn on again", "Stop all other emails too")
	says3532(t, "opened later", open(), "These emails are already turned off")
	says3532(t, "turned on", press("back", ""), "Emails are turned on")
	says3532(t, "asked again", open(), "Stop emails about messages in channels?")
	says3532(t, "one a day", press("day", ""), "Daily email turned on", "Undo")
	says3532(t, "undone", press("undo", ""), "Previous settings restored")
	says3532(t, "all stopped", press("all", ""), "All emails are turned off")
	says3532(t, "all turned on", press("back", "all"), "Emails are turned on")

	status, page := unsubscribe2906(t, http.MethodGet, baseURL()+"/portal/notifications/unsubscribe?tok=cut", nil)
	if status != http.StatusBadRequest || !strings.Contains(page, "This link is incomplete") || strings.Contains(page, to) {
		t.Errorf("a cut link: %d\n%.600s", status, page)
	}
	if status, _ := unsubscribe2906(t, http.MethodPost, link, url.Values{"List-Unsubscribe": {"One-Click"}}); status != http.StatusOK {
		t.Errorf("a mail program's one click: %d", status)
	}
	says3532(t, "after one click", open(), "These emails are already turned off")
}
