package memoryapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/pkg/memory"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

const (
	idParam = "id"
	maxBody = 128 << 10

	// The names a change of a memory is audited under.
	toolCorrect = "memory_correct"
	toolForget  = "memory_forget"

	msgStorage = "the memory could not be changed"
)

// Changer reads and changes one record. Satisfied by memory.Store.
type Changer interface {
	Get(ctx context.Context, id string) (*memory.Record, error)
	Update(ctx context.Context, id string, updates memory.RecordUpdate) error
}

func (h *handler) registerChanges(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/admin/memory/records/{id}", h.oneRecord)
	mux.HandleFunc("PATCH /api/v1/admin/memory/records/{id}", h.correct)
	mux.HandleFunc("POST /api/v1/admin/memory/records/{id}/forget", h.forget)
}

// recordCorrection is what an administrator puts in the place of a memory. A
// part that is left out stays as it is.
type recordCorrection struct {
	Content    string `json:"content,omitempty" example:"Use the search tool to find a table, not list_tables."`
	Category   string `json:"category,omitempty" enums:"correction,business_context,data_quality,usage_guidance,relationship,enhancement,general" example:"usage_guidance"`
	Confidence string `json:"confidence,omitempty" enums:"high,medium,low" example:"high"`
}

func (in *recordCorrection) check() error {
	in.Content = strings.TrimSpace(strings.ReplaceAll(in.Content, "\r\n", "\n"))
	if in.Content == "" && in.Category == "" && in.Confidence == "" {
		return errors.New("send content, category or confidence")
	}
	if in.Content != "" {
		if err := memory.ValidateContent(in.Content); err != nil {
			return err
		}
	}
	if err := memory.ValidateCategory(in.Category); err != nil {
		return err
	}
	return memory.ValidateConfidence(in.Confidence)
}

// oneRecord handles GET /api/v1/admin/memory/records/{id}.
//
// @Summary      Get a memory record
// @Description  One memory record, whoever wrote it, with the version that a change of it sends as If-Match.
// @Tags         Memory
// @Produce      json
// @Param        id  path  string  true  "Memory id"
// @Success      200  {object}  recordView
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/memory/records/{id} [get]
func (h *handler) oneRecord(w http.ResponseWriter, r *http.Request) {
	h.answer(w, r)
}

func (h *handler) answer(w http.ResponseWriter, r *http.Request) {
	rec, err := h.cfg.Changes.Get(r.Context(), r.PathValue(idParam))
	if err != nil {
		refuse(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, viewOf(rec))
}

// correct handles PATCH /api/v1/admin/memory/records/{id}.
//
// @Summary      Correct a memory record
// @Description  Changes the text, the category or the confidence of a memory, whoever wrote it (#3703). It stays its author's, and the author sees on their Memory page who changed it and when. The text has 10 to 4,000 characters. If-Match takes the version the change began from. An insight that was approved or applied keeps its text: capture the correction with memory_capture. A memory that is replaced or archived is not changed.
// @Tags         Memory
// @Accept       json
// @Produce      json
// @Param        id        path    string            true   "Memory id"
// @Param        If-Match  header  string            false  "The version the change began from"
// @Param        body      body    recordCorrection  true   "What to change"
// @Success      200  {object}  recordView
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Conflict
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/memory/records/{id} [patch]
func (h *handler) correct(w http.ResponseWriter, r *http.Request) {
	var in recordCorrection
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&in); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "the request must be JSON with content, category or confidence")
		return
	}
	if err := in.check(); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	h.change(w, r, toolCorrect, memory.RecordUpdate{Content: in.Content, Category: in.Category, Confidence: in.Confidence})
}

// forget handles POST /api/v1/admin/memory/records/{id}/forget.
//
// @Summary      Archive a memory record
// @Description  Archives a memory, whoever wrote it (#3703), so that no assistant uses it. Its author sees on their Memory page who did it and when, and can restore it. If-Match takes the version that was read. A memory that is replaced or archived already is refused.
// @Tags         Memory
// @Produce      json
// @Param        id        path    string  true   "Memory id"
// @Param        If-Match  header  string  false  "The version that was read"
// @Success      200  {object}  recordView
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Conflict
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/memory/records/{id}/forget [post]
func (h *handler) forget(w http.ResponseWriter, r *http.Request) {
	h.change(w, r, toolForget, memory.RecordUpdate{Status: memory.StatusArchived})
}

// errNotInUse refuses a change of a memory that is replaced or archived.
var errNotInUse = errors.New("this memory is replaced or archived, so it is not changed")

// change writes updates to the record of the request, and answers it as it is
// then.
func (h *handler) change(w http.ResponseWriter, r *http.Request, tool string, updates memory.RecordUpdate) {
	by := h.cfg.Actor(r)
	author, err := h.write(r.Context(), r.PathValue(idParam), by, updates)
	if !errors.Is(err, memory.ErrRecordNotFound) {
		h.cfg.Trail.Record(context.WithoutCancel(r.Context()), by, tool, map[string]any{idParam: r.PathValue(idParam), "created_by": author}, err)
	}
	if err != nil {
		refuse(w, r, err)
		return
	}
	h.answer(w, r)
}

// write makes a change on what it read, and on the version that the request
// began from when it names one.
func (h *handler) write(ctx context.Context, id, by string, updates memory.RecordUpdate) (author string, err error) {
	rec, err := h.cfg.Changes.Get(ctx, id)
	if err != nil {
		return "", err
	}
	last, at := rec.LastChange()
	if err := memory.CheckVersion(ctx, rec.Version(), last, at); err != nil {
		return rec.CreatedBy, err
	}
	if rec.Status != memory.StatusActive && rec.Status != memory.StatusStale {
		return rec.CreatedBy, errNotInUse
	}
	if err := rec.CheckUpdate(updates); err != nil {
		return rec.CreatedBy, err
	}
	if !user.SameAddress(rec.CreatedBy, by) {
		ctx = memory.ByAdministrator(ctx, by)
	}
	updates.Based = true
	return rec.CreatedBy, h.cfg.Changes.Update(memory.WithVersion(ctx, rec.Version()), id, updates)
}

func refuse(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case basedon.Write(w, err):
	case errors.Is(err, memory.ErrRecordNotFound):
		httpjson.WriteError(w, http.StatusNotFound, "memory not found")
	case errors.Is(err, errNotInUse), errors.Is(err, memory.ErrReviewed):
		httpjson.WriteError(w, http.StatusConflict, err.Error())
	case errors.Is(err, context.Canceled):
	default:
		reqlog.FailedAt(r, "a request for a memory record failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, msgStorage)
	}
}
