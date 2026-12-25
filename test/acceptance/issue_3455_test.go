//go:build integration

package acceptance

import (
	"testing"
)

// Issue #3455: the documents that describe the APIs, as the scans keep them.
//
// Wire forms: the list is an address with filters; nothing takes a second JSON
// form.

// TestIssue3455_TheDocumentsAreListedWithWhatTheyAre, for administrators.
func TestIssue3455_TheDocumentsAreListedWithWhatTheyAre(t *testing.T) {
	c, path := connect(t), "/api/v1/admin/catalog/documents/list"
	onlyAdministrators(t, path)
	out := c.got(path + "?sort=-size")
	documents := rows(t, out, "items")
	if len(documents) == 0 {
		t.Fatal("the dev stack has an API with a document, and none is listed")
	}
	c.got(path + "?sort=name")
	for _, d := range documents {
		if d["state"] != "read" && d["state"] != "missing" && d["state"] != "connection_deleted" || asString(d["format"]) == "" || asString(d["connection"]) == "" {
			t.Errorf("a document says %v", d)
		}
	}
	if number(t, c.got(path+"?f.state="+asString(documents[0]["state"])), "total") < 1 {
		t.Error("the filter by state finds nothing")
	}
}
