package outsidebrand

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/pageframe"
	"github.com/txn2/mcp-data-platform/internal/refnumber"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// SignInFailed answers a sign-in to the portal that could not begin (#3537): a
// page with a way to try again for a browser, and what it always got for a
// program.
func SignInFailed(p *platform.Platform) func(w http.ResponseWriter, r *http.Request, message string, err error) {
	return func(w http.ResponseWriter, r *http.Request, message string, err error) {
		if !pageframe.WantsPage(r) {
			http.Error(w, message, http.StatusInternalServerError)
			return
		}
		d := Of(p, Name(p))
		pageframe.Show(w, http.StatusInternalServerError, d, SignInCard(d, r.URL.RequestURI(), refnumber.Fault(r, "sign-in: "+message, err)))
	}
}

// SignInCard is the page of a sign-in that could not begin, again being the
// address that starts it once more.
func SignInCard(d pageframe.Deployment, again, number string) pageframe.Card {
	return pageframe.Card{
		Heading: "Signing in could not start",
		Lines:   []pageframe.Line{pageframe.Say("The fault is on our side, not in your account."), pageframe.Say("Try again in a few minutes.")},
		Actions: []pageframe.Action{{Label: "Try again", Href: again, Primary: true}},
		More:    []pageframe.Line{d.FaultLine(number)},
	}
}
