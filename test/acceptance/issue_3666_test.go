//go:build integration

package acceptance

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

// Acceptance for #3666: the Automations widget of Home lists a person's
// automations with the failed ones first, says why they failed, and runs one
// now for a person who may. That 20 others do not push a failed one out, and
// what a reader is not told of a failure, are held by the list's own tests on a
// real database.
//
// Wire forms: GET /api/v1/portal/scripts/list takes f.show, first, sort, q and
// per_page in its query; POST .../runs takes a JSON object whose params is an
// object, PUT .../runs/{id}/looked one whose note is a string.

const failing3666 = `def main():
    """Fails with a reason of its own."""
    fail("the warehouse did not answer")
`

// ids3666 is the ids in the order of the list.
func ids3666(t *testing.T, c *client, query string) []string {
	t.Helper()
	out := []string{}
	for _, row := range rows(t, c.got(automationsAPI+"/list?"+query), "items") {
		out = append(out, asString(row["id"]))
	}
	return out
}

func TestIssue3666_AFailedOneIsFirstUntilSomebodyLooksAtIt(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	label := nonce("acc3666")
	soon, soonName := c.automation(label, regionReport, nil, nil)
	c.starts(soon, map[string]any{"kind": "schedule", "cron": "@daily", "timezone": "UTC"})
	c.ran(soonName, "succeeded", nil)
	bad, badName := c.automation(label, failing3666, nil, nil)
	run := c.ran(badName, "failed", nil)

	widget := "f.show=yours&per_page=5&q=" + q(label)
	for _, sort := range []string{"next_run", "-last_run", "name"} {
		if got := ids3666(t, c, widget+"&first=attention&sort="+sort); !slices.Equal(got, []string{bad, soon}) {
			t.Errorf("in the order %s the failed one is not first: %v", sort, got)
		}
	}
	if got := ids3666(t, c, widget+"&sort=next_run"); !slices.Equal(got, []string{soon, bad}) {
		t.Errorf("one without a planned run is not last: %v", got)
	}
	if got := ids3666(t, c, "f.show=attention&q="+q(label)); !slices.Equal(got, []string{bad}) {
		t.Errorf("need attention: %v", got)
	}
	if failure := under(c.listed(bad, ""), "last_run", "failure"); !strings.Contains(asJSON(failure), "the warehouse did not answer") {
		t.Errorf("the reason is missing: %v", failure)
	}

	c.does(http.StatusOK, http.MethodPut, automationsAPI+"/"+bad+"/runs/"+run+"/looked", "", map[string]any{"note": "Known."})
	if got := ids3666(t, c, widget+"&first=attention&sort=next_run"); !slices.Equal(got, []string{soon, bad}) {
		t.Errorf("somebody looked at it, and it is still first: %v", got)
	}
	if status, out := c.rest(http.MethodGet, automationsAPI+"/list?first=failed", http.NoBody); status != http.StatusBadRequest {
		t.Errorf("a word that first does not know: %d %v", status, out)
	}
}

func TestIssue3666_StartedFromHomeItSaysHowItWent(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	id, _ := c.automation("acc3666run", regionReport, nil, nil)
	status, started := c.rest(http.MethodPost, automationsAPI+"/"+id+"/runs", jsonBody(t, map[string]any{"params": map[string]any{}}))
	if status >= http.StatusMultipleChoices {
		t.Fatalf("starting it: %d %v", status, started)
	}
	awaited(t, "the list says that it is done", func() bool {
		row := c.listed(id, "")
		switch state := asString(row["state"]); state {
		case "running":
			return false
		case "working":
			return asString(under(row, "last_run", "status")) == "succeeded"
		default:
			t.Fatalf("while it runs the list says %s", state)
			return false
		}
	})
}

func TestIssue3666_WhoMayNotRunOneIsNotOfferedIt(t *testing.T) {
	owner, peer := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	id, _ := owner.automation("acc3666may", regionReport, nil, nil)
	if row := owner.listed(id, ""); row["can_change"] != true {
		t.Errorf("its owner may not run it: %v", row)
	}
	if row := peer.listed(id, ""); row == nil || row["can_change"] != false {
		t.Errorf("another member is offered the button: %v", row)
	}
	if got := ids3666(t, peer, "f.show=yours&per_page=200"); slices.Contains(got, id) {
		t.Error("another member has it among their own")
	}
	if status, out := peer.rest(http.MethodPost, automationsAPI+"/"+id+"/runs", jsonBody(t, map[string]any{"params": map[string]any{}})); status != http.StatusNotFound {
		t.Errorf("another member starts it: %d %v", status, out)
	}
}
