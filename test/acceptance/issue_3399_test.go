//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Issue #3399: the list of automations, a new one, and several at once.
//
// Wire forms: the list takes query strings; a new automation and an action on several
// are JSON objects of strings and an array of ids. No
// parameter admits a second form.

// TestIssue3399_ANewAutomationIsInTheList with its name in code made for it,
// found by its words, and counted beside each filter.
func TestIssue3399_ANewAutomationIsInTheList(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	title := "Weekly sales " + nonce("acc3399")
	free := c.got(automationsAPI + "/name-available?name=" + q(title))
	if free["available"] != true || free["name"] == "" {
		t.Fatalf("a new name is not free: %v", free)
	}
	made := c.does(http.StatusCreated, http.MethodPost, automationsAPI, "", map[string]any{"display_name": title, "description": "Adds up the sales.", "start_with": "empty"})
	id, _ := made["id"].(string)
	t.Cleanup(func() { c.rest(http.MethodDelete, automationsAPI+"/"+id, http.NoBody) })
	if made["name"] != free["name"] {
		t.Errorf("the name in code is %v, the form said %v", made["name"], free["name"])
	}
	if again := c.got(automationsAPI + "/name-available?name=" + q(title)); again["available"] != false || again["reason"] == "" {
		t.Errorf("a name that is taken is offered again: %v", again)
	}
	out := c.got(automationsAPI + "/list?f.show=yours&q=" + q(title))
	if list := rows(t, out, "items"); len(list) != 1 || list[0]["id"] != id || list[0]["can_change"] != true {
		t.Errorf("the list finds %v", out["items"])
	}
	if out["total"] != float64(1) || under(out, "filters", "owner") == nil {
		t.Errorf("the numbers beside the list are missing: %v", out)
	}
	peer := connectAs(t, devPeerAPIKey)
	if row := peer.listed(id, ""); row == nil || row["can_change"] != false {
		t.Errorf("another member sees %v", row)
	}
}

// TestIssue3399_SeveralAreTurnedOffAtOnce, and one that is not the caller's is
// left as it was, with the reason.
func TestIssue3399_SeveralAreTurnedOffAtOnce(t *testing.T) {
	owner, peer := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	mine, _ := owner.automation("acc3399", regionReport, nil, nil)
	theirs, _ := peer.automation("acc3399", regionReport, nil, nil)
	out := owner.does(http.StatusOK, http.MethodPost, automationsAPI+"/bulk", "", map[string]any{"action": "disable", "ids": []string{mine, theirs}})
	if len(listIn(out["applied"])) != 1 || out["requested"] != float64(2) {
		t.Errorf("the answer counts %v", out)
	}
	if left := named(rows(t, out, "skipped"), "id", theirs); left == nil || left["reason"] == "" {
		t.Errorf("the other person's is not named: %v", out)
	}
	if owner.listed(mine, "")["state"] != "off" || peer.listed(theirs, "")["state"] == "off" {
		t.Error("the wrong ones are off")
	}
	owner.does(http.StatusOK, http.MethodPost, automationsAPI+"/bulk", "", map[string]any{"action": "enable", "ids": []string{mine}})
	if owner.listed(mine, "")["state"] == "off" {
		t.Error("it was not turned on again")
	}
}
