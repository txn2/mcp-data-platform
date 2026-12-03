package scriptlayer

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptexamples"
)

type stubVendors struct{}

func (stubVendors) Templates(context.Context) []scriptexamples.Example {
	return []scriptexamples.Example{{Name: "vectorline/embed_table", Description: "Embeds rows.", Vendor: "Vectorline"}}
}

func (stubVendors) Template(_ context.Context, name string) (scriptexamples.Example, bool) {
	if name != "vectorline/embed_table" {
		return scriptexamples.Example{}, false
	}
	return scriptexamples.Example{Name: name, Source: "def main():\n    return 1\n", Vendor: "Vectorline"}, true
}

// TestVendorTemplatesInHelpAndGet is #2880: help lists the templates the
// caller's catalogs publish, and get reads one, marked a template that is not
// run.
func TestVendorTemplatesInHelpAndGet(t *testing.T) {
	scriptexamples.SetVendors(stubVendors{})
	t.Cleanup(func() { scriptexamples.SetVendors(nil) })
	h, _ := newHandle()

	help := resultFields(t, call(t, h, authorCtx(), manageScriptInput{Command: cmdHelp}))
	templates, ok := help["vendor_templates"].([]any)
	require.True(t, ok, "help lists vendor templates")
	require.Len(t, templates, 1)
	first, ok := templates[0].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "Vectorline", first["vendor"])
	assert.Contains(t, help["read_a_template"], "get")

	got := resultFields(t, call(t, h, authorCtx(), manageScriptInput{Command: cmdGet, Name: "vectorline/embed_table"}))
	assert.Equal(t, true, got["template"])
	assert.Nil(t, got["builtin"])
	assert.Contains(t, got["message"], "cannot be run")

	res := call(t, h, authorCtx(), manageScriptInput{Command: cmdGet, Name: "vectorline/other"})
	assert.True(t, res.IsError, "a template the caller does not see is not found")
}
