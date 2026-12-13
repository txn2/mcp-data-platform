// Package capturehttp serves the portal's capture of a page of a site
// environment (#2949).
package capturehttp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/site/sitecapture"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
)

// maxBody bounds a request body: ten steps, each with a fill's text.
const maxBody = 128 << 10

// Capturer captures a page: sitecapture.Service.
type Capturer interface {
	Capture(ctx context.Context, actor sitesvc.Actor, req sitecapture.Request) (*sitecapture.Result, error)
}

// Deps is what the route reads.
type Deps struct {
	Capturer Capturer
	// Who is the caller, and the request carrying their identity; on a
	// refusal it has answered the request itself.
	Who func(w http.ResponseWriter, r *http.Request) (sitesvc.Actor, *http.Request, bool)
	// Fail answers an error from the site service.
	Fail func(w http.ResponseWriter, r *http.Request, err error)
}

// Body is the page to capture.
type Body struct {
	Path     string `json:"path" example:"/blog/launch/"`
	Size     string `json:"size" example:"phone"`
	FullPage bool   `json:"full_page"`
	// Look is the color scheme, the clip, the picture's width and format,
	// and the steps taken on the page first (#3029).
	sitecapture.Look
}

// Captured is a captured page and its picture.
type Captured struct {
	*sitecapture.Result
	// Image is the picture as a data: URL.
	Image string `json:"image"`
}

// Register mounts the route.
func Register(mux *http.ServeMux, d Deps) {
	mux.HandleFunc("POST /api/v1/portal/sites/{site}/environments/{name}/capture", d.capture)
}

// capture handles POST /api/v1/portal/sites/{site}/environments/{name}/capture.
//
// @Summary      Capture a page of a site environment
// @Description  Draws a page as the caller sees it and returns its picture, with the files that did not load and whether the page is wider than the screen. size is phone (390 px) or desktop (1280 px, the default); full_page captures the page down to 5000 px. color_scheme draws it light or dark; clip_selector or clip crops the picture to an element or a region; output_width, format (png, jpeg, webp) and quality set the picture; steps (at most 10 of fill, click and wait_for) are taken on the page before the picture, and a fill's text is never stored or logged. A step or clip_selector that matches nothing is refused naming it. The page's application endpoints run with every write refused. A caller may capture 10 pages a minute.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site  path      string  true  "Site name or id"
// @Param        name  path      string  true  "Environment"
// @Param        body  body      Body    true  "The page"
// @Success      200   {object}  Captured
// @Failure      400   {object}  httpjson.ProblemDetail
// @Failure      401   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Failure      422   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/environments/{name}/capture [post]
func (d Deps) capture(w http.ResponseWriter, r *http.Request) {
	actor, r, ok := d.Who(w, r)
	if !ok {
		return
	}
	var in Body
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&in); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "the request body is not valid JSON")
		return
	}
	got, err := d.Capturer.Capture(r.Context(), actor, sitecapture.Request{
		Site: r.PathValue("site"), Environment: r.PathValue("name"), Path: in.Path, Size: in.Size, FullPage: in.FullPage, Look: in.Look,
	})
	if err != nil {
		d.Fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = wirejson.Encode(w, Captured{Result: got, Image: "data:" + got.ContentType + ";base64," + base64.StdEncoding.EncodeToString(got.Image)})
}
