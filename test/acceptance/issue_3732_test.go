//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// #3732: a script saved by an administrator who also has another persona was
// refused by the admin API, although the same person's own call was admitted.
// The admin API compared the name of the persona the script's roles resolve
// to, which for two personas is both names joined, with the admin persona's.
//
// Wire forms: manage_script's command, name, description, source, kind, cron
// and timezone and run_script's name and wait_seconds are typed strings and
// numbers with one form each. The script's own api_invoke_endpoint call sends
// connection, method and path as strings from Starlark; it sends no body, the
// one parameter that admits two forms. The admin REST bodies are JSON objects:
// a persona, an API key with its roles, personas.combine, and the personas
// assigned to a person.

// persona3732 makes a persona that may use every tool and connection, so a
// refusal it gets is the admin API's own, and returns its name and role.
func (o *org2882) persona3732(label string, priority int) (name, role string) {
	o.t.Helper()
	name, role = "acc3732-"+label+"-"+o.stamp, "dp_acc3732_"+strings.ReplaceAll(label, "-", "_")+"_"+o.stamp
	o.persona(name, map[string]any{
		"roles": []string{role}, "priority": priority,
		"allow_tools": []string{"*"}, "allow_connections": []string{"*"},
	})
	return name, role
}

func newOrg3732(t *testing.T) *org2882 {
	t.Helper()
	return &org2882{t: t, admin: connect(t), stamp: strings.ToLower(unique1579())}
}

// holding3732 waits until every replica resolves key to exactly the personas
// want, in whichever order their priorities put them, then connects with it.
func (o *org2882) holding3732(key string, want ...string) *client {
	o.t.Helper()
	for _, r := range replicas(o.t) {
		rc := &client{t: o.t, ctx: o.t.Context(), apiKey: key, base: r.base}
		waitFor(o.t, r.name+" resolving the key to "+strings.Join(want, " and "), func() (bool, string) {
			_, me := rc.rest(http.MethodGet, "/api/v1/portal/me", http.NoBody)
			return samePersonas3732(fmt.Sprint(me["persona"]), want), asJSON(me)
		})
	}
	return connectAs(o.t, key)
}

func samePersonas3732(got string, want []string) bool {
	held := strings.Split(got, "+")
	slices.Sort(held)
	sorted := slices.Clone(want)
	slices.Sort(sorted)
	return slices.Equal(held, sorted)
}

// refused3732 fails unless a run of the saved script was refused by the admin
// API with the sentence that names the persona it needs.
func refused3732(t *testing.T, c *client, name string) {
	t.Helper()
	res := result2086(t, c, name)
	text := fmt.Sprint(res["text"])
	if fmt.Sprint(res["status"]) != "403" || !strings.Contains(text, `requires the persona \"admin\"`) {
		t.Errorf("the admin API answered %v; want 403 naming the persona it needs (%s)", res["status"], text)
	}
}

// A script saved by an administrator with a second persona reads the admin
// API's personas when it is run by hand and when its schedule runs it.
func TestIssue3732_AnAdministratorWithASecondPersonaKeepsTheAdminAPI(t *testing.T) {
	o := newOrg3732(t)
	combine2882(t, o.admin, "all")
	finance, role := o.persona3732("finance", 20)
	c := o.holding3732(o.key("admin-finance", "admin", role), "admin", finance)

	name := save2086(t, c, "3732-both", script2086)
	if res := result2086(t, c, name); fmt.Sprint(res["status"]) != "200" {
		t.Fatalf("run_script: the admin API answered %v; want 200 (%v)", res["status"], res["text"])
	}

	got := c.call("manage_script", map[string]any{"command": "get", "name": name})
	scriptID, _ := got["id"].(string)
	c.scheduleSet(name, "* * * * *", "UTC", nil)
	t.Cleanup(func() { c.schedulesOff(name) })
	fireNow1986(t, scriptID)
	run := awaitRun1986(t, c, name, "a finished scheduled run", func(r map[string]any) bool {
		return r["trigger"] == "schedule" && (r["status"] == "succeeded" || r["status"] == "failed")
	})
	detail := c.call("manage_script", map[string]any{"command": "get_run", "run_id": run["run_id"]})
	if res, _ := detail["result"].(map[string]any); fmt.Sprint(res["status"]) != "200" {
		t.Fatalf("the scheduled run (%v): the admin API answered %v; want 200", run["status"], detail["result"])
	}
}

// The same script saved by somebody with two personas, neither of them the
// admin persona, is refused. One of the two has the admin persona's name in
// its own.
func TestIssue3732_TwoOtherPersonasAreRefused(t *testing.T) {
	o := newOrg3732(t)
	combine2882(t, o.admin, "all")
	finance, financeRole := o.persona3732("finance", 20)
	near, nearRole := o.persona3732("admin", 10)
	c := o.holding3732(o.key("near-finance", nearRole, financeRole), near, finance)

	refused3732(t, c, save2086(t, c, "3732-neither", script2086))
}

// An administrator whose admin persona is taken away: a version saved after
// that is refused.
func TestIssue3732_AVersionSavedAfterTheAdminPersonaIsTakenAwayIsRefused(t *testing.T) {
	o := newOrg3732(t)
	finance, role := o.persona3732("finance", 20)
	p := o.kcPerson2269("3732", true, role)
	s := signIn2290(t, p.email)
	awaitPersona2269(t, s, finance)
	o.assign2269(p, "admin")
	waitFor(t, p.email+" having the admin persona and "+finance, func() (bool, string) {
		got := persona2269(t, s)
		return samePersonas3732(got, []string{"admin", finance}), got
	})
	c := connectAs(t, s.idToken)
	name := save2086(t, c, "3732-taken", script2086)
	if res := result2086(t, c, name); fmt.Sprint(res["status"]) != "200" {
		t.Fatalf("while they administer: the admin API answered %v; want 200 (%v)", res["status"], res["text"])
	}

	if status, out := o.admin.rest(http.MethodDelete, p.path("/personas"), http.NoBody); status != http.StatusOK && status != http.StatusNoContent {
		t.Fatalf("taking the admin persona away: %d %v", status, out)
	}
	awaitPersona2269(t, s, finance)
	edited := strings.Replace(script2086, "Reads the platform's personas", "Reads the personas", 1)
	if out := c.saveEdit(map[string]any{"command": "update", "name": name, "source": edited}, nil); out["status"] != "updated" {
		t.Fatalf("saving the next version: %v", out)
	}
	refused3732(t, c, name)
}
