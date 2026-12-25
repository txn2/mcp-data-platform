//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3046: how each replica of the platform serves site traffic
// is shown to administrators on Admin > Dashboard > Health, over a range they
// choose, and nowhere on the Sites page. The card reads what the platform
// records itself, so it shows with no metrics backend; with recording off it
// says so. The route behind it refuses everyone who is not an administrator.
//
// Wire forms: GET /api/v1/admin/sites/traffic/replicas takes range as a query
// string, absent (24h) and as 1h, 24h, 7d and 30d; PUT
// /api/v1/admin/settings/sites takes a JSON object whose traffic_enabled is a
// boolean. No tool changed.

const replicas3046 = "/api/v1/admin/sites/traffic/replicas"

// replicaBrowser3046 runs the named case of ui/e2e/replica-traffic, signed in
// with key.
func replicaBrowser3046(t *testing.T, grep, key string) {
	t.Helper()
	root, _ := filepath.Abs("../..")
	cmd := exec.Command("npx", "playwright", "test", "--config", "e2e/replica-traffic/playwright.config.ts", "--grep", grep)
	cmd.Dir = filepath.Join(root, "ui")
	cmd.Env = append(os.Environ(), "REPLICA_BASE_URL="+baseURL(), "REPLICA_API_KEY="+key)
	out, err := cmd.CombinedOutput()
	t.Logf("playwright against %s:\n%s", baseURL(), out)
	if err != nil {
		t.Fatalf("the browser case %q failed: %v", grep, err)
	}
}

// TestIssue3046_HealthShowsWhatEachReplicaServed: once a site has been sent
// requests, the route names each replica that answered at every range, and an
// administrator reads the same figures on Health, with and without a metrics
// backend.
func TestIssue3046_HealthShowsWhatEachReplicaServed(t *testing.T) {
	s, _ := trafficSite2647(t)
	trafficOf(t, s, s.key, "?range=1h", func(m map[string]any) bool {
		total, _ := m["total"].(map[string]any)
		n, _ := total["requests"].(float64)
		return n >= 60
	})
	for query, want := range map[string]string{"": "24h", "?range=1h": "1h", "?range=24h": "24h", "?range=7d": "7d", "?range=30d": "30d"} {
		status, got := rest2559(t, keyAdmin2604, http.MethodGet, replicas3046+query, nil)
		want2559(t, "reading the replicas"+query, status, http.StatusOK, got)
		rows, _ := got["replicas"].([]any)
		if got["range"] != want || got["recording"] != true || len(rows) == 0 {
			t.Errorf("the replicas read%s answered %v; want range %s, recording, and a row for each replica", query, got["_raw"], want)
		}
	}
	for _, grep := range []string{
		"an administrator reads each replica's figures on Health",
		"the figures show with no metrics backend",
		"a failed read of the numbers leaves the rest of the Dashboard",
		"a replica that stands out is marked",
	} {
		replicaBrowser3046(t, grep, keyAdmin2604)
	}
}

// TestIssue3046_TheSitesPageShowsNoReplica: an administrator and someone who
// is not one both read a Sites page with no replica figures, which asks for
// none.
func TestIssue3046_TheSitesPageShowsNoReplica(t *testing.T) {
	for _, key := range []string{keyAdmin2604, keyOwner2604} {
		newSite2604(t, key, "listed-3046") // a list with no site has no search field
		replicaBrowser3046(t, "the Sites page shows no replica", key)
	}
}

// TestIssue3046_OnlyAnAdministratorReadsTheReplicas: the route refuses
// someone who is not an administrator at every range and names no replica,
// and they cannot open the dashboard.
func TestIssue3046_OnlyAnAdministratorReadsTheReplicas(t *testing.T) {
	for _, query := range []string{"", "?range=1h", "?range=30d"} {
		status, got := rest2559(t, keyOwner2604, http.MethodGet, replicas3046+query, nil)
		raw := fmt.Sprint(got["_raw"])
		if status != http.StatusForbidden && status != http.StatusUnauthorized {
			t.Errorf("someone who is not an administrator reading the replicas%s: %d %s", query, status, raw)
		}
		if strings.Contains(raw, "instance") || strings.Contains(raw, `"replicas"`) {
			t.Errorf("the refusal carries replica figures: %s", raw)
		}
	}
	replicaBrowser3046(t, "someone who is not an administrator cannot open the dashboard", keyOwner2604)
}

// settingWait3046 bounds how long every replica takes to read a saved setting.
const settingWait3046 = time.Minute

// TestIssue3046_RecordingOffIsSaid: with site traffic turned off, Health says
// it is not being recorded and links to the setting.
func TestIssue3046_RecordingOffIsSaid(t *testing.T) {
	const path = "/api/v1/admin/settings/sites"
	status, settings := rest2559(t, keyAdmin2604, http.MethodGet, path, nil)
	want2559(t, "reading the sites settings", status, http.StatusOK, settings)
	saved, _ := settings["settings"].(map[string]any)
	if saved == nil {
		saved = settings
	}
	next := map[string]any{}
	for k, v := range saved {
		if !strings.HasPrefix(k, "_") && k != "updated_by" && k != "updated_at" {
			next[k] = v
		}
	}
	was := next["traffic_enabled"]
	next["traffic_enabled"] = false
	status, got := rest2559(t, keyAdmin2604, http.MethodPut, path, next)
	want2559(t, "turning traffic off", status, http.StatusOK, got)
	t.Cleanup(func() {
		next["traffic_enabled"] = was
		_, _ = rest2559(t, keyAdmin2604, http.MethodPut, path, next)
	})

	// The proxy sends a request to any replica: several in a row saying it is
	// off means each has read the setting.
	deadline := time.Now().Add(settingWait3046)
	for off := 0; off < 6; {
		status, got = rest2559(t, keyAdmin2604, http.MethodGet, replicas3046, nil)
		if status == http.StatusOK && got["recording"] == false {
			off++
			continue
		}
		off = 0
		if time.Now().After(deadline) {
			t.Fatalf("the replicas read does not say recording is off: %d %v", status, got["_raw"])
		}
		time.Sleep(time.Second)
	}
	replicaBrowser3046(t, "with recording off the card says so", keyAdmin2604)
}
