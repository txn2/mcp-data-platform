//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3116: an application's script stores a key a person entered
// in its form with platform.secret_put, named app/<application>/<name>, and a
// later run of the same application sends it as {{secret:app/<application>/
// <name>}} through a connection the application declares. The upstream is the
// api-test fixture's /v1/echo, which answers with what it received. The
// portal's Secrets panel (board S1) is ui/src/pages/applications/
// ApplicationSecrets.test.tsx, which reads the routes these criteria call.
//
// The threat model's sinks are each searched for the key, as written and in
// base64, hex, URL- and JSON-escaped forms (forms2363): every endpoint answer,
// the Secrets panel's answer, the audit rows and call records written since
// the test began, the recordings of the endpoint's runs as stored and as read
// back, the endpoint's kept failures, the gateway_secrets row (sealed), and
// each replica's log lines written since the test began.
//
// Wire forms: the endpoint is POST /endpoints/{name} with a JSON object body
// {op, name, key, for_person, connection, secret}, for_person sent as a JSON
// boolean both true and false; the handler calls platform.secret_put,
// secret_exists and platform.call("api_invoke_endpoint", ...) with the body
// as an object (the form a script's platform.call sends). The application's
// connections are PUT /api/v1/portal/applications/{app}/secret-connections
// with a JSON object {connections: [string]}, sent once naming the
// application by name and once by id; GET /api/v1/portal/applications/
// {app}/secrets takes no parameters; DELETE .../secrets/{secret} takes person
// in the query. manage_application create takes strings.

const handler3116 = `def handle(req):
    """Stores the key a person entered, says whether it is stored, or sends it."""
    body = req["json"] or {}
    op = body.get("op", "")
    if op == "store":
        return {"json": platform.secret_put(body["name"], body["key"], for_person = body.get("for_person", True))}
    if op == "exists":
        return {"json": platform.secret_exists(body["name"], for_person = body.get("for_person", True))}
    if op == "send":
        res = platform.call("api_invoke_endpoint", {
            "connection": body["connection"], "method": "POST", "path": "/v1/echo",
            "body": {"text": "{{secret:" + body["secret"] + "}}"},
            "purpose": "Acceptance #3116: an application's secret reaches its declared connection.",
        }, on_error = "return")
        if "error" in res:
            return {"json": {"refused": res["error"]["message"]}}
        return {"json": {"echo": res["body"]["body"]}}
    return {"json": {}}

def test_each_op_answers_what_its_call_gives():
    """Store, exists and send each answer what their member gives; anything else answers nothing."""
    testing.answer("platform.secret_put", {}, {"name": "app/a/k", "set": True})
    testing.answer("platform.secret_exists", {}, {"set": True})
    testing.answer("api_invoke_endpoint", {"method": "POST"}, {"status": 200, "body": {"body": {"text": "x"}}})
    assert.eq(handle({"json": {"op": "store", "name": "k", "key": "v"}})["json"]["name"], "app/a/k")
    assert.eq(handle({"json": {"op": "exists", "name": "k"}})["json"]["set"], True)
    assert.eq(handle({"json": {"op": "send", "connection": "c", "secret": "app/a/k"}})["json"], {"echo": {"text": "x"}})
    assert.eq(handle({"json": None})["json"], {})
`

// app3116 is an application with one endpoint whose script is its part.
type app3116 struct {
	name, id, endpoint, scriptID string
	admin                        *client
}

// newApp3116 makes the application, its endpoint, and declares the fixture
// as the one connection its secrets are sent through.
func newApp3116(t *testing.T) *app3116 {
	t.Helper()
	admin := connect(t)
	a := &app3116{name: "acc3116-" + unique1579(), admin: admin}
	created := admin.call("manage_application", map[string]any{"command": "create", "name": a.name, "description": "Acceptance #3116: an application's own secrets."})
	if a.id = asString(created["id"]); a.id == "" {
		t.Fatalf("manage_application create carried no id: %v", created)
	}
	t.Cleanup(func() {
		_, _, _ = admin.callRaw("manage_application", map[string]any{"command": "delete", "application": a.name})
	})
	a.endpoint = endpointName("acc-3116")
	a.scriptID = saveEndpointScript(t, admin, a.endpoint, handler3116, `{"json": {}, "caller": None}`)
	t.Cleanup(func() {
		_, _, _ = admin.callRaw("manage_script", map[string]any{"command": "delete", "name": a.endpoint})
	})
	addScriptPart2517(t, admin, a.name, a.endpoint)
	bindEndpoint(t, admin, a.endpoint, "", map[string]any{
		"endpoint": a.endpoint, "methods": []string{"POST"}, "path": "/", "auth_mode": "authenticated", "callers": []string{"*"},
	})
	a.declare(t, a.name, fixture2051)
	return a
}

// declare sets the connections the application's secrets may be sent through.
func (a *app3116) declare(t *testing.T, app string, connections ...string) map[string]any {
	t.Helper()
	status, out := a.admin.rest(http.MethodPut, "/api/v1/portal/applications/"+app+"/secret-connections", jsonBody(t, map[string]any{"connections": connections}))
	if status != http.StatusOK {
		t.Fatalf("declaring %v on %s answered %d %v", connections, app, status, out)
	}
	return out
}

// call sends body to the endpoint as the person key signs in as.
func (a *app3116) call(t *testing.T, key string, body map[string]any) endpointResponse {
	t.Helper()
	raw, _ := json.Marshal(body)
	h := bearer(key)
	h.Set("Content-Type", "application/json")
	return endpointRequest(t, a.admin.base, http.MethodPost, "/endpoints/"+a.endpoint, h, string(raw))
}

// answer is an endpoint's JSON answer, failing on any status but 200.
func (a *app3116) answer(t *testing.T, key string, body map[string]any) map[string]any {
	t.Helper()
	got := a.call(t, key, body)
	if got.status != http.StatusOK {
		t.Fatalf("the endpoint answered %d to %v: %s", got.status, body["op"], got.body)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(got.body), &out); err != nil {
		t.Fatalf("the endpoint's answer is not JSON: %s", got.body)
	}
	return out
}

// failures3116 is the endpoint's failures kept since start.
func (a *app3116) failures(t *testing.T, start time.Time) string {
	t.Helper()
	return platformText2539(t, `SELECT coalesce(string_agg(f.error, E'\n'), '') FROM script_endpoint_failures f
		JOIN script_endpoints e ON e.id = f.endpoint_id WHERE e.name = $1 AND f.created_at >= $2`, a.endpoint, start)
}

// logOffsets are the replicas' log files' sizes when a test begins.
func logOffsets3116(t *testing.T) map[string]int64 {
	t.Helper()
	out := map[string]int64{}
	for _, path := range stderrLogFiles(t) {
		if fi, err := os.Stat(path); err == nil {
			out[path] = fi.Size()
		}
	}
	return out
}

// logsSince is what the replicas logged after offsets were taken.
func logsSince3116(t *testing.T, offsets map[string]int64) string {
	t.Helper()
	var b strings.Builder
	for path, off := range offsets {
		f, err := os.Open(path) // #nosec G304 -- the dev stack's own log files
		if err != nil {
			continue
		}
		if _, err := f.Seek(off, io.SeekStart); err == nil {
			raw, _ := io.ReadAll(f)
			b.Write(raw)
		}
		_ = f.Close()
	}
	return b.String()
}

// recordings3116 is every recording of the endpoint's script since start, as
// stored and as read back through manage_script recording.
func (a *app3116) recordings(t *testing.T, start time.Time) string {
	t.Helper()
	stored := platformText2539(t, `SELECT coalesce(string_agg(encode(data, 'escape'), E'\n'), '') FROM script_recordings WHERE script_id = $1 AND created_at >= $2`, a.scriptID, start)
	ids := platformText2539(t, `SELECT coalesce(string_agg(run_id::text, ','), '') FROM script_recordings WHERE script_id = $1 AND created_at >= $2`, a.scriptID, start)
	var b strings.Builder
	b.WriteString(stored)
	for _, id := range strings.Split(ids, ",") {
		if id == "" {
			continue
		}
		if res, text, err := a.admin.callRaw("manage_script", map[string]any{"command": "recording", "run_id": id}); err == nil && !res.IsError {
			b.WriteString(text)
		}
	}
	return b.String()
}

// sinks3116 searches every sink of the threat model for value.
func (a *app3116) sinks(t *testing.T, start time.Time, logs map[string]int64, answers []string, value string) {
	t.Helper()
	canaries := map[string]string{"key the person entered": value}
	noCanary(t, "the endpoint's and the panel's answers", []byte(strings.Join(answers, "\n")), canaries)
	// The audit row of a call is written as it ends; wait for the run's.
	waitFor(t, "the audit rows of the endpoint's requests", func() (bool, string) {
		n := platformCount2539(t, `SELECT count(*) FROM audit_logs WHERE timestamp >= $1 AND tool_name = $2`, start, "endpoint:"+a.endpoint)
		return n >= 1, fmt.Sprintf("%d rows", n)
	})
	noCanary(t, "audit rows", []byte(platformText2539(t, `SELECT coalesce(string_agg(row_to_json(a)::text, E'\n'), '') FROM audit_logs a WHERE a.timestamp >= $1`, start)), canaries)
	noCanary(t, "call records", []byte(platformText2539(t, `SELECT coalesce(string_agg(row_to_json(c)::text, E'\n'), '') FROM call_records c WHERE c.created_at >= $1`, start)), canaries)
	noCanary(t, "the endpoint's recordings", []byte(a.recordings(t, start)), canaries)
	noCanary(t, "the endpoint's kept failures", []byte(a.failures(t, start)), canaries)
	noCanary(t, "the stored secret rows", []byte(platformText2539(t, `SELECT coalesce(string_agg(row_to_json(g)::text, E'\n'), '') FROM gateway_secrets g WHERE g.application = $1`, a.id)), canaries)
	noCanary(t, "the replicas' log lines", []byte(logsSince3116(t, logs)), canaries)
}

// everyStoreHoldsNo searches every table of the platform database (the
// search and embedding indexes, event rows and the spool's index among them),
// every object written to either store since start, and the replicas' log and
// collector files, for value in every form, with #2363's search.
func everyStoreHoldsNo(t *testing.T, start time.Time, field, value string) {
	t.Helper()
	k := newCanary2363(t)
	k.started = start.Add(-time.Minute)
	k.know(field, value)
	k.searchDatabase()
	k.searchBuckets()
	k.searchFiles()
}

// TestIssue3116_AKeyAPersonEntersReachesTheDeclaredConnectionAndNoSink: the
// owner enters a key through the endpoint; a later request of theirs sends
// {{secret:app/<app>/ticket-key}} to the fixture, which receives the key (the
// echo shows the redaction where the key was, never the placeholder); the
// Secrets panel lists it for them, set by them, with no value; and no sink
// holds it.
func TestIssue3116_AKeyAPersonEntersReachesTheDeclaredConnectionAndNoSink(t *testing.T) {
	start := time.Now().UTC()
	logs := logOffsets3116(t)
	a := newApp3116(t)
	key := "tk-3116-" + unique1579() + "-Zq!/+="
	full := "app/" + a.name + "/ticket-key"
	var answers []string

	receipt := a.answer(t, devOwnerAPIKey, map[string]any{"op": "store", "name": "ticket-key", "key": key, "for_person": true})
	answers = append(answers, stringOf(receipt))
	if receipt["name"] != full || receipt["set"] != true || receipt["set_by"] != devOwnerEmail || receipt["for_person"] != true {
		t.Errorf("the receipt is not the stored name, set by the person: %v", receipt)
	}
	exists := a.answer(t, devOwnerAPIKey, map[string]any{"op": "exists", "name": "ticket-key", "for_person": true})
	answers = append(answers, stringOf(exists))
	if exists["exists"] != true {
		t.Errorf("secret_exists does not see the stored key: %v", exists)
	}

	sent := a.answer(t, devOwnerAPIKey, map[string]any{"op": "send", "connection": fixture2051, "secret": full})
	answers = append(answers, stringOf(sent))
	echo := stringOf(sent["echo"])
	if !strings.Contains(echo, "[REDACTED:"+full+"]") {
		t.Errorf("the fixture did not receive the key (no redaction where it was): %v", sent)
	}
	if strings.Contains(echo, "{{secret:") {
		t.Errorf("the fixture received the placeholder as written: %v", sent)
	}

	// The application's own secret, set by an administrator's run, for
	// nobody in particular (for_person false).
	shared := a.answer(t, a.admin.apiKey, map[string]any{"op": "store", "name": "sync-token", "key": key + "-shared", "for_person": false})
	answers = append(answers, stringOf(shared))
	if shared["for_person"] != false {
		t.Errorf("an application-wide secret is answered as a person's: %v", shared)
	}

	status, panel := a.admin.rest(http.MethodGet, "/api/v1/portal/applications/"+a.name+"/secrets", http.NoBody)
	answers = append(answers, stringOf(panel))
	if status != http.StatusOK || !strings.Contains(stringOf(panel), devOwnerEmail) || !strings.Contains(stringOf(panel), "sync-token") {
		t.Errorf("the Secrets panel does not list the person's key and the application's: %d %v", status, panel)
	}
	byID := a.declare(t, a.id, fixture2051)
	answers = append(answers, stringOf(byID))

	a.sinks(t, start, logs, answers, key)
	a.sinks(t, start, logs, nil, key+"-shared")
	everyStoreHoldsNo(t, start, "key the person entered", key)
}

// TestIssue3116_ANameOrConnectionOutsideTheApplicationIsRefused: a name with
// another application's prefix is refused at secret_put and in a
// placeholder; a connection the application does not declare is refused and
// nothing is sent; an application that declares none stores nothing.
func TestIssue3116_ANameOrConnectionOutsideTheApplicationIsRefused(t *testing.T) {
	start := time.Now().UTC()
	logs := logOffsets3116(t)
	a := newApp3116(t)
	key := "tk-3116-out-" + unique1579()
	full := "app/" + a.name + "/ticket-key"
	var answers []string
	a.answer(t, devOwnerAPIKey, map[string]any{"op": "store", "name": "ticket-key", "key": key, "for_person": true})

	other := "acc-3116-other-" + strings.ToLower(unique1579())
	if status := a.admin.restJSON(http.MethodPut, "/api/v1/admin/connection-instances/api/"+other, map[string]any{
		"config": fixtureConnectionConfig(other, ""), "description": "Acceptance #3116: a connection the application does not declare.",
	}); status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("creating the connection answered %d", status)
	}
	t.Cleanup(func() { a.admin.rest(http.MethodDelete, "/api/v1/admin/connection-instances/api/"+other, http.NoBody) })

	off := a.answer(t, devOwnerAPIKey, map[string]any{"op": "send", "connection": other, "secret": full})
	answers = append(answers, stringOf(off))
	if !strings.Contains(asString(off["refused"]), `may not be sent through connection "`+other+`"`) {
		t.Errorf("a connection the application does not declare was not refused: %v", off)
	}
	foreign := a.answer(t, devOwnerAPIKey, map[string]any{"op": "send", "connection": fixture2051, "secret": "app/some-other-app/ticket-key"})
	answers = append(answers, stringOf(foreign))
	if !strings.Contains(asString(foreign["refused"]), "only that application's runs use it") {
		t.Errorf("another application's name in a placeholder was not refused: %v", foreign)
	}

	stored := a.call(t, devOwnerAPIKey, map[string]any{"op": "store", "name": "app/some-other-app/ticket-key", "key": key, "for_person": true})
	answers = append(answers, stored.body)
	if stored.status == http.StatusOK {
		t.Errorf("secret_put stored a name with another application's prefix: %s", stored.body)
	}
	if f := a.failures(t, start); !strings.Contains(f, "names its secrets app/"+a.name+"/<name>") {
		t.Errorf("the refusal kept for the endpoint does not say how its secrets are named: %q", f)
	}

	a.declare(t, a.name)
	none := a.call(t, devOwnerAPIKey, map[string]any{"op": "store", "name": "late-key", "key": key, "for_person": true})
	answers = append(answers, none.body)
	if none.status == http.StatusOK {
		t.Errorf("an application declaring no connection stored a secret: %s", none.body)
	}
	if f := a.failures(t, start); !strings.Contains(f, "declares no connection its secrets may be sent through") {
		t.Errorf("the refusal kept for the endpoint does not say no connection is declared: %q", f)
	}

	a.sinks(t, start, logs, answers, key)
}

// TestIssue3116_ARunForOnePersonCannotUseAnothersSecret: the owner stores a
// key for themselves; the peer's run naming the same secret is refused and
// the fixture receives nothing of it; another person who is not the
// application's owner or an administrator cannot read the panel; deleting the
// owner's row makes their own runs refused too.
func TestIssue3116_ARunForOnePersonCannotUseAnothersSecret(t *testing.T) {
	start := time.Now().UTC()
	logs := logOffsets3116(t)
	a := newApp3116(t)
	key := "tk-3116-person-" + unique1579()
	full := "app/" + a.name + "/ticket-key"
	var answers []string
	a.answer(t, devOwnerAPIKey, map[string]any{"op": "store", "name": "ticket-key", "key": key, "for_person": true})

	theirs := a.answer(t, devPeerAPIKey, map[string]any{"op": "send", "connection": fixture2051, "secret": full})
	answers = append(answers, stringOf(theirs))
	if !strings.Contains(asString(theirs["refused"]), "is not stored for this run") || theirs["echo"] != nil {
		t.Errorf("a run for another person used the owner's key: %v", theirs)
	}
	peerExists := a.answer(t, devPeerAPIKey, map[string]any{"op": "exists", "name": "ticket-key", "for_person": true})
	answers = append(answers, stringOf(peerExists))
	if peerExists["exists"] != false {
		t.Errorf("secret_exists tells another person the owner's key is stored: %v", peerExists)
	}

	peer := connectAs(t, devPeerAPIKey)
	if status, out := peer.rest(http.MethodGet, "/api/v1/portal/applications/"+a.name+"/secrets", http.NoBody); status == http.StatusOK {
		answers = append(answers, stringOf(out))
		t.Errorf("a person who may not edit the application read its Secrets panel: %v", out)
	}
	if status, _ := peer.rest(http.MethodDelete, "/api/v1/portal/applications/"+a.name+"/secrets/ticket-key?person="+devOwnerEmail, http.NoBody); status == http.StatusOK {
		t.Errorf("a person who may not edit the application deleted a secret")
	}

	if status, out := a.admin.rest(http.MethodDelete, "/api/v1/portal/applications/"+a.name+"/secrets/ticket-key?person="+devOwnerEmail, http.NoBody); status != http.StatusOK {
		t.Fatalf("the administrator's delete answered %d %v", status, out)
	}
	gone := a.answer(t, devOwnerAPIKey, map[string]any{"op": "send", "connection": fixture2051, "secret": full})
	answers = append(answers, stringOf(gone))
	if !strings.Contains(asString(gone["refused"]), "is not stored for this run") {
		t.Errorf("a deleted key is still sent: %v", gone)
	}

	a.sinks(t, start, logs, answers, key)
}
