package assetrefs_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/assetrefs"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
)

// TestRewriteMatchesTheDisplaySpelling: a page that names a declared resource
// under the deployment's scheme loads it, as one naming it canonically does
// (#3104).
func TestRewriteMatchesTheDisplaySpelling(t *testing.T) {
	require.NoError(t, refscheme.Configure("acme", ""))
	t.Cleanup(func() { _ = refscheme.Configure("", "") })

	content := []byte(`<img src="acme://global/brand/logo.png"><img src="` + logoURI + `"><img src="acme://global/brand/photo.jpg">`)
	out := string(assetrefs.Rewrite(content, "text/html", testBase, testAssetID,
		refs([2]string{logoURI, logoToken}, [2]string{photoURI, photoToken})))

	assert.Equal(t, `<img src="https://platform.example.com/portal/refs/asset_1/tok-logo">`+
		`<img src="https://platform.example.com/portal/refs/asset_1/tok-logo">`+
		`<img src="https://platform.example.com/portal/refs/asset_1/tok-photo">`, out)
}

// TestRewriteMatchesADisplaySpelledDownloadAnchor: a download anchor naming
// a declared resource under the deployment's scheme gets the attachment URL,
// as the canonical spelling's does (#3104).
func TestRewriteMatchesADisplaySpelledDownloadAnchor(t *testing.T) {
	require.NoError(t, refscheme.Configure("acme", ""))
	t.Cleanup(func() { _ = refscheme.Configure("", "") })

	want := `<a href="https://platform.example.com/portal/refs/asset_1/tok-photo?download=1" download>p</a>`
	for _, spelled := range []string{"acme://global/brand/photo.jpg", photoURI} {
		content := `<a href="` + spelled + `" download>p</a>`
		out := assetrefs.Rewrite([]byte(content), "text/html", testBase, testAssetID, refs([2]string{photoURI, photoToken}))
		assert.Equal(t, want, string(out), spelled)
	}
	undeclared := `<a href="acme://global/brand/other.jpg" download>p</a>`
	assert.Equal(t, undeclared, string(assetrefs.Rewrite([]byte(undeclared), "text/html", testBase, testAssetID,
		refs([2]string{photoURI, photoToken}))), "an undeclared display spelling is left as written")
}

// TestRewriteLeavesAnUndeclaredDisplaySpellingAlone: the display spelling is
// a second name for a declared reference, never a grant of its own.
func TestRewriteLeavesAnUndeclaredDisplaySpellingAlone(t *testing.T) {
	require.NoError(t, refscheme.Configure("acme", ""))
	t.Cleanup(func() { _ = refscheme.Configure("", "") })

	content := `<img src="acme://persona/finance/secret.png">`
	out := assetrefs.Rewrite([]byte(content), "text/html", testBase, testAssetID, refs([2]string{logoURI, logoToken}))
	assert.Equal(t, content, string(out))
}
