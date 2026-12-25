//go:build integration

package acceptance

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"testing"
	"time"
)

// Acceptance for #3178: an integration's item is what it is now, not what it
// was when it was added. Making a domain primary, and setting another domain
// of its environment to redirect to it, each start a run that is handed the
// domain as it became, and the item kept for it says the same; setting a
// domain to what it already is starts none.
//
// Wire forms: manage_site set_domain takes command, hostname and mode as JSON
// strings and primary as a JSON boolean; the portal's domain route takes one
// JSON object, mode a string and primary a boolean; the admin integration
// route takes script_id as a string, interval_seconds as a number and approve
// as a boolean. None admits another form.

// routeSource3178 prints what a run was handed: the entry of every hostname
// of this criterion, and the names added and removed whoever's they are.
const routeSource3178 = `INTEGRATION = "site_routing"

def route(req):
    """Answers every hostname ready (acceptance #3178)."""
    names = lambda hs: [h["hostname"] for h in hs]
    mine = {h["hostname"]: h for h in req["hosts"] if "acc3178" in h["hostname"]}
    print("REQ " + json.encode({"reason": req["reason"], "added": names(req["added"]), "removed": names(req["removed"]), "mine": mine}))
    return {h["hostname"]: {"status": "ready", "message": "routed"} for h in req["hosts"]}
`

// bind3178 chooses a script of routeSource3178 for Site routing, its timer
// far enough away that only a change starts a run.
func bind3178(t *testing.T) *bound2659 {
	t.Helper()
	admin := connectFor(t, 6*time.Minute)
	name := "acc-3178-route-" + unique1579()
	out := admin.seedPreGate(t, map[string]any{
		"command": "create", "name": name, "description": "Routes every hostname (acceptance #3178)", "source": routeSource3178,
	})
	id, _ := out["id"].(string)
	t.Cleanup(func() {
		_, _, _ = admin.callRaw("manage_script", map[string]any{"command": "delete", "name": name})
	})
	status, got := rest2559(t, keyAdmin2604, http.MethodPut, adminIntegrations2659+"/"+op2659,
		map[string]any{"script_id": id, "interval_seconds": 3600, "approve": true, "version": 1})
	want2559(t, "choosing the route script", status, http.StatusOK, got)
	t.Cleanup(func() { clear2659(t) })
	return &bound2659{id: id, name: name, admin: admin}
}

// setting3178 is what a routing script reads of a domain's place in its
// environment.
type setting3178 struct {
	primary    bool
	mode       string
	redirectTo string
}

func settingOf3178(entry map[string]any) setting3178 {
	primary, _ := entry["primary"].(bool)
	return setting3178{primary: primary, mode: asString(entry["mode"]), redirectTo: asString(entry["redirects_to"])}
}

// handed3178 waits for a finished run that was handed each host as want says,
// and for the items kept to say the same.
func handed3178(t *testing.T, b *bound2659, what string, want map[string]setting3178) {
	t.Helper()
	b.runWhere(t, what, 90*time.Second, func(req, run map[string]any) bool {
		mine := asMap(req["mine"])
		for host, s := range want {
			if entry := asMap(mine[host]); len(entry) == 0 || settingOf3178(entry) != s {
				return false
			}
		}
		return run["status"] == "succeeded"
	})
	waitFor(t, "the items as "+what, func() (bool, string) {
		items := asList(overview2659(t)["items"])
		found := 0
		for _, it := range items {
			if s, ok := want[asString(it["key"])]; ok && settingOf3178(asMap(it["entry"])) == s && it["status"] == "ready" {
				found++
			}
		}
		return found == len(want), asJSON(items)
	})
}

// TestIssue3178_AChangedDomainIsHandedOverAndKept: a domain added, made
// primary, and another made to redirect to it: after each, a run is handed
// the domains as they are and the items say the same; a domain set to what it
// is already is in no run of its own.
func TestIssue3178_AChangedDomainIsHandedOverAndKept(t *testing.T) {
	// The site first: a pass lists sites and then domains, so a site made
	// while it runs is in the next pass.
	s := newSite2604(t, keyOwner2604, "acc3178-")
	b := bind3178(t)
	waitPages2659(t, s, "dev")
	bare := s.name + ".example.test"
	www := "www." + bare
	owner := connectAs(t, s.key)
	set := func(host string, args map[string]any) {
		params := map[string]any{"command": "set_domain", "hostname": host}
		maps.Copy(params, args)
		owner.call("manage_site", params)
	}

	addDomain2659(t, s, bare)
	addDomain2659(t, s, www)
	handed3178(t, b, "both domains added", map[string]setting3178{bare: {mode: "serve"}, www: {mode: "serve"}})

	set(bare, map[string]any{"primary": true})
	handed3178(t, b, "the bare domain primary", map[string]setting3178{bare: {primary: true, mode: "serve"}, www: {mode: "serve"}})

	status, got := s.rest(t, s.key, http.MethodPut, "/domains/"+www, map[string]any{"mode": "redirect"})
	want2559(t, "setting www to redirect in the portal", status, http.StatusOK, got)
	handed3178(t, b, "www redirecting", map[string]setting3178{
		bare: {primary: true, mode: "serve"}, www: {mode: "redirect", redirectTo: bare},
	})

	// What they are already, which changes nothing. The change after it starts
	// a run, so one these had started is in the list by the time that run is.
	set(bare, map[string]any{"primary": true})
	set(www, map[string]any{"mode": "redirect"})
	set(www, map[string]any{"mode": "serve"})
	handed3178(t, b, "www serving again", map[string]setting3178{bare: {primary: true, mode: "serve"}, www: {mode: "serve"}})
	noIdleRuns3178(t, b.routeRuns(t))
}

// noIdleRuns3178 fails on a run made for a change that was handed what the
// run before it was: the runs of an entry nothing changed.
func noIdleRuns3178(t *testing.T, runs []map[string]any) {
	t.Helper()
	made := func(run map[string]any) time.Time {
		at, err := time.Parse(time.RFC3339Nano, asString(run["created_at"]))
		if err != nil {
			t.Fatalf("a run's created_at: %v", err)
		}
		return at
	}
	slices.SortFunc(runs, func(a, b map[string]any) int { return made(a).Compare(made(b)) })
	before := ""
	for _, run := range runs {
		req := request2659(run)
		if req == nil {
			t.Fatalf("a run printed no request: %v", run["log"])
		}
		raw, err := json.Marshal(req["mine"])
		if err != nil {
			t.Fatal(err)
		}
		mine := string(raw)
		if req["reason"] == "change" && len(hostnames2659(req, "added"))+len(hostnames2659(req, "removed")) == 0 && mine == before {
			t.Errorf("a run was made for a change and was handed the domains as the run before it was: %s", mine)
		}
		before = mine
	}
}
