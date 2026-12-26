//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"testing"
)

// Issue #3423: the page of a vendor template.
//
// Wire forms: a JSON object of strings. No
// parameter admits a second form.

// TestIssue3423_ATemplateSaysWhatItReachesAndIsCopiedByName: its steps in plain
// words, the systems the reader cannot use, and a copy with a name for people.
func TestIssue3423_ATemplateSaysWhatItReachesAndIsCopiedByName(t *testing.T) {
	admin := connect(t)
	v := knowledgeVendor2880(t, admin, "acc-3423", false)
	v.setTrust(v.trusted, true)
	v.importNow("applied")
	c, _ := persona2880(t, admin, "acc-3423-copier", v.trusted)
	page := "/api/v1/portal/vendor-templates/" + v.catalog + "/ledger_key"
	detail := c.got(page)
	if names, _ := detail["step_names"].(map[string]any); len(names) == 0 {
		t.Errorf("the steps have no names: %v", detail["step_names"])
	}
	if s := named(rows(t, detail, "systems"), "name", "warehouse"); s == nil || s["cannot_use"] != true {
		t.Errorf("the reader is not told about the warehouse: %v", detail["systems"])
	}
	title := "Ledger key " + nonce("acc3423")
	made := c.does(http.StatusCreated, http.MethodPost, page+"/use", "", map[string]any{"display_name": title, "connection": v.trusted})
	name := fmt.Sprint(made["name"])
	t.Cleanup(func() { _, _, _ = admin.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	if row := c.listed(fmt.Sprint(made["id"]), ""); row == nil || row["display_name"] != title || row["name"] != name {
		t.Errorf("the copy in the list is %v", row)
	}
	says(t, c.does(http.StatusUnprocessableEntity, http.MethodPost, page+"/use", "", map[string]any{"display_name": title, "connection": v.trusted}), "exists")
}
