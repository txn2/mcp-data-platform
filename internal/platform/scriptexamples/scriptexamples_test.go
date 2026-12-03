package scriptexamples

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFieldsMarksTheExampleBuiltin(t *testing.T) {
	got := Example{Name: "example-daily-sales", Description: "Daily sales.", Source: "def main():\n    pass\n"}.Fields()
	assert.Equal(t, "example-daily-sales", got["name"])
	assert.Equal(t, true, got["builtin"])
	assert.Contains(t, got["message"], "not a stored script")
}

func TestVendorTemplatesUnset(t *testing.T) {
	SetVendors(nil)
	if VendorTemplates(context.Background()) != nil {
		t.Fatal("no source lists nothing")
	}
	if _, ok := LookupVendor(context.Background(), "a/b"); ok {
		t.Fatal("no source finds nothing")
	}
	f := Example{Name: "a/b", Vendor: "Acme"}.Fields()
	if tmpl, _ := f["template"].(bool); !tmpl || f["vendor"] != "Acme" || f["builtin"] != nil {
		t.Fatalf("a vendor template is marked a template: %v", f)
	}
}
