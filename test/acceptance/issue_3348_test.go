//go:build integration

package acceptance

import (
	"testing"
)

// Issue #3348: data products.
//
// Wire forms: a data product is written with strings; no parameter admits a
// second form.

// TestIssue3348_ADataProductHasTablesAndIsDeletedWithUndo.
func TestIssue3348_ADataProductHasTablesAndIsDeletedWithUndo(t *testing.T) {
	c, word := connectAs(t, devOwnerAPIKey), nonce("acc3348")
	product := c.defined("data_product", "Daily sales "+word, map[string]any{"description": "Sales a day."})
	if named(rows(t, c.got(catalogAPI+"/definitions/list?kind=data_product&q="+word), "items"), "reference", product) == nil {
		t.Fatal("the data product is not listed")
	}
	onUse(t, c, product)
	deletedAndBack(t, c, product)
	readsOnly(t, product)
}
