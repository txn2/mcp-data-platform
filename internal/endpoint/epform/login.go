package epform

import "net/url"

// loginPath is the browser sign-in (pkg/browsersession's flow).
const loginPath = "/portal/auth/login"

// LoginURL is the deployment's browser sign-in returning to returnTo.
func LoginURL(returnTo string) string {
	return loginPath + "?" + url.Values{"return_to": {returnTo}}.Encode()
}
