//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3193: an event that starts no run is said on the webhook
// handler it was for, in manage_script and on the portal's handler row, with
// its id, its time and why, until a run starts again. A handler whose script
// needs a value no event gives is refused when it is set. The event may arrive
// over HTTP, from an application database's outbox or as a filed email, and
// the sender is answered the same either way. The reason never repeats the
// event, and a flood of events adds no rows.
//
// Wire forms: manage_script handler_set takes name, kind, event_source and
// environment as JSON strings, handler_get handler as a JSON string, and
// update params as a JSON array of objects; POST
// /api/v1/portal/scripts/{id}/handlers takes one JSON object of strings. No
// parameter admits a second form. A sender's event is posted as JSON.

// region3193 is the required parameter an event gives no value for.
var region3193 = []map[string]any{{"name": "region", "type": "string", "required": true}}

// asks3193 is the echo script as it reads once it needs a region.
const asks3193 = `def main():
    """Hands back the event this run is for, for one region."""
    ev = run.event or {"id": "", "payload": {}}
    platform.result({"event_id": ev["id"], "payload": ev["payload"], "region": run.params["region"]})
`

// script3193 saves the echo script and removes it when the test ends.
func script3193(t *testing.T, admin *client, prefix string) string {
	t.Helper()
	name := endpointName(prefix)
	admin.saveScript(map[string]any{"command": "create", "name": name, "source": echo2408}, nil)
	t.Cleanup(func() { _, _, _ = admin.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	return name
}

// bound3193 is the echo script with a webhook handler for source, and the
// handler's id.
func bound3193(t *testing.T, admin *client, prefix, source string) (script, handler string) {
	t.Helper()
	script = script3193(t, admin, prefix)
	handler = idOf(admin.webhookSet(script, source))
	t.Cleanup(func() { admin.webhookOff(script, source) })
	return script, handler
}

// breaks3193 saves a version of script that needs a region.
func breaks3193(admin *client, script string) {
	admin.t.Helper()
	admin.saveEdit(map[string]any{"command": "update", "name": script, "source": asks3193, "params": region3193}, map[string]any{"region": "west"})
}

// notRun3193 waits for the handler to say that count events started no run,
// and returns what it says.
func notRun3193(t *testing.T, admin *client, handler string, count int) map[string]any {
	t.Helper()
	var said map[string]any
	waitFor(t, fmt.Sprintf("handler %s saying %d events started no run", handler, count), func() (bool, string) {
		got := admin.call("manage_script", map[string]any{"command": "handler_get", "handler": handler})
		said = asMap(got["events_not_run"])
		return said["count"] == float64(count), asJSON(got)
	})
	id, _ := said["event_id"].(string)
	at, _ := said["received_at"].(string)
	if _, err := time.Parse(time.RFC3339, at); id == "" || err != nil {
		t.Errorf("the record names no event or no time: %v", said)
	}
	return said
}

// noNotice3193 waits for the handler to stop saying an event started no run.
func noNotice3193(t *testing.T, admin *client, handler string) {
	t.Helper()
	waitFor(t, "the notice to leave handler "+handler, func() (bool, string) {
		got := admin.call("manage_script", map[string]any{"command": "handler_get", "handler": handler})
		return got["events_not_run"] == nil, asJSON(got["events_not_run"])
	})
}

// row3193 is the handler on the portal's own list of the script's handlers.
func row3193(t *testing.T, admin *client, script, handler string) map[string]any {
	t.Helper()
	status, out := admin.rest(http.MethodGet, "/api/v1/portal/scripts/"+issue2179ScriptID(t, admin, script)+"/handlers", http.NoBody)
	for _, h := range listOf(out, "handlers") {
		if idOf(h) == handler {
			return h
		}
	}
	t.Fatalf("the portal's handlers of %s do not hold %s: %d %v", script, handler, status, out)
	return nil
}

// post3193 sends one event to an HMAC source and returns how it was answered:
// the status and the fields of the body.
func post3193(t *testing.T, source, secret, body string) string {
	t.Helper()
	res, text := issue1870Signed(t, source, secret, "application/json", []byte(body))
	fields := []string{}
	var answer map[string]any
	if json.Unmarshal([]byte(text), &answer) == nil {
		for k := range answer {
			fields = append(fields, k)
		}
	}
	slices.Sort(fields)
	return fmt.Sprintf("%d %v", res.StatusCode, fields)
}

// Criterion 1: a script that needs a value an event does not give is refused,
// by the tool and by the portal, naming the parameter, and gets no handler.
func TestIssue3193_AScriptAnEventCannotRunIsRefused(t *testing.T) {
	admin := connect(t)
	source := issue1870Name("acc-3193-refused")
	issue1870Create(t, admin, issue1870HMAC(source, "whsec_3193", map[string]any{}))
	name := endpointName("acc-3193-needs")
	admin.saveScript(map[string]any{"command": "create", "name": name, "source": asks3193, "params": region3193}, map[string]any{"region": "west"})
	t.Cleanup(func() { _, _, _ = admin.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })

	out, text := admin.handlerSetRaw(name, "webhook", map[string]any{"event_source": source})
	if out != nil || !strings.Contains(text, "region") || !strings.Contains(text, "default") {
		t.Errorf("handler_set answered %v %s; want a refusal naming region", out, text)
	}
	status, body := admin.rest(http.MethodPost, "/api/v1/portal/scripts/"+issue2179ScriptID(t, admin, name)+"/handlers",
		jsonBody(t, map[string]any{"kind": "webhook", "event_source": source}))
	if status/100 != 4 || !strings.Contains(asJSON(body), "region") {
		t.Errorf("the portal answered %d %v; want a refusal naming region", status, body)
	}
	if held := admin.handlersOf(name, "webhook", ""); len(held) != 0 {
		t.Errorf("a refused handler was kept: %v", held)
	}
}

// Criteria 2 and 5, and the nevers: a handler that worked stops when a later
// version needs a region. The handler and the portal's row say so within
// seconds, the sender is answered as before, nothing of the event is in the
// reason, a flood is one record, and the next run started clears it.
func TestIssue3193_AHandlerSaysWhyItsEventsStartNoRun(t *testing.T) {
	admin := connect(t)
	source, secret := issue1870Name("acc-3193-http"), "whsec_3193_"+unique1579()
	issue1870Create(t, admin, issue1870HMAC(source, secret, map[string]any{}))
	script, handler := bound3193(t, admin, "acc-3193-http-run", source)

	ran := post3193(t, source, secret, `{"order": 1}`)
	issue2332Runs(t, admin, script, 1)
	noNotice3193(t, admin, handler)

	breaks3193(admin, script)
	canary := map[string]string{"event's payload": "canary-3193-" + unique1579() + `/"quoted"`, "source's secret": secret}
	body := func(n int) string {
		return asJSON(map[string]any{"order": n, "note": canary["event's payload"]})
	}
	if answered := post3193(t, source, secret, body(2)); answered != ran {
		t.Errorf("the sender was answered %s when no run could start, and %s when one did", answered, ran)
	}
	said := notRun3193(t, admin, handler, 1)
	if reason, _ := said["reason"].(string); !strings.Contains(reason, "region") || !strings.Contains(reason, "default") {
		t.Errorf("the reason does not name the parameter: %v", said)
	}
	if shown := asMap(row3193(t, admin, script, handler)["events_not_run"]); asJSON(shown) != asJSON(said) {
		t.Errorf("the portal's row says %v, and handler_get %v", shown, said)
	}

	// A flood is counted on the one record.
	const flood = 20
	for n := range flood {
		post3193(t, source, secret, body(3+n))
	}
	latest := notRun3193(t, admin, handler, flood+1)
	if latest["event_id"] == said["event_id"] {
		t.Errorf("the record does not name the latest event: %v", latest)
	}
	scriptID := issue2179ScriptID(t, admin, script)
	if n := platformCount2539(t, `SELECT count(*) FROM script_webhook_handlers WHERE script_id = $1`, scriptID); n != 1 {
		t.Errorf("the script has %d handler rows after the flood, want 1", n)
	}
	if n := platformCount2539(t, `SELECT count(*) FROM script_runs WHERE script_id = $1 AND trigger_kind = 'event'`, scriptID); n != 1 {
		t.Errorf("the script has %d event runs, want the first one alone", n)
	}
	noCanary(t, "the handler's row", []byte(platformText2539(t, `SELECT row_to_json(h)::text FROM script_webhook_handlers h WHERE script_id = $1`, scriptID)), canary)
	noCanary(t, "handler_get", []byte(asJSON(admin.call("manage_script", map[string]any{"command": "handler_get", "handler": handler}))), canary)
	noCanary(t, "the portal's row", []byte(asJSON(row3193(t, admin, script, handler))), canary)
	noCanary(t, "the server log", []byte(platformLogs2709(t)), canary)

	// A default lets the next event start its run, and the notice goes.
	admin.saveEdit(map[string]any{
		"command": "update", "name": script, "source": asks3193,
		"params": []map[string]any{{"name": "region", "type": "string", "default": "west"}},
	}, nil)
	if answered := post3193(t, source, secret, body(99)); answered != ran {
		t.Errorf("the sender was answered %s, and %s before", answered, ran)
	}
	issue2332Runs(t, admin, script, 2)
	noNotice3193(t, admin, handler)
	if shown := row3193(t, admin, script, handler)["events_not_run"]; shown != nil {
		t.Errorf("the portal's row still says %v", shown)
	}
}

// Criterion 3: a handler for an environment with no release says so when it is
// set and after an event, and once a release reaches the environment the next
// event starts a run.
func TestIssue3193_AnEnvironmentWithNoRelease(t *testing.T) {
	a := newApp2696(t)
	source, secret := issue1870Name("acc-3193-env"), "whsec_3193_env"
	issue1870Create(t, a.admin, issue1870HMAC(source, secret, map[string]any{}))
	set := a.admin.handlerSet(a.endpoint, "webhook", map[string]any{"event_source": source, "environment": "dev"})
	handler := idOf(set)
	t.Cleanup(func() { a.admin.webhookOff(a.endpoint, source) })
	if why, _ := set["cannot_run"].(string); set["environment"] != "dev" || !strings.Contains(why, "no release") {
		t.Fatalf("the handler does not say dev has no release: %v", set)
	}

	post3193(t, source, secret, `{"order": 1}`)
	if reason, _ := notRun3193(t, a.admin, handler, 1)["reason"].(string); !strings.Contains(reason, "dev") || !strings.Contains(reason, "no release") {
		t.Errorf("the reason does not say dev has no release: %q", reason)
	}

	a.admin.application(map[string]any{"command": "release", "application": a.name, "note": "the handler's script"})
	post3193(t, source, secret, `{"order": 2}`)
	issue2332Runs(t, a.admin, a.endpoint, 1)
	noNotice3193(t, a.admin, handler)
}

// Criterion 4: a row an application database's outbox files is told the same.
func TestIssue3193_AnOutboxRowThatStartsNoRun(t *testing.T) {
	admin := connect(t)
	schema := outbox2408(t, admin)
	source, script := source2408(t, admin, "acc-3193-outbox", map[string]any{
		"connection": conn2404, "mode": "outbox", "table": schema + ".outbox", "poll_seconds": 5,
	})
	listening2408(t, admin, source)
	handler := idOf(admin.handlersOf(script, "webhook", "")[0])
	breaks3193(admin, script)
	targetPSQL(t, "INSERT INTO "+schema+".orders VALUES (7, 12.50)")
	if reason, _ := notRun3193(t, admin, handler, 1)["reason"].(string); !strings.Contains(reason, "region") {
		t.Errorf("the reason does not name the parameter: %q", reason)
	}
}

// Criterion 4: a filed email is told the same.
func TestIssue3193_AnEmailThatStartsNoRun(t *testing.T) {
	admin := connect(t)
	run := unique1579()
	folder := "Acceptance-3193-" + run
	mb := issue2247Mailbox(t)
	if err := mb.Create(folder, nil).Wait(); err != nil {
		t.Fatalf("creating folder %s: %v", folder, err)
	}
	t.Cleanup(func() { _ = mb.Delete(folder).Wait() })
	source := "mail-3193-" + run
	issue1870Create(t, admin, issue2247Source(t, source, folder, issue2247Password))
	script, handler := bound3193(t, admin, "acc-3193-mail", source)
	breaks3193(admin, script)
	kept, _ := issue2247Messages(run)
	issue2247Append(t, mb, folder, kept)
	said := notRun3193(t, admin, handler, 1)
	if reason, _ := said["reason"].(string); !strings.Contains(reason, "region") {
		t.Errorf("the reason does not name the parameter: %v", said)
	}
	noCanary(t, "handler_get", []byte(asJSON(said)), map[string]string{"email's sender": issue2247Sender, "email's text": "the deploy moved to Thursday"})
}
