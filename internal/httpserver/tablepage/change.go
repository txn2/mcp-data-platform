package tablepage

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/httpserver/tablehttp"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/tablelist"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/fileread"
)

func logged(doing string, err error) {
	slog.Warn(doing+" failed", "error", logsan.SanitizeForLog(err.Error()))
}

// Update is a request to make a table again from the newest version.
type Update struct {
	// Correct saves a corrected version of a file that cannot be read as it
	// is, and does so for later versions too.
	Correct bool `json:"correct_file"`
}

// Change is what a person changes of a table. A field that is left out stays.
type Change struct {
	// Follow is whether the table moves to each new version of its file.
	// Turned on, it moves to the newest at once.
	Follow *bool `json:"follows,omitempty"`
	// Correct is whether a new version that cannot be read is corrected.
	Correct *bool `json:"corrects_file,omitempty"`
	// Header is whether the first line of a CSV file has the names.
	Header *bool `json:"header_line,omitempty"`
	// Columns are all columns in the order of the file. An empty list goes
	// back to the names of the file and text.
	Columns *[]tableregister.Column `json:"columns,omitempty"`
}

// remakes is whether the change needs the table made again.
func (c Change) remakes(t *tablelist.Row) bool {
	behind := t.Version < t.NewestVersion
	return c.Header != nil || c.Columns != nil || c.Follow != nil && *c.Follow && behind
}

func (c Change) read() tableregister.Change {
	out := tableregister.Change{Follow: c.Follow, Repair: c.Correct, Header: c.Header}
	if c.Columns != nil {
		out.Columns = append([]tableregister.Column{}, *c.Columns...)
	}
	return out
}

// changeable is the table of the request when the caller may change it and
// nobody did since they opened it; otherwise the refusal is answered.
func (a *api) changeable(w http.ResponseWriter, r *http.Request) (tablelist.Viewer, *tablelist.Row, *tableregister.Registration) {
	v, ok := a.viewer(w, r)
	if !ok {
		return v, nil, nil
	}
	t, err := a.Store.Row(r.Context(), v, r.PathValue("regID"))
	if err != nil {
		failed(w, "reading a scratch table", err)
		return v, nil, nil
	}
	if t.Source.Kind == tableregister.KindWebhook {
		httpjson.WriteError(w, http.StatusConflict, "This table belongs to a webhook. It is changed and removed with the webhook.")
		return v, nil, nil
	}
	if !t.MayChange {
		httpjson.WriteError(w, http.StatusForbidden, "Only the person who made this table and administrators can change it.")
		return v, nil, nil
	}
	reg, err := a.Store.Registrations.Get(r.Context(), t.ID)
	if err != nil {
		failed(w, "reading a scratch table", err)
		return v, nil, nil
	}
	if basedon.Write(w, basedon.Check(r.Context(), strconv.Itoa(reg.Revision), reg.ChangedBy, reg.ChangedAt)) {
		return v, nil, nil
	}
	return v, t, reg
}

// remake makes the table again and says whether it, or its conversion, began.
func (a *api) remake(w http.ResponseWriter, r *http.Request, c tableregister.Caller, t *tablelist.Row, ch tableregister.Change) bool {
	if t.Source.Missing {
		httpjson.WriteError(w, http.StatusConflict, "The file of this table was deleted.")
		return false
	}
	src, ok := a.file(r, c, t.Source.Kind, t.Source.ID)
	if !ok {
		httpjson.WriteError(w, http.StatusForbidden, "You cannot change the file of this table.")
		return false
	}
	if _, err := a.Tables.Remake(r.Context(), c, t.ID, src, ch); err != nil {
		refused(w, "making a scratch table again", err)
		return false
	}
	return true
}

// Refusal names the place in the file a table could not be made for.
type Refusal struct {
	httpjson.ProblemDetail
	Line   int    `json:"line" example:"7"`
	Column string `json:"column,omitempty" example:"opened"`
}

func refused(w http.ResponseWriter, doing string, err error) {
	line, column := tableregister.PlaceOf(err)
	if line == 0 && column == "" || errors.Is(err, tableregister.ErrNeedsRepair) {
		tablehttp.Refuse(w, doing, err)
		return
	}
	httpjson.WriteProblem(w, http.StatusConflict, Refusal{
		ProblemDetail: httpjson.Problem(http.StatusConflict, err.Error()), Line: line, Column: column,
	})
}

// update handles POST /api/v1/tables/{regID}/update.
//
// @Summary      Update a scratch table to the newest version of its file
// @Description  Makes the table again from the newest version, with the name, the columns and the maker it has (#3430, #3432). Until the new table is ready the one before serves, and a failure leaves it. A file that cannot be read as it is answers 409 of the type csv-needs-repair; with correct_file it is corrected and saved as a new version. A table that is converted first answers with the state updating.
// @Tags         Tables
// @Accept       json
// @Produce      json
// @Param        regID     path    string  true   "Table ID"
// @Param        If-Match  header  string  false  "base_version the page was opened with"
// @Param        body      body    Update  false  "Whether to correct the file"
// @Success      200  {object}  tablelist.Detail
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  Refusal
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /tables/{regID}/update [post]
func (a *api) update(w http.ResponseWriter, r *http.Request) {
	var in Update
	if r.ContentLength != 0 {
		if err := httpjson.DecodeBody(w, r, &in, httpjson.MaxBody); err != nil {
			httpjson.WriteError(w, http.StatusBadRequest, "The request is not valid JSON.")
			return
		}
	}
	v, t, _ := a.changeable(w, r)
	if t == nil {
		return
	}
	ch := tableregister.Change{}
	if in.Correct {
		ch.Repair = &in.Correct
	}
	if !a.remake(w, r, v.Caller, t, ch) {
		return
	}
	a.answer(w, r, v)
}

// change handles PATCH /api/v1/tables/{regID}.
//
// @Summary      Change a scratch table
// @Description  Changes what the table does when its file changes, and the names and types of its columns (#3432). New columns make the table again from the file, which is not changed: a value that does not fit answers 409 with its line and column, and the table keeps its old columns. A table that is converted first answers with the state updating, and has its old columns until that is done.
// @Tags         Tables
// @Accept       json
// @Produce      json
// @Param        regID     path    string  true   "Table ID"
// @Param        If-Match  header  string  false  "base_version the page was opened with"
// @Param        body      body    Change  true   "What changes"
// @Success      200  {object}  tablelist.Detail
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  Refusal
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /tables/{regID} [patch]
func (a *api) change(w http.ResponseWriter, r *http.Request) {
	var in Change
	if err := httpjson.DecodeBody(w, r, &in, httpjson.MaxBody); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "The request is not valid JSON.")
		return
	}
	v, t, reg := a.changeable(w, r)
	if t == nil {
		return
	}
	if (in.Columns != nil || in.Header != nil) && !a.isCSV(r, v.Caller, t) {
		httpjson.WriteError(w, http.StatusConflict, "Names and types can be set for CSV files only. The other formats carry their own.")
		return
	}
	// One write records all of it, so a part never stands without the rest.
	switch {
	case in.remakes(t):
		if !a.remake(w, r, v.Caller, t, in.read()) {
			return
		}
	case in.follows():
		if err := a.Tables.SetFollow(r.Context(), v.Caller, t.ID, in.following(reg)); err != nil {
			refused(w, "changing a scratch table", err)
			return
		}
	}
	a.answer(w, r, v)
}

// follows is whether it says what happens when the file changes.
func (c Change) follows() bool { return c.Follow != nil || c.Correct != nil }

// following is what the table does from now on when its file changes: what was
// asked, and the rest as it is.
func (c Change) following(reg *tableregister.Registration) tableregister.FollowChoice {
	out := tableregister.FollowChoice{Follow: reg.Follow, Repair: reg.Repair}
	if c.Follow != nil {
		out.Follow = *c.Follow
	}
	if c.Correct != nil {
		out.Repair = *c.Correct
	}
	return out
}

// isCSV is whether the file of a table is a CSV. A file that is gone is
// refused by what follows.
func (a *api) isCSV(r *http.Request, c tableregister.Caller, t *tablelist.Row) bool {
	src, ok := a.file(r, c, t.Source.Kind, t.Source.ID)
	return !ok || fileread.FormatOf(src.ContentType, src.HeadKey) == tableregister.FormatCSV
}

// Removed is the answer of removing a table.
type Removed struct {
	ID string `json:"id" example:"reg_0a4f"`
	// Left is a table the connection did not delete. It is no longer in the
	// list, and an administrator finds it on Reconcile.
	Left bool `json:"left"`
}

// remove handles DELETE /api/v1/tables/{regID}.
//
// @Summary      Remove a scratch table
// @Description  Deletes the table; its file stays as it is (#3430, #3432). The person who made the table and administrators can, also when the file is gone.
// @Tags         Tables
// @Produce      json
// @Param        regID     path    string  true   "Table ID"
// @Param        If-Match  header  string  false  "base_version the page was opened with"
// @Success      200  {object}  Removed
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /tables/{regID} [delete]
func (a *api) remove(w http.ResponseWriter, r *http.Request) {
	v, t, _ := a.changeable(w, r)
	if t == nil {
		return
	}
	left, err := a.Tables.Remove(r.Context(), v.Caller, t.ID, "portal")
	if err != nil {
		refused(w, "removing a scratch table", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, Removed{ID: t.ID, Left: left})
}
