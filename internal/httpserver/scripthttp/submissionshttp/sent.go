package submissionshttp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epsubmit"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/logsan"
)

// The page Submissions of an automation that is a form (#3415).

const (
	filterReceived = "received"
	maxShowBody    = 16 << 10
	// inList is the most characters of an answer the list gives; the rest is
	// in the submission itself.
	inList = 300
)

var sentFields = listquery.Fields{Filters: []string{filterReceived}, Times: []string{filterReceived}, Sorts: []string{filterReceived}}

// sentPlace is a submission with its place in the list it was opened from.
type sentPlace struct {
	Item  epsubmit.Sent   `json:"item"`
	Place listquery.Place `json:"place"`
}

type showRequest struct {
	// Names are the answers to show, all encrypted ones when empty.
	Names []string `json:"names,omitempty" example:"bank"`
}

// form answers the questions of a form.
//
// @Summary      Read what a form's submissions hold
// @Description  Each question of the form as people read it, with whether its answers are encrypted, whether the form still asks it and the versions of the form that did, in the order of the form; how many days a submission is kept (0 is for ever), the table and connection it is stored in, and how many submissions there are. Restricted to the automation's owner and administrators. 404 when the automation was never published as a form.
// @Tags         Scripts
// @Produce      json
// @Param        id   path  string  true  "Script ID"
// @Success      200  {object}  epsubmit.Form
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      503  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/submissions/form [get]
func (h *Handler) form(w http.ResponseWriter, r *http.Request) {
	id, _, ok := h.deps.Owned(w, r)
	if !ok {
		return
	}
	out, err := h.deps.Reader.Form(r.Context(), id)
	answer(w, r, out, err)
}

// sent answers a page of the submissions.
//
// @Summary      List what people sent with a form
// @Description  A page of a form's submissions. Encrypted answers are named, never given, and not searched. An answer is cut after 300 characters. Restricted to the automation's owner and administrators.
// @Tags         Scripts
// @Produce      json
// @Param        id          path   string  true   "Script ID"
// @Param        q           query  string  false  "Words that must all be in the answers, the sender's address or the sender's name"
// @Param        f.received  query  string  false  "When it was sent: 24h, 7d, 30d or two days such as 2026-12-01..2026-12-05"
// @Param        tz          query  string  false  "The reader's time zone, for the days"
// @Param        sort        query  string  false  "-received (the default, newest first) or received"
// @Param        page        query  int     false  "Page, from 1"
// @Param        per_page    query  int     false  "Submissions per page, 50 when omitted, at most 200"
// @Success      200  {object}  epsubmit.SentList
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      503  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/submissions/list [get]
func (h *Handler) sent(w http.ResponseWriter, r *http.Request) {
	id, asked, ok := h.asked(w, r)
	if !ok {
		return
	}
	out, err := h.deps.Reader.List(r.Context(), id, asked)
	for i := range out.Items {
		for name, v := range out.Items[i].Answers {
			if s, isText := v.(string); isText && utf8.RuneCountInString(s) > inList {
				out.Items[i].Answers[name] = string([]rune(s)[:inList]) + "…"
			}
		}
	}
	answer(w, r, out, err)
}

// one answers a submission.
//
// @Summary      Read one submission of a form
// @Description  A submission with all its answers, its encrypted answers named, each file with whether it was deleted, and its place among the submissions the search, the time and the order of the list give: the newer and the older one, its position and the total. The position is 0 when the list does not hold it. Restricted to the automation's owner and administrators.
// @Tags         Scripts
// @Produce      json
// @Param        id          path   string  true   "Script ID"
// @Param        submission  path   string  true   "Submission ID"
// @Param        q           query  string  false  "As the list"
// @Param        f.received  query  string  false  "As the list"
// @Param        tz          query  string  false  "As the list"
// @Param        sort        query  string  false  "As the list"
// @Success      200  {object}  sentPlace
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      503  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/submissions/one/{submission} [get]
func (h *Handler) one(w http.ResponseWriter, r *http.Request) {
	id, asked, ok := h.asked(w, r)
	if !ok {
		return
	}
	item, place, err := h.deps.Reader.One(r.Context(), id, r.PathValue("submission"), asked)
	answer(w, r, sentPlace{Item: item, Place: place}, err)
}

// show answers encrypted answers.
//
// @Summary      Show encrypted answers of a submission
// @Description  Decrypts the named answers of one submission, or all its encrypted ones, and records who asked in the audit log. An answer that cannot be read is named with the reason: key_missing, or earlier_release for one an earlier release encrypted. Restricted to the automation's owner and administrators.
// @Tags         Scripts
// @Accept       json
// @Produce      json
// @Param        id          path  string       true   "Script ID"
// @Param        submission  path  string       true   "Submission ID"
// @Param        body        body  showRequest  false  "Which answers"
// @Success      200  {object}  epsubmit.Shown
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      503  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/submissions/one/{submission}/show [post]
func (h *Handler) show(w http.ResponseWriter, r *http.Request) {
	id, _, ok := h.deps.Owned(w, r)
	if !ok {
		return
	}
	var in showRequest
	if r.ContentLength != 0 && json.NewDecoder(http.MaxBytesReader(w, r.Body, maxShowBody)).Decode(&in) != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	out, err := h.deps.Reader.Show(r.Context(), id, r.PathValue("submission"), in.Names, h.deps.Viewer(r))
	answer(w, r, out, err)
}

// file answers the submissions of the list as a file.
//
// @Summary      Download what people sent with a form
// @Description  The submissions the search, the time and the order give, at most 10,000, as Excel or CSV, with the questions as people read them as its columns and times in UTC. The encrypted answers are left out unless encrypted=include, which is recorded in the audit log. In CSV an answer that starts like a formula gets an apostrophe in front. Restricted to the automation's owner and administrators.
// @Tags         Scripts
// @Produce      text/csv
// @Produce      application/vnd.openxmlformats-officedocument.spreadsheetml.sheet
// @Param        id          path   string  true   "Script ID"
// @Param        format      query  string  false  "xlsx (default) or csv"
// @Param        encrypted   query  string  false  "include to have the encrypted answers in the file"
// @Param        q           query  string  false  "As the list"
// @Param        f.received  query  string  false  "As the list"
// @Param        tz          query  string  false  "As the list"
// @Param        sort        query  string  false  "As the list"
// @Success      200  {file}    file
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      413  {object}  httpjson.ProblemDetail
// @Failure      503  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/submissions/file [get]
func (h *Handler) file(w http.ResponseWriter, r *http.Request) {
	id, asked, ok := h.asked(w, r)
	if !ok {
		return
	}
	format := r.URL.Query().Get("format")
	if format == "" {
		format = epsubmit.FormatXLSX
	}
	if format != epsubmit.FormatCSV && format != epsubmit.FormatXLSX {
		httpjson.WriteError(w, http.StatusBadRequest, "format is csv or xlsx")
		return
	}
	out, err := h.deps.Reader.SentFile(r.Context(), id, asked, epsubmit.FileWish{Format: format, Encrypted: r.URL.Query().Get("encrypted") == "include", Viewer: h.deps.Viewer(r)})
	if err != nil {
		answer(w, r, nil, err)
		return
	}
	w.Header().Set("Content-Type", out.ContentType)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": out.Name}))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(out.Data))
}

// asked is the automation of the path and what its list was asked for.
func (h *Handler) asked(w http.ResponseWriter, r *http.Request) (string, epsubmit.Asked, bool) {
	id, _, ok := h.deps.Owned(w, r)
	if !ok {
		return "", epsubmit.Asked{}, false
	}
	req, err := listquery.Read(r, sentFields)
	out := epsubmit.Asked{Words: strings.Fields(req.Query), Oldest: req.Sort != "" && !req.Desc, Page: req.Page, PerPage: req.PerPage}
	for _, v := range req.Filters[filterReceived] {
		if err != nil {
			break
		}
		var p listquery.Period
		p, err = listquery.Within(v, req.Zone, time.Now())
		out.Times = append(out.Times, p)
	}
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return "", epsubmit.Asked{}, false
	}
	return id, out, true
}

// answer writes out, or what went wrong in the reader's words.
func answer(w http.ResponseWriter, r *http.Request, out any, err error) {
	away, isAway := errors.AsType[*epsubmit.UnreachableError](err)
	switch {
	case err == nil:
		w.Header().Set("Cache-Control", "no-store")
		httpjson.WriteJSON(w, http.StatusOK, out)
		return
	case errors.Is(err, epsubmit.ErrNoForm):
		httpjson.WriteError(w, http.StatusNotFound, "The form was never published, so nobody could send it.")
		return
	case errors.Is(err, epsubmit.ErrNoSubmission):
		httpjson.WriteError(w, http.StatusNotFound, "This submission does not exist. Check the link, or it was deleted because of its age.")
		return
	case errors.Is(err, epsubmit.ErrTooLarge):
		httpjson.WriteError(w, http.StatusRequestEntityTooLarge, "The Excel file would be too large. Choose CSV, or choose fewer days in the list.")
	case isAway:
		httpjson.WriteError(w, http.StatusServiceUnavailable, fmt.Sprintf(
			"The submissions could not be read: the connection “%s” does not answer. New submissions are still accepted, and appear here later.", away.Connection))
	default:
		httpjson.WriteError(w, http.StatusInternalServerError, "The submissions could not be read. Try again.")
	}
	slog.WarnContext(r.Context(), "forms: reading what people sent failed", "error", logsan.SanitizeForLog(err.Error()))
}
