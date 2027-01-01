//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3762: the words an agent reads before it writes a script say
// that the platform alerts people when a run fails that nobody waits for, who
// gets the alert and where an administrator adds people, and a run stopped at
// its time limit, which could send nothing itself, does alert them. The setting
// has its place in the portal under Admin, Settings, Failed runs.
//
// Wire forms: manage_script takes command, name, description, source, cron and
// timezone as strings; fetch takes reference as a string; the script-run-alert
// route takes recipients as an object of lists of strings.

func TestIssue3762_TheHelpAndThePageNameTheAlert(t *testing.T) {
	c := connect(t)
	for what, said := range map[string]string{
		"help": asString(c.call("manage_script", map[string]any{"command": "help"})["failed_runs"]),
		"the page": strings.ReplaceAll(asJSON(c.call("fetch", map[string]any{
			"reference": "mcp:knowledge_page:platform-writing-managed-scripts", "purpose": "Acceptance #3762: who a failed run alerts.",
		})), `\n`, " "),
	} {
		for _, want := range []string{"alerts the script's owner", "Admin, Settings, Failed runs", "people, personas and channels"} {
			if !strings.Contains(said, want) {
				t.Errorf("%s does not say %q: %.600s", what, want, said)
			}
		}
	}
}

// TestIssue3762_ARunStoppedAtItsTimeLimitAlerts: a scheduled run is stopped at
// the deployment's run_timeout, and its owner and the channel chosen under
// Failed runs are each told once.
func TestIssue3762_ARunStoppedAtItsTimeLimitAlerts(t *testing.T) {
	p := newPlatformOf3698(t, strings.Replace(config3698,
		"    enabled: false\nnotifications:\n  enabled: false", "    enabled: true\n    run_timeout: 5s\n    max_steps: 100000000000\nnotifications:\n  enabled: true", 1))
	putChannel(t, p.admin, "ops3762", map[string]any{"kind": "email", "recipients": []string{"ops3762@example.com"}})
	putSettings(t, p.admin, "/api/v1/admin/settings/script-run-alert", alertChannels("ops3762"))

	// With more than six seconds left, as a draft has, it ends at once; a run
	// here has five, and works on until it is stopped.
	name := fmt.Sprintf("acc-3762-%d", time.Now().UnixNano())
	p.admin.saveScript(map[string]any{
		"command": "create", "name": name, "description": "Acceptance #3762: outlasts a run's time.",
		"source": "def main():\n    \"\"\"Counts the orders.\"\"\"\n    orders = 1 if platform.remaining_ms() > 6000 else 2000000000\n    for _ in range(orders):\n        pass\n",
	}, nil)
	p.admin.scheduleSet(name, "0 3 * * *", "UTC", nil)
	// The key that saved it belongs to nobody, whom no alert reaches.
	p.exec(t, `INSERT INTO users (email, roles, confirmed, email_verified, roles_seen_at, last_seen_at) VALUES ('dana3762@example.com', '["admin"]', TRUE, TRUE, NOW(), NOW())`,
		`UPDATE scripts SET owner_email = 'dana3762@example.com' WHERE name = '`+name+`'`,
		`UPDATE script_schedules SET next_run_at = NOW() - INTERVAL '1 second'`)

	run := awaitRun1986(t, p.admin, name, "a scheduled run that failed", func(r map[string]any) bool {
		return r["trigger"] == "schedule" && r["status"] == "failed"
	})
	if said := asJSON(run); !strings.Contains(said, "time limit") && !strings.Contains(said, "deadline") && !strings.Contains(said, "timed out") {
		t.Errorf("the run did not fail on its time limit: %s", said)
	}
	told := func(where string, args ...any) (n int) {
		if err := p.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM notifications WHERE `+where, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	waitFor(t, "the owner and the channel to be told", func() (bool, string) {
		owner := told(`recipient = 'dana3762@example.com' AND payload->>'kind' = 'script_run' AND payload->>'item_id' = $1`, run["run_id"])
		channel := told(`channel = 'ops3762' AND payload::text LIKE '%' || $1 || '%'`, name)
		return owner == 1 && channel == 1, fmt.Sprintf("the owner %d times, the channel %d times", owner, channel)
	})
	if status, got := p.admin.rest(http.MethodGet, "/api/v1/admin/settings/script-run-alert", http.NoBody); status != http.StatusOK || !strings.Contains(asJSON(got), "ops3762") {
		t.Errorf("the setting answers %d %v", status, got)
	}
}
