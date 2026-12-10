package portal

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestUnnamedRefs: a declared reference the content does not hold as written
// is reported, since nothing is rewritten to serve it (#2974).
func TestUnnamedRefs(t *testing.T) {
	body := `<img src="mcp://global/brand/logo.svg">`
	assert.Empty(t, unnamedRefs(body, "text/html", []string{"mcp://global/brand/logo.svg"}))
	assert.Equal(t, []string{"plexara://global/brand/logo.svg"},
		unnamedRefs(body, "text/html", []string{"mcp://global/brand/logo.svg", " plexara://global/brand/logo.svg "}))
	assert.Nil(t, unnamedRefs("\x89PNG", "image/png", []string{"mcp://x"}), "binary content is not scanned")
	assert.Nil(t, unnamedRefs("", "text/html", []string{"mcp://x"}))
	assert.Empty(t, unnamedNotice(nil))
	assert.Contains(t, unnamedNotice([]string{"mcp://x"}), "mcp://x")
	result := map[string]any{fieldMessage: "ok."}
	addUnnamedFields(result, []string{"mcp://x"})
	assert.Equal(t, []string{"mcp://x"}, result[fieldUnnamedReferences])
	assert.Contains(t, result[fieldMessage], "does not name")
	addUnnamedFields(map[string]any{}, nil)
}
