//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Acceptance for #2995, run in the refscheme environment
// (server.reference_scheme: acme): an HTML file written with the
// deployment's scheme, PUT through an upload link and saved as an asset with
// content_ref, has its declared references rewritten as the same page sent
// inline does.
//
// Wire forms: manage_resource upload_link takes action, filename, path,
// display_name, description and content_type as strings and size_bytes as a
// JSON number; save_asset and manage_asset update take content_ref and
// content_type as strings and references as a JSON array of strings, sent as
// literal tools/call params; the PUT carries the page as its raw body.

func TestIssue2995_AnUploadedPageUnderTheSchemeResolvesItsReferences(t *testing.T) {
	needsScheme2776(t)
	c := connect(t)
	logo := globalLogo2974(t, c, "brand-"+unique1579())
	if !strings.HasPrefix(logo, scheme2776+"://") {
		t.Fatalf("the logo's address is not under the scheme: %s", logo)
	}
	ref := uploaded2974(t, c, "acc-2995-"+unique1579(), page2974(logo))
	refs := []string{logo}

	fromFile := saved2962(t, c, map[string]any{"content_type": "text/html", "content_ref": ref, "references": refs})
	updated := saved2962(t, c, map[string]any{"content_type": "text/html", "content": "<p>first</p>"})
	c.call("manage_asset", map[string]any{"action": "update", "asset_id": updated, "content_ref": ref, "references": refs})

	for what, id := range map[string]string{"save_asset content_ref": fromFile, "update content_ref": updated} {
		got := served2974(t, c, id)
		if strings.Contains(got, scheme2776+"://") || !strings.Contains(got, "/portal/refs/") {
			t.Errorf("%s: the declared reference was served as written: %s", what, got)
		}
	}
}
