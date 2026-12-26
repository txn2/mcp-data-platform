//go:build integration

package platformfeedbackapi

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A channel of addresses is one line on the page of a post, with what is worst
// among them wherever that one stands.
func TestAChannelOfAddresses_RealDB(t *testing.T) {
	r := newRig(t)
	for _, tc := range []struct{ post, statuses, want string }{
		{"b1", "sent failed pending", "failed"}, {"b2", "failed sent sent", "failed"}, {"b3", "sent sent sending", "waiting"}, {"b4", "sent sent", "sent"},
	} {
		r.post(tc.post, "blocked", "", "open", 1, "analyst")
		for i, status := range strings.Fields(tc.statuses) {
			r.sent(tc.post, "platform-team", string(rune('a'+i))+"@example.com", status, "")
		}
		var page Page
		r.ask("GET", "/"+tc.post+"/page", "", &page)
		require.Len(t, page.Channels, 1, tc.statuses)
		assert.Empty(t, page.People, tc.statuses)
		assert.Equal(t, tc.want, page.Channels[0].Status, tc.statuses)
		assert.Equal(t, tc.want == "failed", page.Channels[0].Error != "", tc.statuses)
		assert.True(t, page.Channels[0].CanResend, tc.statuses)
	}
}

func TestAPageRefusesAnOrderThatIsNotThere_RealDB(t *testing.T) {
	r := newRig(t)
	r.post("b1", "blocked", "", "open", 1, "analyst")
	for _, path := range []string{"/b1/page?sort=who", "/b1/page?f.colour=red", "/b1/reports?sort=who"} {
		assert.Equal(t, 400, r.ask("GET", path, "", nil), path)
	}
}

func TestTheOrdersOfWhoWasAsked_RealDB(t *testing.T) {
	r := newRig(t)
	r.post("b1", "blocked", "", "open", 1, "analyst")
	r.exec(`INSERT INTO platform_feedback_reports (feedback_id, persona, reported_at) SELECT 'b1', 'quiet', NOW() - INTERVAL '1 day' FROM generate_series(1, 2)`)
	r.exec(`INSERT INTO audit_logs (success, id, timestamp, tool_name, persona, feedback_prompt)
		SELECT TRUE, replace(gen_random_uuid()::text, '-', ''), NOW() - INTERVAL '1 day', 'trino_query', p, k FROM (VALUES
			('analyst', 'refusal', 3), ('store', 'refusal', 1), ('analyst', 'missing', 1), ('store', 'missing', 2),
			('analyst', 'gate', 2), ('store', 'gate', 1), ('analyst', 'pattern:paging', 1), ('store', 'pattern:paging', 2)) v (p, k, n), generate_series(1, n)`)
	for sort, want := range map[string]string{
		"name": "analyst quiet store", "-refusal": "analyst store quiet", "-missing": "store analyst quiet", "-gate": "analyst store quiet",
		"pattern": "quiet analyst store", "all": "quiet store analyst", "-reports": "quiet analyst store",
		"per_100": "quiet store analyst", "-per_100": "analyst store quiet",
	} {
		var got AskedList
		r.ask("GET", "/asked/list?sort="+sort, "", &got)
		names := make([]string, 0, len(got.Items))
		for _, a := range got.Items {
			names = append(names, a.Persona)
		}
		assert.Equal(t, want, strings.Join(names, " "), sort)
	}
}
