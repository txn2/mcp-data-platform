//go:build integration

package acceptance

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3206: an administrator deletes an attribute group nothing
// uses, and it is gone from every place it was offered; one an item has, or
// one a value is still held of, is refused with how many use it and nothing
// changes; a value set while the group is deleted is never lost; nobody but
// an administrator deletes one, or learns from the answer whether it exists;
// and the audit row names the group and holds no value. The settings page, its
// confirmation and its refusal are
// ui/src/pages/settings/attributes/AttributesSettingsCard.test.tsx.
//
// Wire forms: DELETE /api/v1/admin/attribute-groups/{group} takes the group's
// key in its path and no body, so it has one form; manage_project takes
// attributes as an object, add_group and remove_group as strings.

const groups3206 = "/api/v1/admin/attribute-groups"

// group3206 is a new group for kinds with one text attribute, Code. It is
// deleted at the end unless the criterion did.
func group3206(t *testing.T, admin *client, label string, everyProject bool, kinds ...string) string {
	t.Helper()
	status, saved := admin.rest(http.MethodPost, groups3206, jsonBody(t, map[string]any{
		"label": label, "description": "Acceptance #3206", "kinds": kinds, "on_every_project": everyProject, "new": true,
	}))
	key := asString(saved["key"])
	if status != http.StatusOK || key == "" {
		t.Fatalf("creating the group %s: %d %v", label, status, saved)
	}
	t.Cleanup(func() {
		if status, out := admin.rest(http.MethodDelete, groups3206+"/"+key, nil); status != http.StatusOK && status != http.StatusNotFound {
			t.Errorf("the group %s is left on the deployment: %d %v", key, status, out)
		}
	})
	if status, got := admin.rest(http.MethodPost, groups3206+"/"+key+"/attributes", jsonBody(t, map[string]any{"label": "Code", "type": "text", "new": true})); status != http.StatusOK {
		t.Fatalf("adding Code to %s: %d %v", key, status, got)
	}
	return key
}

// offered3206 is everywhere the group is offered: the settings page's list,
// the pickers' and an agent's.
func offered3206(t *testing.T, admin, lead *client, key string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for where, route := range map[string]string{"settings": groups3206, "pickers": "/api/v1/portal/attribute-groups?kind=project"} {
		status, all := admin.rest(http.MethodGet, route, nil)
		if status != http.StatusOK {
			t.Fatalf("GET %s: %d %v", route, status, all)
		}
		for _, g := range listOf(all, "groups") {
			out[where] = out[where] || g["key"] == key
		}
	}
	out["manage_project attributes"] = strings.Contains(asJSON(lead.call("manage_project", map[string]any{"command": "attributes"})), `"`+key+`"`)
	return out
}

// deleted3206 is the one audit row of the group's delete, waited for.
func deleted3206(t *testing.T, since time.Time, key string) string {
	t.Helper()
	const rows = ` FROM audit_logs a WHERE a.timestamp >= $1 AND a.tool_name = 'attributes'
		AND a.parameters ->> 'action' = 'delete_attribute_group' AND a.parameters ->> 'group' = $2`
	waitFor(t, "the delete's audit row", func() (bool, string) {
		n := platformCount2539(t, `SELECT count(*)`+rows, since, key)
		return n == 1, strconv.Itoa(n) + " rows"
	})
	return platformText2539(t, `SELECT string_agg(row_to_json(a)::text, E'\n')`+rows, since, key)
}

func TestIssue3206_AGroupNothingUsesIsDeleted(t *testing.T) {
	admin, lead := connect(t), connectAs(t, keyOwner2892)
	key := group3206(t, admin, "Launch checks "+unique1579(), false, "project", "site")
	for where, has := range offered3206(t, admin, lead, key) {
		if !has {
			t.Errorf("%s does not offer the new group", where)
		}
	}
	since := time.Now()
	status, out := admin.rest(http.MethodDelete, groups3206+"/"+key, nil)
	if status != http.StatusOK {
		t.Fatalf("deleting a group nothing uses: %d %v", status, out)
	}
	for where, has := range offered3206(t, admin, lead, key) {
		if has {
			t.Errorf("%s still offers the deleted group", where)
		}
	}
	deleted3206(t, since, key)
	if status, out := admin.rest(http.MethodDelete, groups3206+"/"+key, nil); status != http.StatusNotFound {
		t.Errorf("deleting it again: %d %v, want 404", status, out)
	}
}

func TestIssue3206_AGroupInUseIsRefusedWithTheCount(t *testing.T) {
	admin, lead := connect(t), connectAs(t, keyOwner2892)
	code := "ACME-" + unique1579()
	set := func(project, key string) {
		t.Helper()
		lead.call("manage_project", map[string]any{"command": "update", "project": project, "add_group": key, "attributes": map[string]any{key: map[string]any{"code": code}}})
	}
	refused := func(key string, says ...string) {
		t.Helper()
		status, out := admin.rest(http.MethodDelete, groups3206+"/"+key, nil)
		detail := asString(out["detail"])
		if status != http.StatusConflict {
			t.Fatalf("deleting %s, which is in use: %d %v, want 409", key, status, out)
		}
		for _, s := range says {
			if !strings.Contains(detail, s) {
				t.Errorf("the refusal %q does not say %q", detail, s)
			}
		}
		noCanary(t, "the refusal", []byte(asJSON(out)), map[string]string{"value": code})
		if !offered3206(t, admin, lead, key)["settings"] {
			t.Errorf("%s was refused and is gone", key)
		}
	}

	// On two projects, one with no value, and removed from a third that keeps
	// its value.
	key := group3206(t, admin, "Billing "+unique1579(), false, "project")
	with, empty, removed := project2892(t, lead, "3206 with", ""), project2892(t, lead, "3206 empty", ""), project2892(t, lead, "3206 removed", "")
	set(with, key)
	lead.call("manage_project", map[string]any{"command": "update", "project": empty, "add_group": key})
	set(removed, key)
	lead.call("manage_project", map[string]any{"command": "update", "project": removed, "remove_group": key})
	refused(key, "3 items use it", "2 projects have the group", "1 project it was removed from still holds a value")
	if got := values3156(groupOf3156(lead.call("manage_project", map[string]any{"command": "get", "project": with}), key)); len(got["code"]) != 1 || got["code"][0] != code {
		t.Errorf("after the refusal the project holds %v", got)
	}
	lead.call("manage_project", map[string]any{"command": "update", "project": removed, "add_group": key})
	if got := values3156(groupOf3156(lead.call("manage_project", map[string]any{"command": "get", "project": removed}), key)); len(got["code"]) != 1 {
		t.Errorf("the value of the project the group was removed from is gone: %v", got)
	}

	// A retired attribute's value counts, and nothing else does.
	retired := group3206(t, admin, "Retired "+unique1579(), false, "project")
	everywhere := group3206(t, admin, "Everywhere "+unique1579(), true, "project")
	unused := group3206(t, admin, "Everywhere unused "+unique1579(), true, "project")
	alone := project2892(t, lead, "3206 retired", "")
	set(alone, retired)
	if status, out := admin.rest(http.MethodPut, groups3206+"/"+retired+"/attributes/code", jsonBody(t, map[string]any{"label": "Code", "type": "text", "retired": true, "options": []any{}})); status != http.StatusOK {
		t.Fatalf("retiring Code: %d %v", status, out)
	}
	lead.call("manage_project", map[string]any{"command": "update", "project": alone, "remove_group": retired})
	refused(retired, "1 item uses it", "1 project it was removed from still holds a value")

	// A group on every project is used only where a value is held.
	lead.call("manage_project", map[string]any{"command": "update", "project": alone, "attributes": map[string]any{everywhere: map[string]any{"code": code}}})
	refused(everywhere, "1 item uses it", "1 project holds a value")
	if status, out := admin.rest(http.MethodDelete, groups3206+"/"+unused, nil); status != http.StatusOK {
		t.Errorf("deleting a group on every project that none holds a value of: %d %v", status, out)
	}

	// Cleared, it goes; the project's history keeps the entry and says so, to
	// its managers, and no audit row or log line of the delete holds a value.
	for _, p := range []string{with, empty, removed} {
		lead.call("manage_project", map[string]any{"command": "update", "project": p, "remove_group": key, "clear_values": true})
	}
	cleared := time.Now()
	if status, out := admin.rest(http.MethodDelete, groups3206+"/"+key, nil); status != http.StatusOK {
		t.Fatalf("deleting the group once cleared: %d %v", status, out)
	}
	if text := asJSON(lead.call("manage_project", map[string]any{"command": "timeline", "project": with, "limit": 200})); !strings.Contains(text, "attribute group since deleted") {
		t.Errorf("the project's history does not say the group was deleted: %s", text)
	}
	noCanary(t, "the delete's audit row", []byte(deleted3206(t, cleared, key)), map[string]string{"value": code})
	noCanary(t, "the logs", []byte(devSinkText(t)), map[string]string{"value": code})
}

// TestIssue3206_AValueSetWhileItIsDeletedIsNeverLost: a group is deleted while
// an item takes it with a value, over and over. One of the two wins: a value
// that was set is there to read, and a group that was deleted took none.
func TestIssue3206_AValueSetWhileItIsDeletedIsNeverLost(t *testing.T) {
	admin, lead := connect(t), connectAs(t, keyOwner2892)
	project := project2892(t, lead, "3206 race", "")
	for range 12 {
		key := group3206(t, admin, "Race "+unique1579(), false, "project")
		said := make(chan string, 1)
		go func() {
			res, text, err := lead.callRaw("manage_project", map[string]any{
				"command": "update", "project": project, "add_group": key, "attributes": map[string]any{key: map[string]any{"code": "ACME-2041"}},
			})
			if err != nil || res.IsError {
				said <- "refused: " + text
				return
			}
			said <- ""
		}()
		status, out := admin.rest(http.MethodDelete, groups3206+"/"+key, nil)
		refusal := <-said
		if refusal == "" && status == http.StatusOK {
			// The value may have been set after the delete looked: then the
			// group is gone and its value with it.
			t.Fatalf("the value was set and the group holding it deleted: %v", out)
		}
		if refusal != "" && status != http.StatusOK {
			t.Fatalf("neither went through: %s; %d %v", refusal, status, out)
		}
		held := values3156(groupOf3156(lead.call("manage_project", map[string]any{"command": "get", "project": project}), key))
		if refusal == "" && (len(held["code"]) != 1 || status != http.StatusConflict) {
			t.Fatalf("the value set reads as %v, and the delete answered %d %v", held, status, out)
		}
		if strings.Contains(refusal, "could not be read or changed") {
			t.Errorf("a value set on a deleted group is refused without a reason: %s", refusal)
		}
		if refusal == "" {
			lead.call("manage_project", map[string]any{"command": "update", "project": project, "remove_group": key, "clear_values": true})
		}
	}
}

func TestIssue3206_OnlyAnAdministratorDeletesOne(t *testing.T) {
	admin, lead := connect(t), connectAs(t, keyOwner2892)
	key := group3206(t, admin, "Theirs "+unique1579(), false, "project")
	there, saidThere := lead.rest(http.MethodDelete, groups3206+"/"+key, nil)
	missing, saidMissing := lead.rest(http.MethodDelete, groups3206+"/no-such-group", nil)
	if there != http.StatusForbidden || missing != there || asJSON(saidThere) != asJSON(saidMissing) {
		t.Errorf("a caller who is not an administrator is told %d %v of a group that exists and %d %v of one that does not", there, saidThere, missing, saidMissing)
	}
	if !offered3206(t, admin, lead, key)["settings"] {
		t.Error("the group is gone")
	}
}
