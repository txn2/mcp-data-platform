package apppages

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/apphttp"
	"github.com/txn2/mcp-data-platform/internal/application/partchoice"
	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/listquery"
)

// candidatePage is one page of what can be added to an application.
type candidatePage struct {
	Items []partchoice.Candidate `json:"items"`
	listquery.Counts
}

// candidates answers what the caller may add to an application.
//
// @Summary      List what can be added to an application
// @Description  The automations and site environments the caller owns (every one for an administrator) and, for an administrator, the webhook sources, a page at a time. What this application has already is left out; application names the one another belongs to, which keeps it from being added, and missing_environment the environment a site calls and this application does not have. q looks through the name, the description and the owner; f.kind (script, site, source) and f.free (yes, no); sort name or updated. For the owner of the application and administrators.
// @Param        app       path   string   true   "Application name or id"
// @Param        q         query  string   false  "Words to look for"
// @Param        sort      query  string   false  "name or updated; a leading minus turns it round"
// @Param        page      query  integer  false  "Page, from 1"
// @Param        per_page  query  integer  false  "At most 200"
// @Success      200  {object}  candidatePage
// @Tags         Applications
// @Produce      json
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/candidates/list [get]
func (p *pages) candidates(w http.ResponseWriter, r *http.Request) {
	a, actor, ok := p.opened(w, r)
	if !ok {
		return
	}
	if !a.MayEdit(actor) {
		apphttp.Answer(w, nil, application.ErrNotAllowed)
		return
	}
	req, ok := asked(w, r, partchoice.CandidateFields())
	if !ok {
		return
	}
	items, counts, err := partchoice.Candidates(r.Context(), p.DB, a, actor, req)
	apphttp.Answer(w, candidatePage{Items: items, Counts: counts}, err)
}

var errPartID = errors.New("a part is written as its kind and its id, such as script:5b0c... or site:store-web/prod")

// partOf is the kind and the id of a part in a request for several.
func partOf(text string) (kind, id string, err error) {
	kind, id, ok := strings.Cut(text, ":")
	kinds := []string{application.KindScript, application.KindSource, application.KindSite, application.KindAsset, application.KindSchema}
	if !ok || id == "" || !slices.Contains(kinds, kind) {
		return "", "", errPartID
	}
	return kind, id, nil
}

func partsOf(app string) string { return apphttp.Prefix + "/" + url.PathEscape(app) + "/parts" }

func addCall(app, text string, args json.RawMessage) (bulkroute.Call, error) {
	kind, id, err := partOf(text)
	if err != nil {
		return bulkroute.Call{}, err
	}
	var in struct {
		ReleaseMode string `json:"release_mode"`
	}
	if len(args) > 0 && json.Unmarshal(args, &in) != nil {
		return bulkroute.Call{}, errors.New("args holds release_mode, coupled or linked")
	}
	body := map[string]string{"kind": kind, "id": id}
	if kind == application.KindSite && in.ReleaseMode != "" {
		body["release_mode"] = in.ReleaseMode
	}
	return bulkroute.Call{Method: http.MethodPost, Path: partsOf(app), Body: body, Lane: app}, nil
}

// removeCall takes one part out. The parts of an application are changed one
// at a time (#3584), so every call names it as its lane.
func removeCall(app, text string) (bulkroute.Call, error) {
	kind, id, err := partOf(text)
	if err != nil {
		return bulkroute.Call{}, err
	}
	return bulkroute.Call{Method: http.MethodDelete, Path: partsOf(app) + "/" + url.PathEscape(kind) + "/" + url.PathEscape(id), Lane: app}, nil
}
