package notifyrender

import (
	"strings"
	"testing"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// TestRender_VendorLibraryUntrusted tells an automation's owner that the
// catalog of a vendor library it loads is no longer trusted (#2880), names
// the automations, and says they keep running.
func TestRender_VendorLibraryUntrusted(t *testing.T) {
	r := testRenderer(t)
	email, err := r.Render([]notification.Notification{{
		Recipient: "dana@example.com", Category: notification.CategoryScriptRun,
		Payload: notification.Payload{
			Kind: notification.KindVendorLibraryUntrusted, ItemTitle: "vectorline", Message: "nightly_embed, weekly_sync",
			Link: "https://data.example.com/portal/automations/s1",
		},
	}})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if email.Subject != "The vectorline catalog is no longer trusted" {
		t.Errorf("Subject = %q", email.Subject)
	}
	for _, want := range []string{"nightly_embed, weekly_sync", "keep running the versions they load", "Open the automation"} {
		if !strings.Contains(email.HTML, want) {
			t.Errorf("HTML missing %q", want)
		}
	}
}
