// Package exporthttp serves the portal's Download release (#3093): a zip of a
// site's release filed in the caller's own library.
package exporthttp

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/teamhttp"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetool"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
)

// maxBody bounds a request body: a folder and a name.
const maxBody = 16 << 10

// Exporter files a release's zip: sitetool.Exports.
type Exporter interface {
	Export(ctx context.Context, actor sitesvc.Actor, req sitetool.ExportRequest) (*sitetool.Exported, error)
}

// Of is e as an Exporter, nil where the deployment has none.
func Of(e *sitetool.Exports) Exporter {
	if e == nil {
		return nil
	}
	return e
}

// Deps is what the route reads.
type Deps struct {
	// Exports is the deployment's exporter, nil where it has no resource
	// library; read on each request.
	Exports func() Exporter
	// Who is the caller, audited as the manage_site call each export stands
	// for; on a refusal it has answered the request itself.
	Who func(w http.ResponseWriter, r *http.Request) (teamhttp.Caller, *http.Request, bool)
	// Fail answers an error from the site service.
	Fail func(w http.ResponseWriter, r *http.Request, err error)
}

// Body is a Download release: the pages as served (rendered, the default) or
// the source files, and where in the caller's library to file the zip; an
// empty path or filename takes the default, exports/sites/<site>/<site>-<n>.zip.
type Body struct {
	Rendered *bool  `json:"rendered,omitempty"`
	Path     string `json:"path,omitempty" example:"exports/sites/acme-docs"`
	Filename string `json:"filename,omitempty" example:"acme-docs-298.zip"`
}

// Register mounts the route.
func Register(mux *http.ServeMux, d Deps) {
	mux.HandleFunc("POST /api/v1/portal/sites/{site}/releases/{number}/export", d.export)
}

// export handles POST /api/v1/portal/sites/{site}/releases/{number}/export.
//
// @Summary      Download a release
// @Description  Files a zip of the release in the caller's own library and answers where (#3093): the pages it serves, or its source files, which publish again as the same release. Only someone who can edit the site exports it, and the zip never replaces a file: a name already taken is refused. Pages made from content folders are not part of a release; the answer names them. The portal then downloads the zip from the resource.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site    path      string  true  "Site name or id"
// @Param        number  path      int     true  "Release number"
// @Param        body    body      Body    true  "What to export and where"
// @Success      200     {object}  sitetool.Exported
// @Failure      400     {object}  httpjson.ProblemDetail
// @Failure      403     {object}  httpjson.ProblemDetail
// @Failure      404     {object}  httpjson.ProblemDetail
// @Failure      422     {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/releases/{number}/export [post]
func (d Deps) export(w http.ResponseWriter, r *http.Request) {
	c, r, ok := d.Who(w, r)
	if !ok {
		return
	}
	number, err := strconv.Atoi(r.PathValue("number"))
	if err != nil || number <= 0 {
		httpjson.WriteError(w, http.StatusBadRequest, "number: a release number")
		return
	}
	var in Body
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&in); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "the request body is not valid JSON")
		return
	}
	exports := d.Exports()
	if exports == nil {
		d.Fail(w, r, &sitesvc.RefusedError{Msg: "this deployment has no resource library to file a release's zip in"})
		return
	}
	name := r.PathValue("site")
	rendered := in.Rendered == nil || *in.Rendered
	out, err := exports.Export(r.Context(), c.Actor, sitetool.ExportRequest{
		Site: name, Release: number, Rendered: rendered, Path: in.Path, Filename: in.Filename,
	})
	c.Record(r.Context(), sitetool.CmdExport, map[string]any{"site": name, "release": number, "rendered": rendered}, err)
	if err != nil {
		d.Fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = wirejson.Encode(w, out)
}
