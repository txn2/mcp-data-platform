//go:build integration

package acceptance

import (
	"testing"
)

// Issue #3347: domains.
//
// Wire forms: a domain is written with strings; no parameter admits a second
// form.

// TestIssue3347_ADomainHasTablesAndIsDeletedWithUndo.
func TestIssue3347_ADomainHasTablesAndIsDeletedWithUndo(t *testing.T) {
	c, word := connectAs(t, devOwnerAPIKey), nonce("acc3347")
	domain := c.defined("domain", "Stores "+word, map[string]any{"description": "Everything about stores."})
	if named(rows(t, c.got(catalogAPI+"/definitions/list?kind=domain&q="+word), "items"), "reference", domain) == nil {
		t.Fatal("the domain is not listed")
	}
	onUse(t, c, domain)
	deletedAndBack(t, c, domain)
	readsOnly(t, domain)
}
