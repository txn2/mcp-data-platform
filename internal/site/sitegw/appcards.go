package sitegw

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/endpoint/ephttp"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/pageframe"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitecards"
)

// cards are the pages shown in place of a site; nil without a gateway.
func (p *Pages) cards() *sitecards.Pages {
	if p.gateway == nil {
		return nil
	}
	return p.gateway.deps.Cards
}

// denial is a request an application's address does not serve: the
// application's name, the status, and what a program reads.
type denial struct {
	app    string
	status int
	plain  string
}

// say answers a browser with c, and a program with the JSON it always got.
func (p *Pages) say(w http.ResponseWriter, r *http.Request, d denial, c func(sitecards.App) pageframe.Card) {
	cards := p.cards().Of(d.app)
	cards.Refuse(w, r, d.status, c(cards), func() { httpjson.WriteError(w, d.status, d.plain) })
}

// badLink refuses a sign-in link that names no address of an application's.
func (p *Pages) badLink(w http.ResponseWriter, r *http.Request) {
	c := p.cards().BadLink()
	c.Lines = []pageframe.Line{pageframe.Say("Open the application again from where you found it.")}
	p.cards().Refuse(w, r, http.StatusBadRequest, c, func() {
		httpjson.WriteError(w, http.StatusBadRequest, "this sign-in link is not valid")
	})
}

// cannotSignIn is a deployment without what a sign-in takes.
func (p *Pages) cannotSignIn(w http.ResponseWriter, r *http.Request, host string, d denial) {
	p.say(w, r, d, func(a sitecards.App) pageframe.Card { return a.NoSignIn(host) })
}

// onceMore refuses a sign-in that cannot be finished, and leads to the page it
// was for, where another one begins.
func (p *Pages) onceMore(w http.ResponseWriter, r *http.Request, app, target, plain string) {
	if !isLocalURL(target) {
		target = pathSep
	}
	p.say(w, r, denial{app, http.StatusBadRequest, plain}, func(a sitecards.App) pageframe.Card {
		return a.OnceMore(site.NormalizeHost(r.Host), target)
	})
}

// refusePage is ephttp's PageRoute.Refuse on an application's page origin: a
// page to a browser's window, and nothing, false, to a program, a call to
// /endpoints/ and a refusal no page is drawn for.
func (p *Pages) refusePage(app *application.Application) func(http.ResponseWriter, *http.Request, int, error) bool {
	return func(w http.ResponseWriter, r *http.Request, status int, why error) bool {
		if !pageframe.WantsPage(r) || strings.HasPrefix(r.URL.Path, prefixEP) || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
			return false
		}
		v, _ := p.openViewer(r, app.ID)
		return p.cards().Of(app.Name).Instead(w, r, status, why, sitecards.Seen{
			Email: v.Email, Other: otherAccountPath(sitecards.Back(r)), NoSignIn: errors.Is(why, ephttp.ErrNoApplicationIdentity),
		})
	}
}

// otherAccountPath is the address on a page origin that signs in with another
// account and returns to target.
func otherAccountPath(target string) string {
	return pathAuth + "?" + url.Values{queryPath: {target}, sitecards.AccountParam: {sitecards.OtherAccount}}.Encode()
}
