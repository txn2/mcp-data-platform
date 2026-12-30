//go:build integration

package acceptance

import (
	"net/http"
	"regexp"
	"testing"
)

// Acceptance for #3718: the page the platform serves for the portal tells
// 1Password to leave its fields alone, at every address of the portal. That the
// extension then does so is its maker's to say; it was read in its documentation
// (https://www.1password.dev/web/compatible-website-design/) and is not run here.
//
// Wire forms: none, a page is asked for with a GET and no body.
func TestIssue3718_ThePortalTellsOnePasswordToStayAway(t *testing.T) {
	body := regexp.MustCompile(`<body[^>]*\sdata-1p-ignore[\s>]`)
	for _, path := range []string{"/portal/", "/portal/assets", "/portal/work", "/portal/admin/connections"} {
		status, _, page := get2139(t, path)
		if status != http.StatusOK || !body.MatchString(page) {
			t.Errorf("GET %s answered %d without the attribute on its body", path, status)
		}
	}
}
