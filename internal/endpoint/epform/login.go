package epform

import "net/url"

// loginPath is the browser sign-in (pkg/browsersession's flow).
const loginPath = "/portal/auth/login"

// LoginURL is the deployment's browser sign-in returning to returnTo.
func LoginURL(returnTo string) string {
	return loginPath + "?" + url.Values{"return_to": {returnTo}}.Encode()
}

// LoginAs is LoginURL that goes through the sign-in even in a browser that has
// one: to read the account anew, or with choose to ask which account to use.
func LoginAs(returnTo string, choose bool) string {
	if !choose {
		return LoginURL(returnTo)
	}
	return LoginURL(returnTo) + "&prompt=select_account"
}
