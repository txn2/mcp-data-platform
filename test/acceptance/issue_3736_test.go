//go:build integration

package acceptance

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Acceptance for #3736: an entry on a work item says which logbook it is in and
// what each of its values is. The page is read in a browser, on a desktop, a
// wide screen and a phone: ui/e2e/logbooks. The pages beside their approved
// pictures are ui/e2e/approved.
//
// Wire forms: an entry's values are an object by the key of the field, with a
// yes or no as a boolean, an amount as an object and a length of time as a
// string.

// held3736 is what the page has to say of one entry, as ui/e2e/logbooks reads it.
type held3736 struct {
	Logbook string            `json:"logbook"`
	Values  map[string]string `json:"values"`
	Totals  map[string]string `json:"totals"`
	Note    string            `json:"note"`
	Wide    bool              `json:"wide"`
}

func browser3736(t *testing.T, w *work3259, ref string, held ...held3736) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("npx", "playwright", "test", "--config", "e2e/logbooks/playwright.config.ts")
	cmd.Dir = filepath.Join(root, "ui")
	cmd.Env = append(os.Environ(), "LOGBOOKS_BASE_URL="+baseURL(), "PORTAL_API_KEY="+keyPeer2892,
		"LOGBOOKS_ITEM=/portal/projects/"+w.id+"/work/"+ref, "LOGBOOKS_HELD="+asJSON(held))
	out, err := cmd.CombinedOutput()
	t.Logf("playwright against %s:\n%s", baseURL(), out)
	if err != nil {
		t.Fatalf("the page does not say what the entries record: %v", err)
	}
}

// TestIssue3736_OneSignOffIsReadWithoutPointing covers criterion 1: a logbook
// with one yes or no, which the page of v1.201.0 showed as "Yes" alone.
func TestIssue3736_OneSignOffIsReadWithoutPointing(t *testing.T) {
	admin := connect(t)
	log := log3712(t, admin, spec3712{label: "Sign-off", fields: []any{field3712("Approved", "yes_no")}})
	w := newWork3711(t, "Shop window")
	it := w.item(t, map[string]any{"title": "Choose the lettering"})
	add3712(t, w.peer, http.StatusCreated, on3712("work_item", asString(it["id"]), asString(log["key"]), map[string]any{"approved": true}, map[string]any{"note": "The second draft"}))
	browser3736(t, w, asString(it["reference"]), held3736{
		Logbook: asString(log["label"]), Values: map[string]string{"Approved": "Yes"}, Note: "The second draft",
	})
}

// TestIssue3736_ThreeLogbooksAreThreeParts covers criteria 2, 3 and 4: each part
// has its name and its own totals, and one of eight fields fits. The entries are
// recorded with the request v1.201.0 takes, whose entries are kept as they were
// (criterion 5).
func TestIssue3736_ThreeLogbooksAreThreeParts(t *testing.T) {
	admin := connect(t)
	hours := log3712(t, admin, spec3712{label: "Hours", fields: []any{field3712("Worked", "duration")}})
	spent := log3712(t, admin, spec3712{label: "Expenses", fields: []any{
		field3712("Amount", "money", map[string]any{"currency": "USD"}), field3712("Paid to", "text"),
	}})
	visit := log3712(t, admin, spec3712{label: "Site visits with the landlord and the inspector", fields: []any{
		field3712("Passed", "yes_no"), field3712("Inspector", "text"), field3712("Floor", "whole_number"), field3712("Doors open", "yes_no"),
		field3712("Sockets", "whole_number"), field3712("Meter", "text"), field3712("Time on site", "duration"), field3712("Next step", "text"),
	}})
	w := newWork3711(t, "Harbor Street")
	it := w.item(t, map[string]any{"title": "Fit the counter"})
	id := asString(it["id"])
	long := "The inspector asks for a second socket beside the counter, a cover over the meter and a sign at the back door before the next visit."
	for _, e := range []struct {
		log map[string]any
		// values are by the name of the field.
		values map[string]any
		note   string
	}{
		{hours, map[string]any{"Worked": "1h 30m"}, "Measured twice"},
		{spent, map[string]any{"Amount": map[string]any{"amount": 185, "currency": "USD"}, "Paid to": "Harbor Timber"}, "Oak for the top"},
		{visit, map[string]any{
			"Passed": false, "Inspector": "Harbor Inspections", "Floor": 2, "Doors open": true, "Sockets": 14, "Meter": "HB-2210",
			"Time on site": "45m", "Next step": "Order the cover",
		}, long},
	} {
		values := map[string]any{}
		for _, f := range asList(e.log["fields"]) {
			values[asString(f["key"])] = e.values[asString(f["label"])]
		}
		add3712(t, w.peer, http.StatusCreated, on3712("work_item", id, asString(e.log["key"]), values, map[string]any{"note": e.note}))
	}
	browser3736(t, w, asString(it["reference"]),
		held3736{Logbook: asString(hours["label"]), Values: map[string]string{"Worked": "1h 30m"}, Totals: map[string]string{"Worked": "1h 30m"}, Note: "Measured twice"},
		held3736{Logbook: asString(spent["label"]), Values: map[string]string{"Amount": "185.00 USD", "Paid to": "Harbor Timber"}, Totals: map[string]string{"Amount": "185.00 USD"}, Note: "Oak for the top"},
		held3736{Logbook: asString(visit["label"]), Values: map[string]string{
			"Passed": "No", "Inspector": "Harbor Inspections", "Floor": "2", "Doors open": "Yes", "Sockets": "14", "Meter": "HB-2210",
			"Time on site": "45m", "Next step": "Order the cover",
		}, Totals: map[string]string{"Time on site": "45m"}, Note: long, Wide: true},
	)
}
