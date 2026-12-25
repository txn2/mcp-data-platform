//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3505: the Channels page says what each channel did lately and what
// uses it, and its limits are refused in words.
//
// Wire forms: PUT /api/v1/admin/notification-channels/{name} takes a JSON object
// with max_per_hour as a number and repeat_after as a string; GET
// /api/v1/admin/settings/channels/chats takes kind and connection as strings.

func TestIssue3505_AChannelSaysWhatUsesItAndItsLimits(t *testing.T) {
	c := connect(t)
	name := "acc-3505-" + unique1579()
	body := map[string]any{"kind": "email", "recipients": []string{devOwnerEmail}, "description": "Acceptance"}
	putChannel(t, c, name, body)
	t.Cleanup(func() { deleteChannel(t, c, name) })
	found := false
	for _, ch := range rows(t, facts3502(c, "channels"), "channels") {
		if ch["name"] == name {
			_, isList := ch["used_by"].([]any)
			found = isList
		}
	}
	if !found {
		t.Errorf("the channel is not among the figures of the page")
	}
	if section3502(c, "channels")["versions"] == nil {
		t.Error("a channel has no version to save with")
	}
	const chats = "/api/v1/admin/settings/channels/chats"
	if status, out := c.rest(http.MethodGet, chats+"?kind=webhook&connection=x", http.NoBody); status != http.StatusBadRequest {
		t.Errorf("a kind without chat channels: %d %v", status, out)
	}
	if status, out := c.rest(http.MethodGet, chats+"?kind=slack&connection=no-such-connection", http.NoBody); status != http.StatusBadRequest || !strings.Contains(asString(out["detail"]), "no-such-connection") {
		t.Errorf("a connection that does not exist: %d %v", status, out)
	}
	for field, bad := range map[string]any{"max_per_hour": 10_001, "repeat_after": "500ms", "description": strings.Repeat("a", 301)} {
		in := map[string]any{"kind": "email", "recipients": []string{devOwnerEmail}, field: bad}
		if status, out := c.rest(http.MethodPut, "/api/v1/admin/notification-channels/"+name, jsonBody(t, in)); status != http.StatusBadRequest {
			t.Errorf("%s of %v answered %d %v", field, bad, status, out)
		}
	}
}
