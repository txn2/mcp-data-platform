// Package webhookapi is the admin REST surface for inbound webhook sources
// (#1870): list, create, read with status, change, and delete, and the
// status of every source in one response (#1979). Secrets are
// write-only: a view says whether one is set and until when the previous one
// is still accepted, and never carries either.
package webhookapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/webhook/whadmin"
	"github.com/txn2/mcp-data-platform/internal/webhook/whimap"
	"github.com/txn2/mcp-data-platform/internal/webhook/whpgstate"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/internal/webhook/whstore"
	"github.com/txn2/mcp-data-platform/internal/webhook/whtable"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// sourcesPath is the collection route.
const sourcesPath = "/api/v1/admin/webhooks/sources"

// nameParam is the path parameter naming a source.
const nameParam = "name"

// fieldSource names a source in a filter, in what is recorded and in a refusal.
const fieldSource = "source"

// maxBodyBytes bounds a request body. A source is a few hundred bytes of
// settings.
const maxBodyBytes = 64 << 10

// Service is what the routes act through. whadmin.Service satisfies it.
type Service interface {
	List(ctx context.Context) ([]whsource.Source, error)
	Get(ctx context.Context, name string) (whsource.Source, whstore.Status, error)
	Create(ctx context.Context, src whsource.Source) (whsource.Source, error)
	Update(ctx context.Context, name string, u whadmin.Update) (whsource.Source, error)
	Delete(ctx context.Context, name string) error
	Overview(ctx context.Context, source string, span whadmin.Span) (whadmin.Overview, error)
	SyncPartitions(ctx context.Context, name string) error
	Warnings(ctx context.Context, src whsource.Source) []string
	Marks(ctx context.Context, name string) ([]whimap.Mark, error)
	AttachmentRepair(ctx context.Context, name string) (*whimap.RepairRecord, error)
	Listener(ctx context.Context, name string) (whpgstate.State, error)
	Reread(ctx context.Context, name string, req whadmin.RereadRequest) (whimap.Reread, error)
	LatestReread(ctx context.Context, name string) (*whimap.Reread, error)
	SourcesHealth(ctx context.Context, source string) ([]whadmin.SourceOverview, error)
}

// Config carries the service and the parent-owned helpers.
type Config struct {
	// Service manages sources. nil mounts nothing.
	Service Service
	// Author resolves the acting admin.
	Author func(*http.Request) string
	// Audit records each re-read (#3096); nil records none.
	Audit middleware.AuditLogger
}

type handler struct{ cfg Config }

// Register mounts the webhook source routes, each behind wrap, the admin
// API's authentication.
func Register(mux *http.ServeMux, wrap func(http.Handler) http.Handler, cfg Config) {
	if cfg.Service == nil {
		return
	}
	h := &handler{cfg: cfg}
	mux.Handle("GET "+statusPath, wrap(http.HandlerFunc(h.status)))
	mux.Handle("GET "+sourcesPath, wrap(http.HandlerFunc(h.list)))
	mux.Handle("POST "+sourcesPath, wrap(http.HandlerFunc(h.create)))
	mux.Handle("GET "+sourcesPath+"/{name}", wrap(http.HandlerFunc(h.get)))
	mux.Handle("PUT "+sourcesPath+"/{name}", wrap(http.HandlerFunc(h.update)))
	mux.Handle("DELETE "+sourcesPath+"/{name}", wrap(http.HandlerFunc(h.remove)))
	mux.Handle("POST "+sourcesPath+"/{name}/sync-partitions", wrap(http.HandlerFunc(h.syncPartitions)))
	mux.Handle("POST "+sourcesPath+"/{name}/reread", wrap(http.HandlerFunc(h.reread)))
}

// decode reads a source's JSON body, refusing unknown fields and trailing
// data.
func decode(w http.ResponseWriter, r *http.Request, dst any) error {
	return decodeAs(w, r, dst, fieldSource)
}

// decodeAs reads a JSON body that is a what, refusing unknown fields and
// trailing data.
func decodeAs(w http.ResponseWriter, r *http.Request, dst any, what string) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("the body is not a valid %s: %w", what, err)
	}
	if dec.More() {
		return errors.New("the body holds more than one JSON value")
	}
	return nil
}

// list handles GET /api/v1/admin/webhooks/sources.
//
// @Summary      List webhook sources
// @Description  Returns every inbound webhook source. Secrets are never returned.
// @Tags         Webhooks
// @Produce      json
// @Success      200  {object}  SourceList
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/webhooks/sources [get]
func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	list, err := h.cfg.Service.List(r.Context())
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "reading webhook sources failed")
		return
	}
	out := SourceList{Sources: make([]SourceView, 0, len(list))}
	for _, s := range list {
		out.Sources = append(out.Sources, viewOf(s))
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// get handles GET /api/v1/admin/webhooks/sources/{name}.
//
// @Summary      Get a webhook source
// @Description  Returns one source and its status: request counts by outcome for the last hour and day, when it last received an event, the last compacted hour, hours owed a compaction, the oldest hour held, and the last 50 rejected requests (never their bodies). A mailbox source also has each folder's watermark and counts (`imap`), its attachment repair, and its latest re-read of a folder (`reread`, #3096) with its state and counts by reason, or `reread: null` when none has run (#3122); any other source has no `reread` key.
// @Tags         Webhooks
// @Produce      json
// @Param        name  path  string  true  "Source name"
// @Success      200  {object}  SourceDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/webhooks/sources/{name} [get]
func (h *handler) get(w http.ResponseWriter, r *http.Request) {
	src, st, err := h.cfg.Service.Get(r.Context(), r.PathValue(nameParam))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	detail := SourceDetail{Source: viewOf(src), Status: st, mailbox: src.IsIMAP()}
	if src.IsIMAP() {
		if detail.IMAP, err = h.cfg.Service.Marks(r.Context(), src.Name); err != nil {
			writeServiceError(w, err)
			return
		}
		if detail.AttachmentRepair, err = h.cfg.Service.AttachmentRepair(r.Context(), src.Name); err != nil {
			writeServiceError(w, err)
			return
		}
		if detail.Reread, err = h.cfg.Service.LatestReread(r.Context(), src.Name); err != nil {
			writeServiceError(w, err)
			return
		}
	}
	if src.IsPostgres() {
		state, err := h.cfg.Service.Listener(r.Context(), src.Name)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		detail.Postgres = &state
	}
	httpjson.WriteJSON(w, http.StatusOK, detail)
}

// create handles POST /api/v1/admin/webhooks/sources.
//
// @Summary      Create a webhook source
// @Description  Creates a source, its tables and its view on the named connection. The connection's scratch catalog must read the managed-resources bucket and allow register_partition; the source is refused, with the reason, when it does not.
// @Tags         Webhooks
// @Accept       json
// @Produce      json
// @Param        body  body  SourceInput  true  "The source"
// @Success      201  {object}  SourceView
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/webhooks/sources [post]
func (h *handler) create(w http.ResponseWriter, r *http.Request) {
	var in SourceInput
	if err := decode(w, r, &in); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	// A mailbox waiting for its person's password starts off (#3129).
	enabled := in.Enabled == nil && (in.Auth.Secret != "" || in.Auth.SecretSetter == "") || in.Enabled != nil && *in.Enabled
	src, err := h.cfg.Service.Create(r.Context(), whsource.Source{
		Name: in.Name, Enabled: enabled, Connection: in.Connection,
		Auth: setBy(authOf(in.Auth), h.cfg.Author(r)), Config: in.Config, CreatedBy: h.cfg.Author(r),
	})
	h.record(r, createTool, map[string]any{fieldSource: in.Name}, err)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	view := viewOf(src)
	view.Warnings = h.cfg.Service.Warnings(r.Context(), src)
	httpjson.WriteJSON(w, http.StatusCreated, view)
}

// update handles PUT /api/v1/admin/webhooks/sources/{name}.
//
// @Summary      Change a webhook source
// @Description  Replaces a source's auth and config. An empty auth.secret keeps the stored secret; a new one rotates it, keeping the previous one valid for rotation_overlap_seconds. The name and connection cannot change. A mailbox whose server, account or trusted certificates change needs its password again: the stored one is only used with those it was entered for, and one another person entered is dropped, which turns the source off until they enter it again. With an If-Match header holding the source's version, a source changed since is refused with 409.
// @Tags         Webhooks
// @Accept       json
// @Produce      json
// @Param        name  path  string       true  "Source name"
// @Param        body  body  SourceInput  true  "The source"
// @Success      200  {object}  SourceView
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Conflict
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/webhooks/sources/{name} [put]
func (h *handler) update(w http.ResponseWriter, r *http.Request) {
	var in SourceInput
	if err := decode(w, r, &in); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	src, err := h.cfg.Service.Update(r.Context(), r.PathValue(nameParam), whadmin.Update{
		Enabled: in.Enabled, Auth: setBy(authOf(in.Auth), h.cfg.Author(r)), Config: in.Config,
		RotationOverlap: time.Duration(in.RotationOverlapSeconds) * time.Second,
	})
	h.record(r, updateTool, map[string]any{fieldSource: r.PathValue(nameParam), "secret_changed": in.Auth.Secret != ""}, err)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	view := viewOf(src)
	view.Warnings = h.cfg.Service.Warnings(r.Context(), src)
	httpjson.WriteJSON(w, http.StatusOK, view)
}

// remove handles DELETE /api/v1/admin/webhooks/sources/{name}.
//
// @Summary      Delete a webhook source
// @Description  Deletes a source and everything it landed: its tables and view, every compacted window's resource, every raw segment, and its request history.
// @Tags         Webhooks
// @Param        name  path  string  true  "Source name"
// @Success      204
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/webhooks/sources/{name} [delete]
func (h *handler) remove(w http.ResponseWriter, r *http.Request) {
	err := h.cfg.Service.Delete(r.Context(), r.PathValue(nameParam))
	h.record(r, deleteTool, map[string]any{fieldSource: r.PathValue(nameParam)}, err)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// syncPartitions handles POST /api/v1/admin/webhooks/sources/{name}/sync-partitions.
//
// @Summary      Resync a webhook source's raw partitions
// @Description  Makes the raw table's partitions match the window directories in the bucket by listing every raw segment the source holds (sync_partition_metadata FULL). Retention keeps the partitions by name and never lists the bucket; this is the repair for when the two have drifted, a restore for one. On a busy source it lists every segment raw retention keeps and can take minutes.
// @Tags         Webhooks
// @Param        name  path  string  true  "Source name"
// @Success      204
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      503  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/webhooks/sources/{name}/sync-partitions [post]
func (h *handler) syncPartitions(w http.ResponseWriter, r *http.Request) {
	err := h.cfg.Service.SyncPartitions(r.Context(), r.PathValue(nameParam))
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, whadmin.ErrNotFound):
		httpjson.WriteError(w, http.StatusNotFound, "webhook source not found")
	case errors.Is(err, whtable.ErrNoScratchTarget), errors.Is(err, whtable.ErrReadOnly):
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
	default:
		httpjson.WriteError(w, http.StatusServiceUnavailable, err.Error())
	}
}

// writeServiceError maps the service's refusals to their status. A refusal's
// text names what to change and is returned as written; any other failure is
// not.
func writeServiceError(w http.ResponseWriter, err error) {
	if basedon.Write(w, err) {
		return
	}
	switch {
	case errors.Is(err, whadmin.ErrNotFound):
		httpjson.WriteError(w, http.StatusNotFound, "webhook source not found")
	case errors.Is(err, whadmin.ErrExists), errors.Is(err, whadmin.ErrNameTaken):
		httpjson.WriteError(w, http.StatusConflict, err.Error())
	case errors.Is(err, whsource.ErrInvalid), errors.Is(err, whadmin.ErrUnusable),
		errors.Is(err, whtable.ErrNoScratchTarget), errors.Is(err, whtable.ErrReadOnly):
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
	default:
		slog.Error("webhooks: an admin request on a source failed", "error", logsan.SanitizeForLog(err.Error()))
		httpjson.WriteError(w, http.StatusInternalServerError, "the webhook source could not be saved; see the server log")
	}
}

// authOf reads the auth input.
func authOf(a AuthInput) whsource.Auth {
	return whsource.Auth{
		Mode: a.Mode, Secret: a.Secret, Algorithm: a.Algorithm, SignatureHeader: a.SignatureHeader,
		Encoding: a.Encoding, Prefix: a.Prefix, TimestampHeader: a.TimestampHeader,
		ToleranceSeconds: a.ToleranceSeconds, Signed: a.Signed, Header: a.Header, Username: a.Username,
		IDHeader: a.IDHeader, HeaderFormat: a.HeaderFormat, Preset: a.Preset, HeaderPattern: a.HeaderPattern,
		SecretEncoding: a.SecretEncoding, TimestampPath: a.TimestampPath, TokenPath: a.TokenPath,
		SecretSetter: strings.ToLower(strings.TrimSpace(a.SecretSetter)),
	}
}

// setBy records that author entered the secret a carries, now; without one
// the stored record of who set it stands.
func setBy(a whsource.Auth, author string) whsource.Auth {
	if a.Secret != "" {
		a.SecretSetBy, a.SecretSetAt = author, time.Now().UTC()
	}
	return a
}

// viewOf renders a source without its secrets.
func viewOf(s whsource.Source) SourceView {
	a := s.Auth
	view := AuthView{
		Mode: a.Mode, SecretSet: a.Secret != "", Algorithm: a.Algorithm, SignatureHeader: a.SignatureHeader,
		Encoding: a.Encoding, Prefix: a.Prefix, TimestampHeader: a.TimestampHeader,
		ToleranceSeconds: a.ToleranceSeconds, Signed: a.Signed, Header: a.Header, Username: a.Username,
		IDHeader: a.IDHeader, HeaderFormat: a.HeaderFormat, Preset: a.Preset, HeaderPattern: a.HeaderPattern,
		SecretEncoding: a.SecretEncoding, TimestampPath: a.TimestampPath, TokenPath: a.TokenPath,
	}
	if a.PreviousSecret != "" && !a.PreviousUntil.IsZero() {
		until := a.PreviousUntil.UTC()
		view.PreviousUntil = &until
	}
	view.SecretSetter, view.SecretSetBy = a.SecretSetter, a.SecretSetBy
	if !a.SecretSetAt.IsZero() {
		at := a.SecretSetAt.UTC()
		view.SecretSetAt = &at
	}
	path := "/hooks/" + s.Name
	if s.IsIMAP() || s.IsForm() || s.IsPostgres() {
		path = "" // a polled mailbox, a form's source and a database are not posted to
	}
	return SourceView{
		Name: s.Name, Enabled: s.Enabled, Connection: s.Connection, Path: path,
		Table: s.TableName(), Auth: view, Config: s.Config, CreatedBy: s.CreatedBy,
		CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt, Version: whadmin.Version(s),
	}
}
