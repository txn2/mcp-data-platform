package contentrefs

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/refscheme"
)

// TestUndeclaredReadsEitherSpelling: a reference declared under the
// deployment's scheme is declared, whichever spelling the body names it in,
// and one not declared is reported in either spelling (#3104).
func TestUndeclaredReadsEitherSpelling(t *testing.T) {
	require.NoError(t, refscheme.Configure("acme", ""))
	t.Cleanup(func() { _ = refscheme.Configure("", "") })

	body := `<img src="acme://global/products/widget.png"><img src="mcp://global/products/widget.png">` +
		`<img src="acme://global/products/other.png"><img src="mcp://global/products/third.png">`
	assert.Equal(t, []string{"mcp://global/products/other.png", "mcp://global/products/third.png"},
		Undeclared(body, []string{" acme://global/products/widget.png "}))
	assert.Equal(t, []string{"mcp://global/products/other.png", "mcp://global/products/third.png"},
		Undeclared(body, []string{"mcp://global/products/widget.png"}), "the canonical spelling behaves as before")
}

func TestShownRefAtReadsTheDisplaySpelling(t *testing.T) {
	assert.Empty(t, shownRefAt("acme://global/a.png'"), "with no scheme set only the canonical spelling is read")
	require.NoError(t, refscheme.Configure("acme", ""))
	t.Cleanup(func() { _ = refscheme.Configure("", "") })
	assert.Equal(t, "acme://global/a.png", shownRefAt(`acme://global/a.png" download>`))
	assert.Equal(t, "acme://global/a.png", shownRefAt(`acme://global/a.png`))
	assert.Equal(t, "mcp://global/a.png", shownRefAt(`mcp://global/a.png"`))
	assert.Empty(t, shownRefAt(`acme:nothing"`))
	assert.Empty(t, shownRefAt(`https://example.com/a.png"`))
}
