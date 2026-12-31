//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3746: a site routing script answers pending for a hostname
// that is not ready yet. The platform asks again by itself, after a minute and
// then less often, once per turn with two replicas running; the site's domains,
// manage_site get and the settings show the domain as waiting with the script's
// message and since when; after an hour it is a problem; another word is
// refused as before.
//
// Wire forms: the admin integration routes take a JSON object with script_id
// as a string, interval_seconds and version as JSON numbers and approve as a
// JSON boolean; the portal's site routes take JSON objects of strings;
// manage_site takes command and site as strings. The script returns a dict
// whose status and message are strings.

const waits3746 = "Waiting for the certificate"

// routeSource3746 answers a name holding twice3746 pending the first two times
// it is asked, one holding never3746 always, and one holding word3746 with a
// word that is no status.
const routeSource3746 = `INTEGRATION = "site_routing"

def route(req):
    """Answers each hostname by what its name asks for (acceptance #3746)."""
    names = lambda hs: [h["hostname"] for h in hs]
    print("REQ " + json.encode({"reason": req["reason"], "added": names(req["added"]), "removed": names(req["removed"]), "hosts": names(req["hosts"])}))
    asked = {k: v for k, v in run.state.items()}
    out = {}
    for name in names(req["hosts"]):
        asked[name] = asked.get(name, 0) + 1
        if "never3746" in name or ("twice3746" in name and asked[name] < 3):
            out[name] = {"status": "pending", "message": "` + waits3746 + `"}
        elif "word3746" in name:
            out[name] = {"status": "waiting", "message": "soon"}
        else:
            out[name] = {"status": "ready", "message": "routed"}
    platform.save_state(asked)
    return out
`

// bind3746 chooses a script of routeSource3746 for Site routing, its timer a
// quarter of an hour away.
func bind3746(t *testing.T) *bound2659 {
	t.Helper()
	admin := connectFor(t, 10*time.Minute)
	name := nonce("acc-3746-route-")
	out := admin.seedPreGate(t, map[string]any{
		"command": "create", "name": name, "description": "Routes hostnames that take a while (acceptance #3746)", "source": routeSource3746,
	})
	id := asString(out["id"])
	t.Cleanup(func() { _, _, _ = admin.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	status, got := rest2559(t, keyAdmin2604, http.MethodPut, adminIntegrations2659+"/"+op2659,
		map[string]any{"script_id": id, "interval_seconds": 900, "approve": true, "version": 1})
	want2559(t, "choosing the route script", status, http.StatusOK, got)
	t.Cleanup(func() { clear2659(t) })
	return &bound2659{id: id, name: name, admin: admin}
}

// listed3746 is the domain as the site's Domains page reads it.
func listed3746(t *testing.T, s *site2604, host string) map[string]any {
	t.Helper()
	row := named(domains3397(t, s, s.key), "hostname", host)
	if row == nil {
		t.Fatalf("the site's Domains page does not list %s", host)
	}
	return row
}

// tool3746 is the domain's routing as manage_site get answers it.
func tool3746(t *testing.T, s *site2604, host string) map[string]any {
	t.Helper()
	got := connectAs(t, s.key).call("manage_site", map[string]any{"command": "get", "site": s.name})
	return asMap(named(asList(got["domains"]), "hostname", host)["routing"])
}

// asked3746 is when the script was asked about host, the first time first.
func (b *bound2659) asked3746(t *testing.T, host string) []time.Time {
	t.Helper()
	var at []time.Time
	for _, run := range b.routeRuns(t) {
		started, err := time.Parse(time.RFC3339Nano, asString(run["started_at"]))
		if err == nil && finished2659(run) && slices.Contains(hostnames2659(request2659(run), "hosts"), host) {
			at = append(at, started)
		}
	}
	slices.SortFunc(at, time.Time.Compare)
	return at
}

// TestIssue3746_AskedAgainUntilItIsReady: a hostname answered pending twice and
// then ready is asked about three times and no more, a minute and more apart,
// without a retry; meanwhile every place says that it waits, with the message
// and since when, and none that it is ready.
func TestIssue3746_AskedAgainUntilItIsReady(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc3746-twice-")
	b := bind3746(t)
	waitPages2659(t, s, "dev")
	host := "twice3746." + s.name + ".example.test"
	before := time.Now()
	addDomain2659(t, s, host)
	t.Cleanup(func() { removeDomain2659(t, s, host) })

	var routing map[string]any
	awaited(t, "the script's first answer", func() bool {
		routing = tool3746(t, s, host)
		return routing["pending_since"] != nil
	})
	since, err := time.Parse(time.RFC3339Nano, asString(routing["pending_since"]))
	if routing["status"] != "pending" || routing["message"] != waits3746 || routing["overdue"] != nil || err != nil || since.Before(before.Add(-5*time.Second)) || since.After(time.Now().Add(5*time.Second)) {
		t.Errorf("manage_site get answers %v", routing)
	}
	state := asMap(listed3746(t, s, host)["state"])
	if state["works"] != false || state["waiting_since"] != routing["pending_since"] || state["kind"] == "ok" || state["kind"] == "routing_failed" {
		t.Errorf("the site's Domains page says %v", state)
	}
	item := named(asList(overview2659(t)["items"]), "key", host)
	if item["status"] != "pending" || item["message"] != waits3746 || item["pending_since"] != routing["pending_since"] {
		t.Errorf("the settings say %v", item)
	}
	if status, got := s.rest(t, s.key, http.MethodPost, "/routing/retry", nil); status != http.StatusConflict {
		t.Errorf("a retry of what only waits answered %d: %v", status, got["_raw"])
	}

	pollUntil(t, host+" to be ready", 6*time.Minute, func() (bool, string) {
		status := asString(tool3746(t, s, host)["status"])
		return status == "ready", fmt.Sprintf("%s, asked at %v", status, b.asked3746(t, host))
	})
	if routing = tool3746(t, s, host); routing["pending_since"] != nil || routing["message"] != "routed" {
		t.Errorf("once ready manage_site get answers %v", routing)
	}
	if state = asMap(listed3746(t, s, host)["state"]); state["waiting_since"] != nil {
		t.Errorf("once ready the page still says that it waits: %v", state)
	}
	time.Sleep(5 * time.Second)
	at := b.asked3746(t, host)
	if len(at) != 3 {
		t.Fatalf("the script was asked %d times, not three: %v", len(at), at)
	}
	for i := range at[1:] {
		if gap := at[i+1].Sub(at[i]); gap < 55*time.Second {
			t.Errorf("asked again %s after the time before", gap)
		}
	}
}

// TestIssue3746_AfterAnHourItIsAProblem: a domain that has waited over an hour
// is a problem on the site's page with the script's last message, the list of
// sites counts it under Needs attention, and its owner may connect it again.
func TestIssue3746_AfterAnHourItIsAProblem(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc3746-never-")
	b := bind3746(t)
	waitPages2659(t, s, "dev")
	host := "never3746." + s.name + ".example.test"
	addDomain2659(t, s, host)
	t.Cleanup(func() { removeDomain2659(t, s, host) })
	awaited(t, "the script's first answer", func() bool { return tool3746(t, s, host)["pending_since"] != nil })
	issue1904Exec(t, issue2257DB(t), `UPDATE integration_items SET pending_since = NOW() - INTERVAL '61 minutes' WHERE item_key = $1`, host)

	if routing := tool3746(t, s, host); routing["status"] != "pending" || routing["overdue"] != true || routing["message"] != waits3746 {
		t.Errorf("manage_site get answers %v", routing)
	}
	state := asMap(listed3746(t, s, host)["state"])
	if state["kind"] != "routing_failed" || state["detail"] != waits3746 || state["works"] != false || state["waiting_since"] == nil {
		t.Errorf("the site's Domains page says %v", state)
	}
	row := named(sites3668(t, connectAs(t, s.key), "f.attention=yes&q="+s.name), "name", s.name)
	if row == nil || rows(t, row, "status")[0]["kind"] != "domain" {
		t.Errorf("the list of sites does not count it under Needs attention: %v", row)
	}
	asked := len(b.asked3746(t, host))
	ownerRetry2659(t, s)
	awaited(t, "the run of the retry", func() bool { return len(b.asked3746(t, host)) > asked })
}

// TestIssue3746_AnotherWordIsRefused: a status that is none of the three fails
// the run, which names them, and marks its hostnames failed.
func TestIssue3746_AnotherWordIsRefused(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc3746-word-")
	bind3746(t)
	host := "word3746." + s.name + ".example.test"
	addDomain2659(t, s, host)
	t.Cleanup(func() { removeDomain2659(t, s, host) })
	r := waitRouting2659(t, s, keyAdmin2604, host, "failed")
	if want := `is "waiting", and is "ready", "pending" or "failed"`; !strings.Contains(fmt.Sprint(r["run_error"]), want) {
		t.Errorf("the run says %v, not that its status %s", r["run_error"], want)
	}
}
