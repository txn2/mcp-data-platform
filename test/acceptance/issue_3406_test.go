//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Issue #3406: the code, its tests, and a save over somebody else's.
//
// Wire forms: JSON objects of strings and a boolean. No
// parameter admits a second form.

// TestIssue3406_TheSecondSaveIsToldAboutTheFirst and nothing is written over.
func TestIssue3406_TheSecondSaveIsToldAboutTheFirst(t *testing.T) {
	c, admin := connectAs(t, devOwnerAPIKey), connect(t)
	id, _ := c.automation("acc3406", regionReport, nil, nil)
	version := fmt.Sprint(c.listed(id, "")["version"])
	admin.does(http.StatusOK, http.MethodPut, automationsAPI+"/"+id+"/metadata", version, map[string]any{"description": "Written by the administrator."})
	out := c.does(http.StatusConflict, http.MethodPut, automationsAPI+"/"+id+"/metadata", version, map[string]any{"description": "Written by the owner."})
	if out["changed_by"] == nil || out["changed_at"] == nil {
		t.Errorf("the refusal does not say who and when: %v", out)
	}
	source := c.got(automationsAPI + "/" + id)["source"]
	c.does(http.StatusConflict, http.MethodPut, automationsAPI+"/"+id+"/source", version, map[string]any{"source": source, "change_summary": "Nothing.", "user_agreed": true})
}

// TestIssue3406_TheTestsAreReadAndRun, and only its owner runs them.
func TestIssue3406_TheTestsAreReadAndRun(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	id, _ := c.automation("acc3406", regionReport, nil, nil)
	path := automationsAPI + "/" + id + "/tests"
	if out := c.got(path); out["kept"] != true || len(rows(t, out, "tests")) == 0 {
		t.Errorf("the tests of the save are %v", out)
	}
	if out := c.does(http.StatusOK, http.MethodPost, path, "", map[string]any{}); out["failed"] != float64(0) || out["passed"] == float64(0) {
		t.Errorf("run now they are %v", out)
	}
	if status, _ := connectAs(t, devPeerAPIKey).based(http.MethodPost, path, "", map[string]any{}); status != http.StatusNotFound && status != http.StatusForbidden {
		t.Errorf("another member runs them: %d", status)
	}
}

// TestIssue3406_AFormIsTriedWithoutAnAnswerBeingKept.
func TestIssue3406_AFormIsTriedWithoutAnAnswerBeingKept(t *testing.T) {
	admin := connect(t)
	id, _ := admin.automation("acc3406", formSource(formFields), nil, nil)
	asked := admin.does(http.StatusOK, http.MethodPost, automationsAPI+"/"+id+"/form-try/questions", "", map[string]any{})
	if len(rows(t, asked, "fields")) == 0 {
		t.Fatalf("the form asks nothing: %v", asked)
	}
	tried := admin.does(http.StatusOK, http.MethodPost, automationsAPI+"/"+id+"/form-try", "", map[string]any{"values": map[string]any{"email": "dana@example.com", "message": "Only a try."}})
	if tried["accepted"] != true {
		t.Errorf("the try answered %v", tried)
	}
	if wrong := admin.does(http.StatusOK, http.MethodPost, automationsAPI+"/"+id+"/form-try", "", map[string]any{"values": map[string]any{"message": "No address."}}); under(wrong, "errors", "email") == nil {
		t.Errorf("a form without its address answered %v", wrong)
	}
	if again := admin.does(http.StatusOK, http.MethodPost, automationsAPI+"/"+id+"/form-try/questions", "", map[string]any{}); strings.Contains(asJSON(again), "Only a try.") {
		t.Errorf("a try was kept: %v", again)
	}
}
