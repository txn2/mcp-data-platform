//go:build integration

package acceptance

import (
	"net/http"
	"net/url"
	"slices"
	"testing"
)

// Acceptance for #3667: the Applications widget of Home lists a person's
// applications with their state and the release of each environment, and does
// not wait for one that is slow to count. That the list answers while a count
// takes long is held by internal/application/applisting; here an application
// nobody counted yet is in it at once.
//
// Wire forms: GET /api/v1/portal/application-list takes repeated f.status,
// f.owner, sort and per_page as query strings; manage_application takes
// command, name, description, application, kind and part_id as JSON strings;
// POST /api/v1/portal/applications takes a JSON object whose environments is an
// array of strings.

// attention3667 is the states the widget asks for with "Need attention".
const attention3667 = "f.status=problems&f.status=blocked&f.status=failed_migration&f.status=migrations&f.status=unreleased"

func apps3667(t *testing.T, c *client, query string) []string {
	t.Helper()
	out := []string{}
	for _, row := range rows(t, c.got(list3366+query), "items") {
		out = append(out, asString(row["name"]))
	}
	return out
}

func TestIssue3667_ANewOneIsListedBeforeItIsCounted(t *testing.T) {
	c, admin := connectAs(t, devOwnerAPIKey), connect(t)
	app := app2539(t, c, admin, "new3667")
	mine := "f.owner=" + url.QueryEscape(devOwnerEmail) + "&sort=-updated&per_page=5"
	if got := apps3667(t, c, mine); len(got) == 0 || got[0] != app {
		t.Errorf("the application changed last is not first: %v", got)
	}
	row := row3366(t, c, app)
	if notes := rows(t, row, "notes"); len(notes) != 1 || notes[0]["kind"] != "nothing" {
		t.Errorf("once it was counted: %v", row)
	}
	if got := apps3667(t, connectAs(t, devPeerAPIKey), "f.owner="+url.QueryEscape("asset.peer@example.com")+"&per_page=200"); slices.Contains(got, app) {
		t.Error("another person has it among their own")
	}
}

func TestIssue3667_TheStateIsTheOneOfTheList(t *testing.T) {
	c, admin := connectAs(t, devOwnerAPIKey), connect(t)
	calm := app2539(t, c, admin, "calm3667")
	busy := app2539(t, c, admin, "busy3667")
	script, _ := c.automation("acc3667", regionReport, nil, nil)
	admin.call("manage_application", map[string]any{"command": "add_part", "application": busy, "kind": "script", "part_id": script})
	row3366(t, c, calm)
	awaited(t, "the new part is counted", func() bool {
		return slices.Contains(apps3667(t, c, attention3667+"&per_page=200"), busy)
	})
	if got := apps3667(t, c, attention3667+"&per_page=200"); slices.Contains(got, calm) {
		t.Errorf("one with nothing to release needs attention: %v", got)
	}
	kinds := []string{}
	for _, note := range rows(t, row3366(t, c, busy), "notes") {
		kinds = append(kinds, asString(note["kind"]))
	}
	if !slices.Contains(kinds, "unreleased") {
		t.Errorf("its state is %v", kinds)
	}
}

func TestIssue3667_EachEnvironmentHasItsRelease(t *testing.T) {
	c, admin := connectAs(t, devOwnerAPIKey), connect(t)
	name := "acc3667-four-" + unique1579()
	status, made := c.rest(http.MethodPost, "/api/v1/portal/applications", jsonBody(t, map[string]any{"name": name, "description": "Acceptance #3667", "environments": []string{"dev", "test", "staging", "prod"}}))
	t.Cleanup(func() {
		_, _, _ = admin.callRaw("manage_application", map[string]any{"command": "delete", "application": name})
	})
	if status/100 != 2 || asString(made["id"]) == "" {
		t.Fatalf("created: %d %v", status, made)
	}
	names := []string{}
	for _, env := range rows(t, row3366(t, c, name), "environments") {
		if _, told := env["release"]; !told {
			t.Errorf("an environment without its release: %v", env)
		}
		names = append(names, asString(env["name"]))
	}
	if !slices.Equal(names, []string{"dev", "test", "staging", "prod"}) {
		t.Errorf("the environments of the row: %v", names)
	}
}
