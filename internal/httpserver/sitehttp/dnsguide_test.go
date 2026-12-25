package sitehttp

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site/siteconfig"
	"github.com/txn2/mcp-data-platform/internal/site/sitedns"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

const placeholderText = "Create an A record named {{name}} in {{zone}} for {{domain}}, pointing at {{address4}}."

// #3136: the Add domain dialog's instructions, filled in as the person types,
// for someone who manages the site only; and the added domain's answer.
func TestPortal_DNSInstructionsForAHostname(t *testing.T) {
	f := newFixture(t)
	f.rt.Live.Set(siteconfig.Config{PagesDomain: pagesDomain, DNSInstructions: placeholderText, DomainAddresses: []string{"198.51.100.20"}})
	const one = "/api/v1/portal/sites/" + siteName
	for _, u := range []*portal.User{userOwner, userManager, userAdmin} {
		rec := f.do(t, http.MethodGet, one+"/dns-instructions?hostname=shop.example.org", u, nil)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		g := decodeBody[sitedns.Guide](t, rec)
		assert.Equal(t, "Create an A record named shop in example.org for shop.example.org, pointing at 198.51.100.20.", g.Instructions, u.Email)
		assert.Contains(t, g.Prompt, "the zone example.org")
	}
	typing := decodeBody[sitedns.Guide](t, f.do(t, http.MethodGet, one+"/dns-instructions?hostname=shop.exa%3Cb%3E", userOwner, nil))
	assert.Contains(t, typing.Instructions, "named the name in your domain for the domain you add")
	assert.Empty(t, typing.Prompt)
	for u, status := range map[*portal.User]int{userViewer: http.StatusForbidden, userStranger: http.StatusNotFound} {
		rec := f.do(t, http.MethodGet, one+"/dns-instructions?hostname=shop.example.org", u, nil)
		assert.Equal(t, status, rec.Code, u.Email)
		assert.NotContains(t, rec.Body.String(), "198.51.100.20")
	}

	added := f.do(t, http.MethodPost, one+"/domains", userOwner, map[string]any{"hostname": "www.client.example", "environment": "stage"})
	require.Equal(t, http.StatusCreated, added.Code, added.Body.String())
	got := decodeBody[map[string]any](t, added)
	assert.Equal(t, "Create an A record named www in client.example for www.client.example, pointing at 198.51.100.20.", got["dns_instructions"])
	assert.NotEmpty(t, got["dns_prompt"])

	view := decodeBody[SiteView](t, f.do(t, http.MethodGet, one, userOwner, nil))
	assert.Equal(t, []string{"198.51.100.20"}, view.DomainAddresses)
	assert.Contains(t, view.DomainDNS, "www.client.example", "a domain not served yet has its instructions")
}

// #3139: the portal's grant answers whether the address has an account.
func TestPortal_GrantSaysWhetherTheAddressSignedIn(t *testing.T) {
	f := newFixture(t)
	f.rt.Service.SignedIn = nil
	const access = "/api/v1/portal/sites/" + siteName + "/access"
	rec := f.do(t, http.MethodPut, access, userOwner, map[string]any{"email": "jo@example.org", "level": "view"})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decodeBody[map[string]any](t, rec)
	assert.Equal(t, false, got["account_exists"])
	assert.Contains(t, got["note"], "has not signed in to the platform yet")
	assert.Equal(t, "jo@example.org", got["email"])
}
