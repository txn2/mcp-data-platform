package approval

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPortalLink(t *testing.T) {
	assert.Equal(t, "https://x.io/portal/approvals/apr_1", PortalLink("https://x.io/", "apr_1"))
	assert.Equal(t, "https://x.io/portal/approvals/a%2Fb", PortalLink("https://x.io", "a/b"))
	assert.Equal(t, "https://x.io/portal/approvals", PortalLink("https://x.io", ""))
	assert.Empty(t, PortalLink("", "apr_1"))
}
