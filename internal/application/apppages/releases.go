package apppages

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/apphttp"
	"github.com/txn2/mcp-data-platform/internal/application/applists"
	"github.com/txn2/mcp-data-platform/internal/application/apppreview"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/listquery"
)

// releasePage is one page of an application's releases.
type releasePage struct {
	Items []applists.Release `json:"items"`
	listquery.Counts
}

// releases answers the history of an application.
//
// @Summary      List the releases of an application
// @Description  Every release, newest first, a page at a time: who made it and when, its note, what it changed, whether an assistant prepared it (by_agent) and how the person allowed it (decided_by), and the environments that run it now. q looks through the number, the note and the person; f.action (release, rollback, import, pin), f.by (an address), f.environment, f.assistant (yes, no) and f.released (1h, 24h, 7d, 30d or days); sort number. Readable by everyone signed in.
// @Param        app       path   string   true   "Application name or id"
// @Param        q         query  string   false  "Words to look for"
// @Param        sort      query  string   false  "number, or -number"
// @Param        page      query  integer  false  "Page, from 1"
// @Param        per_page  query  integer  false  "At most 200"
// @Success      200  {object}  releasePage
// @Tags         Applications
// @Produce      json
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/releases/list [get]
func (p *pages) releases(w http.ResponseWriter, r *http.Request) {
	a, _, ok := p.opened(w, r)
	if !ok {
		return
	}
	req, ok := asked(w, r, applists.ReleaseFields())
	if !ok {
		return
	}
	items, counts, err := applists.Releases(r.Context(), p.DB, a.ID, req)
	apphttp.Answer(w, releasePage{Items: items, Counts: counts}, err)
}

// next answers what the next release would do.
//
// @Summary      What the next release of an application would do
// @Description  The number the next release gets, where it lands, the release that runs there now, the migrations it applies, the automations, pages and sites it moves with their versions, and the sites that can be moved beside it (sites_to_choose, each with the release it serves and the one it would move to). total is how many things change. The names of migrations are told to the owner and to administrators. What would refuse the release is in findings and problems of GET /portal/applications/{app}. Readable by everyone signed in.
// @Param        app  path  string  true  "Application name or id"
// @Success      200  {object}  apppreview.Next
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      503  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/next-release [get]
func (p *pages) next(w http.ResponseWriter, r *http.Request) {
	a, actor, ok := p.opened(w, r)
	if !ok {
		return
	}
	st, err := p.Service.StatusOf(r.Context(), a.ID)
	if err != nil {
		apphttp.Answer(w, nil, err)
		return
	}
	n, err := p.previews().NextRelease(r.Context(), a, st.Pending, choices(st.SiteParts), a.MayEdit(actor))
	answer(w, n, err)
}

// choices are the linked sites a release can move beside it.
func choices(sites []appsvc.SitePartView) []apppreview.Change {
	out := []apppreview.Change{}
	for _, s := range sites {
		if s.Mode == application.ModeLinked && s.Step > 0 && s.Step != s.Serves {
			out = append(out, apppreview.Change{Kind: application.KindSite, ID: s.PartID, From: s.Serves, To: s.Step})
		}
	}
	return out
}
