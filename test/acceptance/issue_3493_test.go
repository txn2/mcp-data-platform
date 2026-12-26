//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Acceptance for #3493: the tables of an application database are listed, the
// ones a source can read apart from the others.
//
// Wire forms: the route takes a path of strings; manage_schema add takes its
// arguments as JSON strings and version as a number.

func TestIssue3493_TheTablesASourceCanRead(t *testing.T) {
	c := connect(t)
	schema := outbox2408(t, c)
	path := adminWebhooks + "databases/" + conn2404 + "/tables"
	items := rows(t, c.got(path), "items")
	if box := itemNamed(items, schema+".outbox"); box["usable"] != true || box["outbox"] != true || box["waiting"] == nil {
		t.Errorf("the outbox: %v", box)
	}
	if other := itemNamed(items, schema+".orders"); other == nil || other["usable"] == true || strings.TrimSpace(asJSONString(t, other["why"])) == `""` {
		t.Errorf("a table that is no outbox: %v", other)
	}
	recorded(t, "webhook_list_tables", conn2404, "")
	onlyAdministrators(t, path)
}
