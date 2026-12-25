// Package apiknowledgeapi is the admin REST surface for an API catalog's
// vendor knowledge (#2880): where the vendor's archive is and how it is kept
// current, checking it now, the update waiting for review, each page and
// automation the last import made, and hiding or restoring a page. Every
// change is audited with the administrator who made it. The knowledge URL is
// written here and never read back whole: it is shown with each query value
// masked.
package apiknowledgeapi //nolint:revive // max-public-structs: the exported types are the request and answer bodies of one admin surface (a catalog's knowledge view, its connections, pages and automations, and the settings it is saved with), not a heap of unrelated types.

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/apiknowledge"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	apicatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
)

// The routes.
const (
	prefix      = "/api/v1/admin/api-catalogs/{id}/knowledge"
	checkPath   = prefix + "/check"
	acceptPath  = prefix + "/accept"
	discardPath = prefix + "/discard"
	hidePath    = prefix + "/pages/{slug}/hide"
	restorePath = prefix + "/pages/{slug}/restore"
)

// The tool names an action is audited under.
const (
	toolSettings = "api_knowledge_settings"
	toolRemove   = "api_knowledge_remove"
	toolCheck    = "api_knowledge_check"
	toolAccept   = "api_knowledge_accept"
	toolDiscard  = "api_knowledge_discard"
	toolHide     = "api_knowledge_hide"
	toolRestore  = "api_knowledge_restore"
)

const (
	maxBody       = 16 << 10
	maxURL        = 2048
	historyLimit  = 50
	checkTimeout  = 5 * time.Minute
	minInterval   = 3600
	maxInterval   = 90 * 24 * 3600
	defaultPeriod = 24 * 3600
	paramChange   = "change"
)

// Knowledge is the knowledge tables (*apiknowledge.Store).
type Knowledge interface {
	Get(ctx context.Context, catalog string) (*apiknowledge.Source, error)
	Put(ctx context.Context, catalog string, set apiknowledge.Settings, by string) error
	Delete(ctx context.Context, catalog string) (bool, error)
	Items(ctx context.Context, catalog string) ([]apiknowledge.Item, error)
	History(ctx context.Context, catalog string, limit int) ([]apiknowledge.Change, error)
	Pending(ctx context.Context, catalog string) (*apiknowledge.Change, error)
	CurrentAutomations(ctx context.Context, catalogs []string) ([]apiknowledge.VendorAutomation, error)
	Loaders(ctx context.Context, catalog, name string) (map[int]int, error)
}

// Service checks and settles updates (*apiknowledge.Service).
type Service interface {
	Check(ctx context.Context, catalog, trigger, by string) (apiknowledge.Result, error)
	Accept(ctx context.Context, catalog, change, by string) (apiknowledge.Result, error)
	Discard(ctx context.Context, catalog, change, by string) error
}

// Pages hides, restores and lists a catalog's vendor pages.
type Pages interface {
	VendorPages(ctx context.Context, catalog string) ([]knowledgepage.VendorPageState, error)
	HideVendorPage(ctx context.Context, catalog, slug string) (bool, error)
	RestoreVendorPage(ctx context.Context, catalog, slug string) (bool, error)
}

// Connection is one connection reading a catalog.
type Connection struct {
	Name    string `json:"name"`
	Trusted bool   `json:"trusted"`
}

// Config is what the routes read and write.
type Config struct {
	Knowledge Knowledge
	Service   Service
	Pages     Pages
	// CatalogExists reports whether a catalog exists.
	CatalogExists func(ctx context.Context, id string) bool
	// Connections is each catalog's connections as this replica serves them.
	Connections func(ctx context.Context) map[string][]Connection
	Author      func(*http.Request) string
	Audit       middleware.AuditLogger
	Now         func() time.Time
	// Mutable false registers the read alone.
	Mutable bool
}

type handler struct{ cfg Config }

// Register mounts the routes behind wrap, the admin API's authentication.
func Register(mux *http.ServeMux, wrap func(http.Handler) http.Handler, cfg Config) {
	if cfg.Knowledge == nil || cfg.Service == nil || cfg.Pages == nil {
		return
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	h := &handler{cfg: cfg}
	route := func(pattern string, fn http.HandlerFunc) { mux.Handle(pattern, wrap(fn)) }
	route("GET "+prefix, h.get)
	if !cfg.Mutable {
		return
	}
	route("PUT "+prefix, h.put)
	route("DELETE "+prefix, h.remove)
	route("POST "+checkPath, h.check)
	route("POST "+acceptPath, h.accept)
	route("POST "+discardPath, h.discard)
	route("POST "+hidePath, h.hide)
	route("POST "+restorePath, h.restore)
}

// View is a catalog's knowledge as an administrator sees it.
type View struct {
	Catalog    string `json:"catalog" example:"vectorline"`
	Configured bool   `json:"configured"`
	// URL is the knowledge URL with each query value masked.
	URL           string     `json:"url" example:"https://kb.vectorline.example/platform.tar.gz?key=••••••"`
	Hold          bool       `json:"hold"`
	Interval      int        `json:"refresh_interval_seconds" example:"86400"`
	Vendor        string     `json:"vendor" example:"Vectorline"`
	Entry         string     `json:"entry" example:"overview"`
	NextCheckAt   *time.Time `json:"next_check_at,omitempty"`
	LastCheckedAt *time.Time `json:"last_checked_at,omitempty"`
	LastResult    string     `json:"last_result" example:"applied"`
	LastError     string     `json:"last_error,omitempty"`
	LastAppliedAt *time.Time `json:"last_applied_at,omitempty"`
	UpdatedBy     string     `json:"updated_by,omitempty"`
	UpdatedAt     *time.Time `json:"updated_at,omitempty"`
	// Revision is what the next change of the settings sends in If-Match.
	Revision    string                `json:"revision,omitempty" example:"1766596800000000"`
	Connections []Connection          `json:"connections"`
	Trusted     bool                  `json:"trusted"`
	Pages       []PageView            `json:"pages"`
	Automations []AutomationView      `json:"automations"`
	Pending     *apiknowledge.Change  `json:"pending,omitempty"`
	History     []apiknowledge.Change `json:"history"`
}

// PageView is one vendor page and what the last import made of it.
type PageView struct {
	Slug    string `json:"slug" example:"limits"`
	Title   string `json:"title" example:"Vectorline limits"`
	Summary string `json:"summary,omitempty" example:"How many calls a minute are answered."`
	Version int    `json:"version" example:"2"`
	Status  string `json:"status" example:"serving"`
	Reason  string `json:"reason,omitempty"`
	Hidden  bool   `json:"hidden"`
}

// AutomationView is one vendor automation and what the last import made of
// it. Loaders counts the scripts loading each version of a library.
type AutomationView struct {
	Name string `json:"name" example:"batching"`
	Kind string `json:"kind" example:"library"`
	// Description is the vendor's own.
	Description string         `json:"description,omitempty" example:"Reads every page of a long result."`
	Version     int            `json:"version,omitempty" example:"3"`
	Status      string         `json:"status" example:"serving"`
	Reason      string         `json:"reason,omitempty"`
	Loaders     map[string]int `json:"loaders,omitempty"`
}

// get handles GET /api/v1/admin/api-catalogs/{id}/knowledge.
//
// @Summary      Get an API catalog's vendor knowledge
// @Description  Returns where the catalog's vendor archive is (its query values masked), how it is kept current, the last check, the catalog's connections and which are trusted, each vendor page and automation with what the last import made of it, the update waiting for review, and the history of updates. A catalog with no knowledge URL answers configured false, with the pages, automations and updates it still has.
// @Tags         API Catalogs
// @Produce      json
// @Param        id  path  string  true  "Catalog ID"
// @Success      200  {object}  View
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-catalogs/{id}/knowledge [get]
func (h *handler) get(w http.ResponseWriter, r *http.Request) {
	id, ok := h.catalog(w, r)
	if !ok {
		return
	}
	view, err := h.view(r.Context(), id)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, view)
}

func (h *handler) view(ctx context.Context, id string) (View, error) {
	view := View{
		Catalog: id, Interval: defaultPeriod, Connections: h.connections(ctx, id),
		Pages: []PageView{}, Automations: []AutomationView{}, History: []apiknowledge.Change{},
	}
	for _, c := range view.Connections {
		view.Trusted = view.Trusted || c.Trusted
	}
	src, err := h.cfg.Knowledge.Get(ctx, id)
	if errors.Is(err, apiknowledge.ErrNotFound) {
		// The pages and the updates stay when the address is removed (#3459).
		err = h.contents(ctx, id, &view)
		return view, err
	}
	if err != nil {
		return view, err
	}
	view.NextCheckAt, view.UpdatedAt, view.Revision = src.NextCheckAt, &src.UpdatedAt, src.Revision()
	view.Configured, view.URL, view.Hold, view.Interval = true, apiknowledge.MaskedURL(src.URL), src.Hold, src.Interval
	view.Vendor, view.Entry, view.LastCheckedAt, view.LastResult = src.Vendor, src.Entry, src.LastCheckedAt, src.LastResult
	view.LastError, view.LastAppliedAt, view.UpdatedBy = src.LastError, src.LastAppliedAt, src.UpdatedBy
	err = h.contents(ctx, id, &view)
	return view, err
}

// contents fills what a configured catalog's import made: its pages and
// automations, the history of its updates and the update held for review.
func (h *handler) contents(ctx context.Context, id string, view *View) error {
	items, err := h.cfg.Knowledge.Items(ctx, id)
	if err != nil {
		return err
	}
	if view.Pages, err = h.pages(ctx, id, items); err != nil {
		return err
	}
	if view.Automations, err = h.automations(ctx, id, items); err != nil {
		return err
	}
	if view.History, err = h.cfg.Knowledge.History(ctx, id, historyLimit); err != nil {
		return err
	}
	pending, err := h.cfg.Knowledge.Pending(ctx, id)
	switch {
	case err == nil:
		view.Pending = pending
	case !errors.Is(err, apiknowledge.ErrNotFound):
		return err
	}
	view.titles()
	return nil
}

// titles names the pages of the updates before #3459, which kept a page's
// short name only, by the page as it is now.
func (v *View) titles() {
	of := map[string]string{}
	for _, p := range v.Pages {
		of[p.Slug] = p.Title
	}
	fill := func(c *apiknowledge.Change) {
		for i := range c.Report.Pages {
			if it := &c.Report.Pages[i]; it.Title == "" {
				it.Title = of[it.Name]
			}
		}
	}
	for i := range v.History {
		fill(&v.History[i])
	}
	if v.Pending != nil {
		fill(v.Pending)
	}
}

func (h *handler) connections(ctx context.Context, id string) []Connection {
	if h.cfg.Connections == nil {
		return []Connection{}
	}
	out := slices.Clone(h.cfg.Connections(ctx)[id])
	if out == nil {
		out = []Connection{}
	}
	return out
}

func itemFor(items []apiknowledge.Item, kind, name string) apiknowledge.Item {
	for _, it := range items {
		if it.Kind == kind && it.Name == name {
			return it
		}
	}
	return apiknowledge.Item{Kind: kind, Name: name}
}

func (h *handler) pages(ctx context.Context, id string, items []apiknowledge.Item) ([]PageView, error) {
	states, err := h.cfg.Pages.VendorPages(ctx, id)
	if err != nil {
		return nil, err
	}
	out := []PageView{}
	seen := map[string]bool{}
	for _, s := range states {
		it := itemFor(items, apiknowledge.KindPage, s.Slug)
		seen[s.Slug] = true
		out = append(out, PageView{
			Slug: s.Slug, Title: s.Title, Summary: s.Summary, Version: s.Version, Hidden: s.Hidden,
			Status: statusOr(it.Status, apiknowledge.StatusServing), Reason: it.Reason,
		})
	}
	for _, it := range items {
		if it.Kind == apiknowledge.KindPage && !seen[it.Name] {
			out = append(out, PageView{Slug: it.Name, Status: it.Status, Reason: it.Reason})
		}
	}
	return out, nil
}

func statusOr(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

func (h *handler) automations(ctx context.Context, id string, items []apiknowledge.Item) ([]AutomationView, error) {
	current, err := h.cfg.Knowledge.CurrentAutomations(ctx, []string{id})
	if err != nil {
		return nil, err
	}
	out := []AutomationView{}
	seen := map[string]bool{}
	for _, a := range current {
		seen[a.Name] = true
		it := itemFor(items, apiknowledge.KindAutomation, a.Name)
		v := AutomationView{Name: a.Name, Kind: a.Kind, Description: a.Description, Version: a.Version, Status: statusOr(it.Status, apiknowledge.StatusServing), Reason: it.Reason}
		if a.Kind == apiknowledge.KindLibrary {
			loaders, err := h.cfg.Knowledge.Loaders(ctx, id, a.Name)
			if err != nil {
				return nil, err
			}
			v.Loaders = map[string]int{}
			for version, n := range loaders {
				v.Loaders[strconv.Itoa(version)] = n
			}
		}
		out = append(out, v)
	}
	for _, it := range items {
		if it.Kind == apiknowledge.KindAutomation && !seen[it.Name] {
			out = append(out, AutomationView{Name: it.Name, Status: it.Status, Reason: it.Reason})
		}
	}
	return out, nil
}

// SettingsRequest is what an administrator sets. URL omitted keeps the
// stored one; it is required the first time.
type SettingsRequest struct {
	URL      *string `json:"url,omitempty" example:"https://kb.vectorline.example/platform.tar.gz?key=abc"`
	Hold     bool    `json:"hold"`
	Interval *int    `json:"refresh_interval_seconds,omitempty" example:"86400"`
}

// put handles PUT /api/v1/admin/api-catalogs/{id}/knowledge.
//
// @Summary      Set an API catalog's vendor knowledge
// @Description  Saves the knowledge URL (written, never read back whole), whether an update waits for review, and how often the archive is checked (0 never, else 1 hour to 90 days). A changed URL is checked on the next pass. Nothing is imported until a connection of the catalog is trusted.
// @Tags         API Catalogs
// @Accept       json
// @Produce      json
// @Param        id    path  string           true  "Catalog ID"
// @Param        body  body  SettingsRequest  true  "Settings"
// @Success      200  {object}  View
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-catalogs/{id}/knowledge [put]
func (h *handler) put(w http.ResponseWriter, r *http.Request) {
	id, ok := h.catalog(w, r)
	if !ok {
		return
	}
	if apicatalog.BuiltIn(id) {
		httpjson.WriteError(w, http.StatusConflict, "This catalog belongs to the portal. It has no knowledge of a vendor.")
		return
	}
	var req SettingsRequest
	if !decode(w, r, &req) {
		return
	}
	set, msg := h.settings(r.Context(), id, req)
	if msg != "" {
		httpjson.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	err := h.cfg.Knowledge.Put(r.Context(), id, set, h.author(r))
	h.record(r, toolSettings, id, map[string]any{"hold": set.Hold, "refresh_interval_seconds": set.Interval, "url_changed": set.URL != nil}, err)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.get(w, r)
}

// settings is the settings req asks for, or the reason it is refused.
func (h *handler) settings(ctx context.Context, id string, req SettingsRequest) (set apiknowledge.Settings, refusal string) {
	set = apiknowledge.Settings{Hold: req.Hold, Interval: defaultPeriod}
	if req.Interval != nil {
		set.Interval = *req.Interval
	}
	if set.Interval != 0 && (set.Interval < minInterval || set.Interval > maxInterval) {
		return set, "refresh_interval_seconds is 0 (never) or from 3600 (1 hour) to 7776000 (90 days)"
	}
	if req.URL != nil {
		u := strings.TrimSpace(*req.URL)
		if utf8.RuneCountInString(u) > maxURL {
			return set, "The address can have up to 2,048 characters."
		}
		if err := apiknowledge.ValidateURL(u); err != nil {
			return set, err.Error()
		}
		set.URL = &u
		return set, ""
	}
	if _, err := h.cfg.Knowledge.Get(ctx, id); errors.Is(err, apiknowledge.ErrNotFound) {
		return set, "Type the address."
	}
	return set, ""
}

// remove handles DELETE /api/v1/admin/api-catalogs/{id}/knowledge.
//
// @Summary      Remove an API catalog's knowledge URL
// @Description  Removes the knowledge URL and the update waiting for review; the catalog's templates stop being offered. Library versions a script loads keep loading. Vendor pages stay until hidden.
// @Tags         API Catalogs
// @Param        id  path  string  true  "Catalog ID"
// @Success      204
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-catalogs/{id}/knowledge [delete]
func (h *handler) remove(w http.ResponseWriter, r *http.Request) {
	id, ok := h.catalog(w, r)
	if !ok {
		return
	}
	removed, err := h.cfg.Knowledge.Delete(r.Context(), id)
	h.record(r, toolRemove, id, nil, err)
	switch {
	case err != nil:
		h.fail(r.Context(), w, err)
	case !removed:
		httpjson.WriteError(w, http.StatusNotFound, "this catalog has no knowledge URL")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// check handles POST /api/v1/admin/api-catalogs/{id}/knowledge/check.
//
// @Summary      Check an API catalog's vendor knowledge now
// @Description  Fetches the catalog's archive now and applies it, holds it for review, or records why it could not. The result names what happened; a failure's reason never holds the URL's query.
// @Tags         API Catalogs
// @Produce      json
// @Param        id  path  string  true  "Catalog ID"
// @Success      200  {object}  apiknowledge.Result
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-catalogs/{id}/knowledge/check [post]
func (h *handler) check(w http.ResponseWriter, r *http.Request) {
	id, ok := h.catalog(w, r)
	if !ok {
		return
	}
	// The look is finished when the person leaves the page: an update that is
	// half taken over would be wrong for everybody.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), checkTimeout)
	defer cancel()
	res, err := h.cfg.Service.Check(ctx, id, apiknowledge.TriggerManual, h.author(r))
	h.record(r, toolCheck, id, map[string]any{"result": res.Result}, err)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, res)
}

// accept handles POST /api/v1/admin/api-catalogs/{id}/knowledge/accept.
//
// @Summary      Accept a held knowledge update
// @Description  Applies the update waiting for review. Refused while no connection of the catalog is trusted.
// @Tags         API Catalogs
// @Produce      json
// @Param        id      path   string  true   "Catalog ID"
// @Param        change  query  string  false  "ID of the update that was read. When another one waits, or it was decided since, nothing is done and the answer says who decided. Without it the one that waits is meant."
// @Success      200  {object}  apiknowledge.Result
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Conflict
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-catalogs/{id}/knowledge/accept [post]
func (h *handler) accept(w http.ResponseWriter, r *http.Request) {
	id, ok := h.catalog(w, r)
	if !ok {
		return
	}
	res, err := h.cfg.Service.Accept(context.WithoutCancel(r.Context()), id, r.URL.Query().Get(paramChange), h.author(r))
	h.record(r, toolAccept, id, nil, err)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, res)
}

// discard handles POST /api/v1/admin/api-catalogs/{id}/knowledge/discard.
//
// @Summary      Discard a held knowledge update
// @Description  Drops the update waiting for review; what serves stays.
// @Tags         API Catalogs
// @Param        id      path   string  true   "Catalog ID"
// @Param        change  query  string  false  "ID of the update that was read. When another one waits, or it was decided since, nothing is done and the answer says who decided. Without it the one that waits is meant."
// @Success      204
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Conflict
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-catalogs/{id}/knowledge/discard [post]
func (h *handler) discard(w http.ResponseWriter, r *http.Request) {
	id, ok := h.catalog(w, r)
	if !ok {
		return
	}
	err := h.cfg.Service.Discard(r.Context(), id, r.URL.Query().Get(paramChange), h.author(r))
	h.record(r, toolDiscard, id, nil, err)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// hide handles POST /api/v1/admin/api-catalogs/{id}/knowledge/pages/{slug}/hide.
//
// @Summary      Hide a vendor page
// @Description  Hides one of the catalog's vendor pages from search, fetch and the Knowledge list. It stays hidden after later updates until restored.
// @Tags         API Catalogs
// @Param        id    path  string  true  "Catalog ID"
// @Param        slug  path  string  true  "The page's slug in the archive"
// @Success      204
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-catalogs/{id}/knowledge/pages/{slug}/hide [post]
func (h *handler) hide(w http.ResponseWriter, r *http.Request) {
	h.pageAction(w, r, toolHide, h.cfg.Pages.HideVendorPage)
}

// restore handles POST /api/v1/admin/api-catalogs/{id}/knowledge/pages/{slug}/restore.
//
// @Summary      Restore a hidden vendor page
// @Description  Brings back a vendor page an administrator hid.
// @Tags         API Catalogs
// @Param        id    path  string  true  "Catalog ID"
// @Param        slug  path  string  true  "The page's slug in the archive"
// @Success      204
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-catalogs/{id}/knowledge/pages/{slug}/restore [post]
func (h *handler) restore(w http.ResponseWriter, r *http.Request) {
	h.pageAction(w, r, toolRestore, h.cfg.Pages.RestoreVendorPage)
}

func (h *handler) pageAction(w http.ResponseWriter, r *http.Request, tool string,
	act func(ctx context.Context, catalog, slug string) (bool, error),
) {
	id, ok := h.catalog(w, r)
	if !ok {
		return
	}
	slug := r.PathValue("slug")
	if !apiknowledge.ValidSlug(slug) {
		httpjson.WriteError(w, http.StatusNotFound, "no such vendor page")
		return
	}
	changed, err := act(r.Context(), id, slug)
	h.record(r, tool, id, map[string]any{"page": slug}, err)
	switch {
	case err != nil:
		h.fail(r.Context(), w, err)
	case !changed:
		httpjson.WriteError(w, http.StatusNotFound, "no such vendor page, or it is already in that state")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *handler) catalog(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if h.cfg.CatalogExists != nil && !h.cfg.CatalogExists(r.Context(), id) {
		httpjson.WriteError(w, http.StatusNotFound, "catalog not found")
		return "", false
	}
	return id, true
}

func (*handler) fail(ctx context.Context, w http.ResponseWriter, err error) {
	switch {
	case basedon.Write(w, err):
	case errors.Is(err, apiknowledge.ErrNotFound):
		httpjson.WriteError(w, http.StatusNotFound, "this catalog has no knowledge URL, or no update is waiting")
	case errors.Is(err, apiknowledge.ErrUntrusted):
		httpjson.WriteError(w, http.StatusConflict, err.Error())
	default:
		slog.ErrorContext(ctx, "api knowledge admin API failed", "error", logsan.SanitizeForLog(err.Error()))
		httpjson.WriteError(w, http.StatusInternalServerError, "the catalog's knowledge could not be read or changed")
	}
}

func (h *handler) author(r *http.Request) string {
	if h.cfg.Author == nil {
		return ""
	}
	return h.cfg.Author(r)
}

// record writes one admin audit row. It names the catalog, never the URL.
func (h *handler) record(r *http.Request, tool, catalog string, params map[string]any, opErr error) {
	if h.cfg.Audit == nil {
		return
	}
	actor := h.author(r)
	if params == nil {
		params = map[string]any{}
	}
	params["catalog"] = catalog
	ev := middleware.AuditEvent{
		ID: audit.NewEventID(), Timestamp: h.cfg.Now().UTC(), ToolName: tool, ToolkitKind: "admin",
		Source: "admin", Transport: "http", EventKind: string(audit.EventTypeAdmin),
		Authorized: true, Success: opErr == nil, UserID: actor, UserEmail: actor, Parameters: params,
	}
	if opErr != nil {
		ev.ErrorMessage = opErr.Error()
	}
	if err := h.cfg.Audit.Log(r.Context(), ev); err != nil {
		slog.WarnContext(r.Context(), "api knowledge audit failed", "tool", tool, "error", logsan.SanitizeForLog(err.Error())) // #nosec G706 -- structured slog call; error sanitized
	}
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return false
	}
	return true
}
