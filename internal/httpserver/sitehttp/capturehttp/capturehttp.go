// Package capturehttp serves the portal's capture of a page of a site
// environment (#2949), and the application account the caller's captures of
// it are drawn as (#3006).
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
	Account(ctx context.Context, actor sitesvc.Actor, site, env string) (*sitecapture.Account, error)
	RemoveAccount(ctx context.Context, actor sitesvc.Actor, site, env string) error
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
	Path string `json:"path" example:"/blog/launch/"`
	// Size is phone, tablet or desktop, and Sizes, in its place, is several.
	Size     string   `json:"size" example:"phone"`
	Sizes    []string `json:"sizes,omitempty"`
	FullPage bool     `json:"full_page"`
	// AllowWrites runs the page's writes to its own application endpoints
	// as the caller (#3113), and those to an endpoint at the platform's
	// address as a visitor's (#3186), on the site's default environment only.
	AllowWrites bool `json:"allow_writes,omitempty"`
	// Look is the color scheme, the clip, the picture's width and format,
	// and the steps taken on the page first (#3029).
	sitecapture.Look
}

// Captured is a captured page and its picture.
type Captured struct {
	*sitecapture.Result
	// Image is the picture as a data: URL, the first of several.
	Image string `json:"image"`
	// Pictures is each picture of a capture that returns several.
	Pictures []Picture `json:"pictures,omitempty"`
}

// Picture is one picture of a capture that returns several.
type Picture struct {
	sitecapture.Picture
	// Image is the picture as a data: URL.
	Image string `json:"image"`
}

func dataURL(contentType string, image []byte) string {
	return "data:" + contentType + ";base64," + base64.StdEncoding.EncodeToString(image)
}

// capturedOf is got with its pictures written out.
func capturedOf(got *sitecapture.Result) Captured {
	out := Captured{Result: got, Image: dataURL(got.ContentType, got.Image)}
	for _, p := range got.Pictures {
		out.Pictures = append(out.Pictures, Picture{Picture: p, Image: dataURL(p.ContentType, p.Image)})
	}
	return out
}

// Register mounts the routes.
func Register(mux *http.ServeMux, d Deps) {
	const environment = "/api/v1/portal/sites/{site}/environments/{name}"
	mux.HandleFunc("POST "+environment+"/capture", d.capture)
	mux.HandleFunc("GET "+environment+"/capture-account", d.account)
	mux.HandleFunc("DELETE "+environment+"/capture-account", d.removeAccount)
}

// account handles GET /api/v1/portal/sites/{site}/environments/{name}/capture-account.
//
// @Summary      The application account the caller's captures are drawn as
// @Description  For an environment that signs people in through its application (access: application): whether the caller confirmed which account there is theirs, which one, whether it is signed in now, and the address where they sign in and confirm it. Captures need a confirmed account that is signed in. It is the caller's own: another person's is never shown. needed is false for any other environment.
// @Tags         Sites
// @Produce      json
// @Param        site  path      string  true  "Site name or id"
// @Param        name  path      string  true  "Environment"
// @Success      200   {object}  sitecapture.Account
// @Failure      401   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/environments/{name}/capture-account [get]
func (d Deps) account(w http.ResponseWriter, r *http.Request) {
	actor, r, ok := d.Who(w, r)
	if !ok {
		return
	}
	got, err := d.Capturer.Account(r.Context(), actor, r.PathValue("site"), r.PathValue("name"))
	if err != nil {
		d.Fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = wirejson.Encode(w, got)
}

// removeAccount handles DELETE /api/v1/portal/sites/{site}/environments/{name}/capture-account.
//
// @Summary      Forget the application account the caller confirmed
// @Description  Removes the caller's own confirmation; their captures of the environment are refused until they confirm an account again. The account's sign-in on the environment is left as it is.
// @Tags         Sites
// @Param        site  path      string  true  "Site name or id"
// @Param        name  path      string  true  "Environment"
// @Success      204
// @Failure      401   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/environments/{name}/capture-account [delete]
func (d Deps) removeAccount(w http.ResponseWriter, r *http.Request) {
	actor, r, ok := d.Who(w, r)
	if !ok {
		return
	}
	if err := d.Capturer.RemoveAccount(r.Context(), actor, r.PathValue("site"), r.PathValue("name")); err != nil {
		d.Fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// capture handles POST /api/v1/portal/sites/{site}/environments/{name}/capture.
//
// @Summary      Capture a page of a site environment
// @Description  Draws a page as the caller sees it and returns its picture, with the files that did not load and whether the page is wider than the screen. size is phone (390 px), tablet (820 px) or desktop (1280 px, the default); sizes, in its place, draws the page once at each size listed; width (320 to 2560) and height (480 to 2000, default 800), in place of both, draw it at a screen of that many CSS pixels. full_page captures the whole page: one longer than 5000 px comes as several pictures in pictures, at most 20 in all, each with the y it starts at, and it is refused with clip or clip_selector. An environment that signs people in through its application is drawn as the account the caller confirmed there (capture-account), while it is signed in, and is refused otherwise with the address to sign in at. color_scheme draws it light or dark; clip_selector or clip crops the picture to an element or a region; output_width, format (png, jpeg, webp) and quality set the picture; steps (at most 10 of fill, click and wait_for) are taken on the page before the picture, and a fill's text is never stored or logged. A step or clip_selector that matches nothing is refused naming it. keep_scroll draws the screen where the steps leave the page, and scroll_y is always where they left it. loaded lists every file the page loaded with its status and the file each image chose, query values and reference tokens left out. accessibility runs the accessibility rules on the page as drawn and lists what they find, at most 100 problems with totals by impact. The page is loaded at the environment's own address, which drawn_at gives (empty for an environment with no address); a page still busy after 45 seconds is drawn as it stood, with settled false. The page's application endpoints run with every write refused unless allow_writes is set on the site's default environment, dev: then its writes to its own application's endpoints run as the caller, those to /endpoints/<name> at the platform's address run as a visitor's where the endpoint's allowed_origins lists the environment's address, and writes lists each with its method, endpoint and status; a form submitted this way stores a real submission. A form's page or an endpoint read at the platform's own address is loaded the same way, as no one; every other platform route is listed in failed with the reason it was not loaded. A caller may capture 10 pages a minute.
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
		Site: r.PathValue("site"), Environment: r.PathValue("name"), Path: in.Path, Size: in.Size, Sizes: in.Sizes, FullPage: in.FullPage, Look: in.Look,
		AllowWrites: in.AllowWrites,
	})
	if err != nil {
		d.Fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = wirejson.Encode(w, capturedOf(got))
}
