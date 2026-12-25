// Package epformpage is the page the platform renders a form on (#2177,
// #2331): GET /forms/{endpoint}, a document of its own that fetches the spec
// the form's endpoint answers, renders its fields, answers the endpoint's bot
// check and posts the submission back, showing the field errors, the
// confirmation or following the redirect. An HTML or JSX asset embeds a form
// by declaring mcp:form:<endpoint>, which the asset is served with rewritten
// to this page's address, in a frame of its own inside the asset's; a site
// the platform does not host frames the same address, with the snippet the
// form's page in the portal offers.
//
// A site may frame the page only when the binding's allowed_origins list it
// (frame-ancestors). An asset frames it from inside a sandbox whose opaque
// origin no source expression names, so the asset's rewrite hands the page an
// embed marker (epform.EmbedParam), and a page opened with a valid one sends
// no frame-ancestors.
//
// The form's endpoint is called with no cookie. Who a signed-in person is
// reaches an authenticated form as a viewer token (epform.ViewerParam): the
// one an asset's rewrite wrote into the address, or, for a page opened
// directly, one the page signs from the browser's session. With neither, an
// authenticated form's page sends a browser opening it to sign in, and asks
// one that frames it to.
package epformpage

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/contentenc"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epbinding"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/endpoint/ephttp"
	"github.com/txn2/mcp-data-platform/internal/endpoint/eprun"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/pageframe"
	"github.com/txn2/mcp-data-platform/internal/portal/assetrefs"
)

// The routes.
const (
	// PathPrefix is the form pages' prefix; a form's page is
	// PathPrefix + its endpoint's name. It is epform.PagePrefix written out,
	// because the route gates read a pattern from this package's constants.
	PathPrefix = "/forms/"
	// ScriptPath serves the page's script. An endpoint name never starts
	// with "_", so it is never a form's page.
	ScriptPath = PathPrefix + "_/form.js"
	// solverPath is the bot check's browser script (internal/endpoint/ephttp).
	solverPath = "/botcheck/solver.js"
	// endpointsPrefix is where the form's endpoint answers.
	endpointsPrefix = "/endpoints/"
	// ThemeParam picks the page's theme ("light" or "dark") over the
	// viewer's preference; the page does not pass it to the form.
	ThemeParam = "form_theme"
	// HeightMessage is the type of the message the page posts its parent
	// with its height, which the embed snippet sizes its frame by.
	HeightMessage = "mcp-form:height"
	// fetchDest is the header a browser names what a request is for in.
	fetchDest = "Sec-Fetch-Dest"
)

// contentPolicy is what the page is held to: its own script and the bot
// check's, requests to the deployment's origin, and the two bot check
// providers' widgets. The origin is named as well as 'self' because a page
// framed inside an asset has the asset's opaque origin. ancestors are the
// origins that may frame the page; nil sends no frame-ancestors, which is
// what an asset's frame needs.
func contentPolicy(origin string, images, ancestors []string) string {
	policy := "default-src 'none'; script-src 'self' " + origin + " https://challenges.cloudflare.com https://js.hcaptcha.com https://*.hcaptcha.com; " +
		"style-src 'self' 'unsafe-inline' https://*.hcaptcha.com; connect-src 'self' " + origin + " https://*.hcaptcha.com; " +
		"frame-src https://challenges.cloudflare.com https://*.hcaptcha.com; img-src " + strings.Join(append([]string{"'self'", "data:"}, images...), " ") + "; base-uri 'none'; form-action 'none'"
	if ancestors == nil {
		return policy
	}
	return policy + "; frame-ancestors " + strings.Join(append([]string{"'self'"}, ancestors...), " ")
}

var (
	//go:embed page.html
	pageHTML string
	//go:embed form.css
	formCSS string
	//go:embed fields.js
	fieldsJS []byte
	//go:embed form.js
	formJS []byte
)

// page is the form in the frame every page outside the portal has.
var page = pageframe.NewWide(`{{define "formcss"}}` + pageframe.CardCSS() + formCSS + `{{end}}` + pageHTML)

// pageScript is what ScriptPath serves: the questions, then the form.
var pageScript = slices.Concat(fieldsJS, formJS)

// Resolver is the endpoint runner, which says what a name serves.
type Resolver interface {
	Resolve(ctx context.Context, name string) (*eprun.Target, error)
}

// Handler serves the form pages.
type Handler struct {
	Runner Resolver
	// BaseURL is the deployment's public address; empty takes the request's
	// origin (assetrefs.BaseURL).
	BaseURL string
	// ViewerKey signs and opens viewer tokens and, derived from it, embed
	// markers (epform.ViewerKey); nil honors no marker and signs no viewer.
	ViewerKey []byte
	// SiteOrigins are the sites an application holds, which may frame its
	// public forms (#2518); nil adds none.
	SiteOrigins func(ctx context.Context, applicationID string) []string
	// Session is the signed-in person the request's session or key names,
	// nil for none (endpointwire.Authenticator).
	Session func(r *http.Request) (*eprun.Caller, error)
	// SignIn is where a browser signs in and comes back to returnTo; nil
	// when the deployment has no browser sign-in.
	SignIn func(returnTo string) string
	// OtherAccount is SignIn asking which account to use, nil likewise.
	OtherAccount func(returnTo string) string
	// Previews reads who opened a form's preview (#2494); nil serves no
	// preview page.
	Previews PreviewOwners
	// From is who the pages are from; nil is a deployment without a name.
	From func() pageframe.Deployment
	// Title is the name a form last gave itself (epsent), for a page that shows
	// it without running the form's code; nil shows the end of its address.
	Title func(ctx context.Context, endpoint string) (string, error)
}

// Opened is who opened a preview, the one person its page renders for, and the
// automation it is of.
type Opened struct{ Email, Script string }

// PreviewOwners says who opened a preview, and ErrNoPreview for none or an
// expired one.
type PreviewOwners interface {
	Owner(ctx context.Context, id string) (Opened, error)
}

// logKeyError is the log attribute an error is recorded under.
const logKeyError = "error"

// ErrNoPreview is a preview that does not exist or has expired.
var ErrNoPreview = errors.New("no such preview")

// The preview routes (#2494): its page, and where its spec and submissions
// are answered (internal/endpoint/eppreview).
const (
	PreviewPrefix    = "/forms/_preview/"
	previewAPIPrefix = "/endpoints/_preview/"
	// PreviewMaxBody is the most bytes a preview's submission may have.
	PreviewMaxBody = epbinding.MaxMaxBodyBytes
	// automationsPath is where the portal lists automations, under its root.
	automationsPath = "automations"
)

// Mount registers the routes on mux.
func (h *Handler) Mount(mux *http.ServeMux) {
	mux.HandleFunc("GET "+ScriptPath, script)
	mux.HandleFunc("GET "+PathPrefix+"{name}", h.page)
	if h.Previews != nil {
		mux.HandleFunc("GET "+PreviewPrefix+"{id}", h.preview)
	}
}

// config is what the page is handed: the endpoint, where it answers, and
// what each request to it has to carry.
type config struct {
	Endpoint       string   `json:"endpoint"`
	URL            string   `json:"url"`
	BotCheck       bool     `json:"bot_check"`
	CheckedMethods []string `json:"checked_methods"`
	ViewerParam    string   `json:"viewer_param"`
	ViewerHeader   string   `json:"viewer_header"`
	ThemeParam     string   `json:"theme_param"`
	EmbedParam     string   `json:"embed_param"`
	HeightMessage  string   `json:"height_message"`
	// Viewer is the viewer token the page signed from the browser's
	// session, sent in place of one in the address.
	Viewer string `json:"viewer,omitempty"`
	// SignIn is where the page asks the person to sign in, set when an
	// authenticated form has no one to submit as.
	SignIn string `json:"sign_in,omitempty"`
	// Refused is why the signed-in person cannot fill in the form: refusedAccount
	// or refusedNotYours. OtherAccount is where they sign in as somebody else.
	Refused      string `json:"refused,omitempty"`
	OtherAccount string `json:"other_account,omitempty"`
	// Account is the address the browser is signed in as, and Person what tells
	// one person's kept answers from another's on the same browser.
	Account string `json:"account,omitempty"`
	Person  string `json:"person,omitempty"`
	// Site is the deployment's name, and Title the form's, "" for none.
	Site  string `json:"site"`
	Title string `json:"title,omitempty"`
	// MaxBody is the most bytes a submission may have, files included.
	MaxBody int `json:"max_body"`
	// SendHeader is the header a sending is named in (epform.SendHeader).
	SendHeader string `json:"send_header"`
	// Preview marks a form's preview (#2494): the page says submissions are
	// not stored, shows where a bot check would be, and shows a redirect
	// rather than following it. Automation is the page of what it previews.
	Preview    bool   `json:"preview,omitempty"`
	Automation string `json:"automation,omitempty"`
}

// The reasons of config.Refused.
const (
	refusedAccount  = "account"
	refusedNotYours = "not_yours"
)

// configure is what every form's page is handed.
func (h *Handler) configure(endpoint, answersAt string, maxBody int) config {
	return config{
		Endpoint: endpoint, URL: answersAt, CheckedMethods: []string{}, ViewerParam: epform.ViewerParam, ViewerHeader: epform.ViewerHeader,
		SendHeader: epform.SendHeader, ThemeParam: ThemeParam, EmbedParam: epform.EmbedParam, HeightMessage: HeightMessage,
		Site: h.from().Name(), MaxBody: maxBody,
	}
}

// page answers a form's page, or 404 for a name that serves no enabled form.
func (h *Handler) page(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	t, err := h.Runner.Resolve(r.Context(), name)
	switch {
	case errors.Is(err, epbinding.ErrNotFound) || errors.Is(err, eprun.ErrNoEnvironment) || (err == nil && (!t.Binding.Enabled || (!t.Form && t.PublicVersion() == 0))):
		h.noForm(w, r)
		return
	case err != nil:
		h.broken(w, r, "The form could not be read.", err)
		return
	}
	b := t.Binding
	cfg := h.configure(b.Name, endpointsPrefix+b.Name, b.MaxBodyBytes)
	cfg.BotCheck = b.AuthMode == epbinding.AuthBotCheck
	if b.CheckedMethods != nil {
		cfg.CheckedMethods = b.CheckedMethods
	}
	if b.AuthMode == epbinding.AuthAuthenticated && !h.identify(w, r, &cfg) {
		return
	}
	if t.ServesPublicly() && r.URL.Query().Get(epform.ViewerParam) == "" {
		// A signed-in person filling a public form is served the version the
		// script runs, a caller with no session the approved one (#2494).
		h.viewAs(r, &cfg)
	}
	var buf bytes.Buffer
	if err := h.draw(&buf, r, cfg); err != nil {
		h.broken(w, r, "The form could not be shown.", err)
		return
	}
	h.head(w, r, h.ancestors(r, t))
	// A page carrying a viewer token is never sent compressed (#2655).
	// #nosec G705 -- the page's own template, executed with html/template, compressed or not
	_, _ = w.Write(contentenc.Respond(r, w.Header(), http.StatusOK, buf.Bytes(), cfg.Viewer != ""))
}

// preview answers a form's preview page (#2494), for the person who opened
// it only: anyone else, an administrator included, opens a preview of their
// own. Its form_spec and form_submit are answered at previewAPIPrefix+id.
func (h *Handler) preview(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	opened, err := h.Previews.Owner(r.Context(), id)
	switch {
	case errors.Is(err, ErrNoPreview):
		h.noPreview(w, r)
		return
	case err != nil:
		h.broken(w, r, "The preview could not be read.", err)
		return
	}
	cfg := h.configure(eprun.PreviewPrefix+id, previewAPIPrefix+id, PreviewMaxBody)
	cfg.Preview, cfg.Automation = true, h.from().Portal+automationsPath+"/"+url.PathEscape(opened.Script)
	if !h.previewViewer(w, r, opened.Email, &cfg) {
		return
	}
	var buf bytes.Buffer
	if err := h.draw(&buf, r, cfg); err != nil {
		h.broken(w, r, "The preview could not be shown.", err)
		return
	}
	h.head(w, r, []string{})
	if cfg.Refused != "" {
		w.WriteHeader(http.StatusForbidden)
	}
	// #nosec G705 -- the page's own template, executed with html/template
	_, _ = w.Write(buf.Bytes())
}

// draw writes the page that shows a form. In a frame it has no header and no
// footer: the site around it has its own.
func (h *Handler) draw(buf *bytes.Buffer, r *http.Request, cfg config) error {
	d := h.from()
	title := cfg.Endpoint
	if cfg.Title != "" {
		title = cfg.Title
	}
	if cfg.Preview {
		title = "Preview"
	}
	out := pageframe.Page{Title: title + " - " + d.Name(), Brand: d.Brand, Body: map[string]any{"Config": cfg, "Solver": solverPath, "Script": ScriptPath}}
	if framed(r) {
		out.Brand = pageframe.Brand{}
	}
	if err := page.Execute(buf, out); err != nil {
		return fmt.Errorf("writing the page: %w", err)
	}
	return nil
}

// head sets the headers of a page that shows a form, framed by ancestors.
func (h *Handler) head(w http.ResponseWriter, r *http.Request, ancestors []string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", contentPolicy(assetrefs.BaseURL(r, h.BaseURL), h.from().Images, ancestors))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
}

// previewViewer signs the preview's viewer for the person who opened it, or
// sets the refusal anyone else is shown. A browser with no session is sent to
// sign in, and it reports false.
func (h *Handler) previewViewer(w http.ResponseWriter, r *http.Request, owner string, cfg *config) bool {
	c, err := h.sessionCaller(r)
	switch {
	case err == nil && c == nil && h.SignIn != nil:
		// The target is always the platform's own sign-in path; only the
		// escaped return_to comes from the request.
		// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
		http.Redirect(w, r, h.SignIn(r.URL.RequestURI()), http.StatusSeeOther)
		return false
	case err != nil || c == nil || c.Email != owner:
		cfg.Refused = refusedNotYours
		return true
	}
	v := epform.Viewer{UserID: c.UserID, Email: c.Email, AuthType: c.AuthType, Persona: c.Persona, Admin: c.Admin}
	tok, err := epform.SignViewer(h.ViewerKey, cfg.Endpoint, v, time.Now())
	if err != nil {
		h.broken(w, r, "The preview could not be shown.", err)
		return false
	}
	cfg.Viewer = tok
	return true
}

// sessionCaller is who the request's session names, nil for none.
func (h *Handler) sessionCaller(r *http.Request) (*eprun.Caller, error) {
	if h.Session == nil || len(h.ViewerKey) == 0 {
		return nil, errors.New("no session reader")
	}
	return h.Session(r)
}

// ancestors are the origins that may frame the page for r: none for a page
// opened with a valid embed marker (an asset's frame, from an opaque origin),
// otherwise the binding's allowed_origins.
func (h *Handler) ancestors(r *http.Request, t *eprun.Target) []string {
	b := t.Binding
	if epform.OpenEmbed(epform.EmbedKey(h.ViewerKey), b.Name, r.URL.Query().Get(epform.EmbedParam), time.Now()) {
		return nil
	}
	out := slices.Clone(b.AllowedOrigins)
	if out == nil {
		out = []string{}
	}
	// A public form frames on the sites its application holds (#2518).
	if h.SiteOrigins != nil && b.AuthMode != epbinding.AuthAuthenticated {
		out = append(out, h.SiteOrigins(r.Context(), t.ApplicationID())...)
	}
	return out
}

// identify finds who an authenticated form's page submits as: the viewer
// token in its address, or one signed from the request's session. With neither
// the page asks the person to sign in, and a program is sent to the sign-in as
// it always was, for which it reports false. A session the platform refuses is
// never sent to sign in again, which would sign it in at once and refuse it
// again: the page says it cannot be filled in, and offers another account.
func (h *Handler) identify(w http.ResponseWriter, r *http.Request, cfg *config) bool {
	if r.URL.Query().Get(epform.ViewerParam) != "" {
		return true
	}
	switch refused := h.viewAs(r, cfg); {
	case refused:
		cfg.Refused = refusedAccount
		return true
	case cfg.Viewer != "" || h.SignIn == nil:
		return true
	}
	signIn := h.SignIn(r.URL.RequestURI())
	if framed(r) || pageframe.WantsPage(r) {
		cfg.SignIn, cfg.Title = signIn, h.title(r, cfg.Endpoint)
		return true
	}
	// The target is always the platform's own sign-in path; only the escaped
	// return_to comes from the request, and the sign-in keeps a site-relative
	// path of it and nothing else (browsersession.sanitizeReturnTo).
	// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
	http.Redirect(w, r, signIn, http.StatusSeeOther)
	return false
}

// framed reports whether a frame of another page asked.
func framed(r *http.Request) bool { return r.Header.Get(fetchDest) == "iframe" }

// title is the name the form at endpoint last gave itself, "" when it is not
// known.
func (h *Handler) title(r *http.Request, endpoint string) string {
	if h.Title == nil {
		return ""
	}
	title, err := h.Title(r.Context(), endpoint)
	if err != nil {
		slog.WarnContext(r.Context(), "form page: the form's name could not be read", logKeyError, logsan.SanitizeForLog(err.Error()))
	}
	return title
}

// viewAs signs the viewer token for the person the request's session names into
// cfg, with their address, and reports whether the platform refused the session
// (an external persona reaches no endpoint). It signs none for no session, or
// where the deployment cannot.
func (h *Handler) viewAs(r *http.Request, cfg *config) (refused bool) {
	if h.Session == nil || len(h.ViewerKey) == 0 {
		return false
	}
	c, err := h.Session(r)
	if err != nil {
		if who, ok := errors.AsType[ephttp.PersonRefusedError](err); ok {
			cfg.Account = who.Email
		}
		if h.OtherAccount != nil {
			cfg.OtherAccount = h.OtherAccount(r.URL.RequestURI())
		}
		return true
	}
	if c == nil {
		return false
	}
	v := epform.Viewer{UserID: c.UserID, Email: c.Email, AuthType: c.AuthType, Persona: c.Persona, Admin: c.Admin}
	tok, err := epform.SignViewer(h.ViewerKey, cfg.Endpoint, v, time.Now())
	if err != nil {
		return false
	}
	sum := sha256.Sum256([]byte(c.UserID + "\x00" + c.Email))
	cfg.Viewer, cfg.Account, cfg.Person = tok, c.Email, hex.EncodeToString(sum[:personBytes])
	if h.OtherAccount != nil {
		cfg.OtherAccount = h.OtherAccount(r.URL.RequestURI())
	}
	return false
}

// personBytes is how much of a person's hash tells their kept answers apart.
const personBytes = 8

// script serves the page's script.
func script(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=300")
	_, _ = w.Write(pageScript)
}
