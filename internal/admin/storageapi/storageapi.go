// Package storageapi is the admin REST surface for storage capacity (#2148):
// every store the platform writes to, used and free, with its growth and when
// it would fill, and a store's history for its chart.
package storageapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/storagecap"
)

// The routes.
const (
	reportPath  = "/api/v1/admin/storage"
	filesPath   = "/api/v1/admin/storage/files/list"
	historyPath = "/api/v1/admin/storage/history"
)

// The history a chart may ask for.
const (
	defaultDays = 30
	maxDays     = 3650
)

// storeKey is the shape of a store key: database, seaweedfs, bucket:<name>,
// spool:<replica>.
var storeKey = regexp.MustCompile(`^(database|seaweedfs|(bucket|spool):\S{1,256})$`)

// Service is what the routes read. *storagecap.Service satisfies it.
type Service interface {
	Report(ctx context.Context) (storagecap.Report, error)
	History(ctx context.Context, store string, days int) ([]storagecap.Point, error)
	HistoryByDay(ctx context.Context, store string, days int, zone *time.Location) ([]storagecap.Point, error)
	Files(ctx context.Context, of, bucket, purpose string, req listquery.Request) (storagecap.Files, error)
}

// HistoryView is a store's samples.
type HistoryView struct {
	Store  string             `json:"store"`
	Days   int                `json:"days"`
	Points []storagecap.Point `json:"points"`
}

type handler struct{ svc Service }

// Register mounts the routes behind wrap, the admin API's authentication. A
// nil service mounts nothing.
func Register(mux *http.ServeMux, wrap func(http.Handler) http.Handler, svc Service) {
	if svc == nil {
		return
	}
	h := &handler{svc: svc}
	mux.Handle("GET "+reportPath, wrap(http.HandlerFunc(h.report)))
	mux.Handle("GET "+filesPath, wrap(http.HandlerFunc(h.files)))
	mux.Handle("GET "+historyPath, wrap(http.HandlerFunc(h.history)))
}

// files handles GET /api/v1/admin/storage/files/list.
//
// @Summary      List files that nothing uses, or entries without their file
// @Description  The files of one bucket and purpose that no entry names, or the entries whose file is gone, as the last listing of the buckets found them. The first 1,000 of each are kept; counted is how many there were.
// @Tags         Storage
// @Produce      json
// @Param        of        query  string  true   "unused or missing"
// @Param        bucket    query  string  true   "The bucket"
// @Param        purpose   query  string  true   "The purpose, as in the report's buckets"
// @Param        q         query  string  false  "Words of the file's address, or of the entry's name"
// @Param        sort      query  string  false  "name, size or at, with - for the other direction"
// @Param        page      query  int     false  "Page, from 1"
// @Param        per_page  query  int     false  "At most 200, default 50"
// @Success      200  {object}  storagecap.Files
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/storage/files/list [get]
func (h *handler) files(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	of, bucket, purpose := q.Get("of"), q.Get("bucket"), q.Get("purpose")
	if of != storagecap.Unused && of != storagecap.Missing || bucket == "" || purpose == "" {
		httpjson.WriteError(w, http.StatusBadRequest, "of must be unused or missing, with a bucket and a purpose")
		return
	}
	req, err := listquery.Read(r, storagecap.FileFields())
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	out, err := h.svc.Files(r.Context(), of, bucket, purpose, req)
	if err != nil {
		fail(r.Context(), w, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// report handles GET /api/v1/admin/storage.
//
// @Summary      Get storage capacity
// @Description  Reads every store the platform writes to now: the database against its limit, the SeaweedFS cluster's disks, each bucket against its budget, and each replica's webhook spool volume. Each store carries its percent used, its growth fitted over 7 and 30 days, the rate the projection uses (the slower growing one) and when it would fill, and its alert level. Beside them: each bucket's usage by purpose and when it was last listed, the last reconcile's orphaned objects and dangling references, the largest tables and indexes, and each spool with its volume.
// @Tags         Storage
// @Produce      json
// @Success      200  {object}  storagecap.Report
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/storage [get]
func (h *handler) report(w http.ResponseWriter, r *http.Request) {
	rep, err := h.svc.Report(r.Context())
	if err != nil {
		fail(r.Context(), w, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, rep)
}

// history handles GET /api/v1/admin/storage/history.
//
// @Summary      Get a store's storage history
// @Description  Returns one store's samples, oldest first: used bytes and capacity, over the last days (default 30). The store is a key a storage report names: database, seaweedfs, bucket:<name> or spool:<replica>.
// @Tags         Storage
// @Produce      json
// @Param        store  query  string  true   "Store key, e.g. database or bucket:portal"
// @Param        days   query  int     false  "Days of history (default 30)"
// @Param        step   query  string  false  "day for the last sample of each day only"
// @Param        tz     query  string  false  "The zone the days are in, default UTC"
// @Success      200  {object}  HistoryView
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/storage/history [get]
func (h *handler) history(w http.ResponseWriter, r *http.Request) {
	store := r.URL.Query().Get("store")
	if !storeKey.MatchString(store) {
		httpjson.WriteError(w, http.StatusBadRequest, "store must be database, seaweedfs, bucket:<name> or spool:<replica>")
		return
	}
	days := defaultDays
	if raw := r.URL.Query().Get("days"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > maxDays {
			httpjson.WriteError(w, http.StatusBadRequest, "days must be a whole number from 1 to 3650")
			return
		}
		days = n
	}
	points, err := h.points(r, store, days)
	if errors.Is(err, errStep) {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		fail(r.Context(), w, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, HistoryView{Store: store, Days: days, Points: points})
}

// errStep refuses a step or a zone there is none of.
var errStep = errors.New("step must be day, and tz a time zone such as Europe/Berlin")

// points is a store's history, all of it or one sample a day.
func (h *handler) points(r *http.Request, store string, days int) ([]storagecap.Point, error) {
	switch r.URL.Query().Get("step") {
	case "":
		return h.svc.History(r.Context(), store, days)
	case "day":
		zone, err := time.LoadLocation(r.URL.Query().Get("tz"))
		if err != nil {
			return nil, errStep
		}
		return h.svc.HistoryByDay(r.Context(), store, days, zone)
	}
	return nil, errStep
}

// fail logs a read that failed and answers 500 without its detail.
func fail(ctx context.Context, w http.ResponseWriter, err error) {
	slog.ErrorContext(ctx, "storage capacity request failed", "error", logsan.SanitizeForLog(err.Error()))
	httpjson.WriteError(w, http.StatusInternalServerError, "storage capacity could not be read; see the server log")
}
