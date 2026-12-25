//go:build integration

package acceptance

import (
	"testing"
)

// Acceptance for #3497: a form's source says which form it belongs to, and is
// found by the form's title.
//
// Wire forms: the list and the page take a query of strings. No parameter
// admits a second form.

func TestIssue3497_AFormsSource(t *testing.T) {
	c := connect(t)
	form := form3572(t, c)
	items := rows(t, c.got(adminWebhooks+"list?f.kind=form&q="+q(form)), "items")
	if len(items) == 0 {
		t.Fatalf("no source of the form %s is listed", form)
	}
	name, _ := items[0]["name"].(string)
	page := c.got(adminWebhooks + "sources/" + name + "/page")
	of := asMap(page["form"])
	if of["title"] == "" || of["script_id"] == "" || of["endpoint"] == "" || of["gone"] == true {
		t.Errorf("the form of %s: %v", name, page)
	}
	if page["what"] != of["title"] {
		t.Errorf("it is shown as %v, and its form is %v", page["what"], of["title"])
	}
}
