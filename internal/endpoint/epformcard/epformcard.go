// Package epformcard is what the tile and PDF renderers draw in place of a
// form an asset embeds (#2431).
package epformcard

import (
	"cmp"
	"context"
	"database/sql"
	"html"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epsent"
	"github.com/txn2/mcp-data-platform/internal/headless"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/pageframe"
)

// A tile and a PDF are drawn with no reader to fill a form in, and a form's
// page fetches its spec from its endpoint, which runs the form's script
// (#2431). So the renderers draw an embedded form as a card naming it and
// never load the page: drawing an asset runs no script and makes no request
// for the form. The card follows the reader's color scheme, which the
// renderer emulates for a dark tile.

// endpointName is an endpoint's name as a binding allows it.
var endpointName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// EmbeddedPage reports the endpoint u is the embedded form page of: a path
// of epform.PagePrefix and one endpoint name. On the rendered page's own
// origin that is the platform's form page whatever its query: a tile's
// document names it there, rewritten with no query. Elsewhere it must carry
// the embed marker the platform writes into a served asset, which is how a
// printed document names it, at the deployment's public address; the marker
// is the platform's alone, so another site's /forms/ page is left to load.
func EmbeddedPage(u *url.URL, own bool) (string, bool) {
	if u == nil || (!own && !u.Query().Has(epform.EmbedParam)) {
		return "", false
	}
	name, ok := strings.CutPrefix(u.Path, epform.PagePrefix)
	if !ok || !endpointName.MatchString(name) {
		return "", false
	}
	return name, true
}

// Cards draws the cards of a deployment's forms (#3534).
type Cards struct {
	// Title is the name a form last gave itself, "" for none; nil knows none,
	// and a card then says the end of the form's address.
	Title func(ctx context.Context, endpoint string) (string, error)
	// Address is the deployment's public address, "" for none, which a card
	// large enough for it says a form's address with.
	Address string
}

// For is the cards of the deployment at address, over its database.
func For(db *sql.DB, address string) Cards {
	c := Cards{Address: address}
	if db != nil {
		c.Title = epsent.New(db).Title
	}
	return c
}

// titleTimeout bounds the read of a form's name: a card is drawn without it
// rather than late.
const titleTimeout = 2 * time.Second

// Rendered is what a renderer draws in place of an embedded form page, for
// headless.Page.Substitute: the card when u is one, and false otherwise.
func (c Cards) Rendered(u *url.URL, own bool, _ http.Header) (headless.File, bool) {
	name, ok := EmbeddedPage(u, own)
	if !ok {
		return headless.File{}, false
	}
	return headless.File{ContentType: "text/html; charset=utf-8", Body: c.draw(name, c.title(name))}, true
}

func (c Cards) title(endpoint string) string {
	if c.Title == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), titleTimeout)
	defer cancel()
	title, err := c.Title(ctx, endpoint)
	if err != nil {
		slog.Warn("form card: the form's name could not be read", "error", logsan.SanitizeForLog(err.Error()))
	}
	return title
}

// draw is the page drawn in place of the form an endpoint serves.
func (c Cards) draw(endpoint, title string) []byte {
	title = html.EscapeString(cmp.Or(title, endpoint))
	open := "Open it to fill in the form"
	at := open
	if base := strings.TrimSuffix(c.Address, "/"); base != "" {
		if _, host, ok := strings.Cut(base, "://"); ok {
			base = host
		}
		at = "Fill it in at <b>" + html.EscapeString(base+epform.PagePrefix+endpoint) + "</b>"
	}
	return []byte(`<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Form</title><style>` + pageframe.ThemeCSS() + cardStyle + `</style></head>` +
		`<body><div class="card" role="img" aria-label="Form: ` + title + `">` +
		`<span class="kind">Form</span><b class="name">` + title + `</b><i></i><i class="short"></i>` +
		`<span class="small">` + open + `</span><span class="wide">` + at + `</span></div></body></html>`)
}

// cardStyle is the card's stylesheet, over the portal's colors. A frame too
// small for an address says only that there is a form.
const cardStyle = `html,body{margin:0;background:hsl(var(--card));color:hsl(var(--foreground));font:14px/1.4 var(--font-sans)}
.card{box-sizing:border-box;padding:14px 16px;border:1px solid hsl(var(--input));border-left:4px solid hsl(var(--primary));border-radius:4px;display:grid;gap:6px;overflow-wrap:anywhere}
.kind{color:hsl(var(--muted-foreground))}
.name{font-weight:600}
.card i{height:22px;border:1px solid hsl(var(--border));background:hsl(var(--selected));border-radius:3px}
.card i.short{width:60%}
.small,.wide{color:hsl(var(--soft-foreground))}
.small{display:none}
@media (max-width:320px){.card i,.wide{display:none}.small{display:inline}.name{display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden}}`
