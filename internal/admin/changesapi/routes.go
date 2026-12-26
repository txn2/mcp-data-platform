package changesapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/txn2/mcp-data-platform/internal/configlog/changewords"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/logsan"
)

// ChangeList is a page of the Change Log.
type ChangeList struct {
	Items []Change `json:"items"`
	listquery.Counts
	// Recorded is false on a server without a database, which records nothing.
	Recorded bool `json:"recorded"`
}

// Text is a text before and after a change.
type Text struct {
	// Before is missing when the original was in use, or when the log has no
	// earlier entry.
	Before *string `json:"before,omitempty"`
	// After is missing when the change brought the original back.
	After *string `json:"after,omitempty"`
}

// ToolsMoved is what a change of the hidden tools did. A name may be a pattern
// such as crm__delete_*.
type ToolsMoved struct {
	Hidden []string `json:"hidden"`
	Shown  []string `json:"shown"`
	// All are the tools hidden after it.
	All []string `json:"all"`
}

// Use is an earlier text that can be used again: Value goes to PUT
// /admin/config/entries/{Key}, with Version in If-Match.
type Use struct {
	Key   string `json:"key" example:"server.agent_instructions"`
	Value string `json:"value"`
	// At is when the text was written.
	At      time.Time `json:"at"`
	Version string    `json:"version" example:"412"`
	// Now is the text in use, missing when it is the original.
	Now *string `json:"now,omitempty"`
}

// Detail is one change with what it did.
type Detail struct {
	Change
	// First is whether the log has nothing earlier about the thing.
	First bool        `json:"first"`
	Text  *Text       `json:"text,omitempty"`
	Tools *ToolsMoved `json:"tools,omitempty"`
	// Use is the text that a page offers to use again: this one, or for the
	// newest change the one before it.
	Use   *Use            `json:"use,omitempty"`
	Place listquery.Place `json:"place"`
}

// Register mounts the routes of the Change Log's page, behind auth. A
// nil DB answers an empty log that says nothing is recorded.
func Register(mux *http.ServeMux, auth func(http.Handler) http.Handler, c *Changes) {
	mux.Handle("GET /api/v1/admin/config/changes/list", auth(listChanges(c)))
	mux.Handle("GET /api/v1/admin/config/changes/{id}", auth(getChange(c)))
}

// listChanges handles GET /api/v1/admin/config/changes/list.
//
// @Summary      List what administrators changed
// @Description  A page of the Change Log in the words of the pages: who changed a setting, a connection, a persona, a tool's description, the hidden tools, the agent instructions or the description, when, and in a few words what it did. Search looks in the name, the person, the changed fields and the texts. The filters are at (1h, 24h, 7d, 30d, days such as 2026-12-01..2026-12-05, or exact times such as 2026-12-24T14:00:00Z..2026-12-24T15:00:00Z), kind, what, by and act (created, changed, deleted, original). A change of a setting, a connection or a persona names its fields and never a value.
// @Tags         Config
// @Produce      json
// @Param        q         query  string  false  "Words to look for"
// @Param        f.at      query  []string  false  "When"  collectionFormat(multi)
// @Param        f.kind    query  []string  false  "Kind"  collectionFormat(multi)
// @Param        f.what    query  []string  false  "What was changed, as thing of a row"  collectionFormat(multi)
// @Param        f.by      query  []string  false  "Address of the person"  collectionFormat(multi)
// @Param        f.act     query  []string  false  "What was done"  collectionFormat(multi)
// @Param        sort      query  string  false  "at, by or kind, with a leading minus for the other direction"
// @Param        tz        query  string  false  "Time zone the days are in"
// @Param        page      query  int     false  "Page, from 1"
// @Param        per_page  query  int     false  "Rows on a page (default 50, max 200)"
// @Success      200  {object}  ChangeList
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/config/changes/list [get]
func listChanges(c *Changes) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, err := listquery.Read(r, logQuery(nil).Fields())
		if err != nil {
			listanswer.Failed(w, r, "the Change Log", err)
			return
		}
		if c.DB == nil {
			httpjson.WriteJSON(w, http.StatusOK, ChangeList{
				Items: []Change{}, Filters: map[string][]listquery.Value{}, Page: req.Page, PerPage: req.PerPage,
			})
			return
		}
		items, counts, err := c.List(r.Context(), req)
		if err != nil {
			listanswer.Failed(w, r, "the Change Log", err)
			return
		}
		httpjson.WriteJSON(w, http.StatusOK, ChangeList{Items: items, Counts: counts, Recorded: true})
	}
}

// getChange handles GET /api/v1/admin/config/changes/{id}.
//
// @Summary      Get one change
// @Description  One entry of the Change Log with what it did: the text before and after, or the tools it hid and showed again, and an earlier text that can be used again with PUT /admin/config/entries/{key}. A change of a setting, a connection or a persona names its fields only. With the list's own q, f.* and sort, place says where the change stands in that list and which come before and after it.
// @Tags         Config
// @Produce      json
// @Param        id  path  int  true  "Id of the change"
// @Success      200  {object}  Detail
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/config/changes/{id} [get]
func getChange(c *Changes) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, err := listquery.Read(r, logQuery(nil).Fields())
		if err != nil {
			listanswer.Failed(w, r, "the Change Log", err)
			return
		}
		id, err := strconv.ParseInt(r.PathValue("id"), decimal, int64Bits)
		if err != nil || c.DB == nil {
			httpjson.WriteError(w, http.StatusNotFound, "There is no change with this address.")
			return
		}
		one, err := c.One(r.Context(), id)
		if errors.Is(err, errNoChange) {
			httpjson.WriteError(w, http.StatusNotFound, "There is no change with this address.")
			return
		}
		if err != nil {
			listanswer.Failed(w, r, "this change", err)
			return
		}
		// The change can be read without its place in the list.
		if one.Place, err = logQuery(c.Titles(r.Context())).Place(r.Context(), c.DB, req, "c.id", strconv.FormatInt(id, decimal)); err != nil {
			slog.WarnContext(r.Context(), "change log: finding a change in its list failed", "error", logsan.SanitizeForLog(err.Error()))
		}
		httpjson.WriteJSON(w, http.StatusOK, one)
	}
}

// One is one change with what it did.
func (c *Changes) One(ctx context.Context, id int64) (Detail, error) {
	found, err := c.read(ctx, []int64{id}, c.Titles(ctx))
	if err != nil {
		return Detail{}, fmt.Errorf("reading a change: %w", err)
	}
	if len(found) == 0 {
		return Detail{}, errNoChange
	}
	one := found[0]
	out := Detail{Change: one, First: !one.hasBefore, Use: one.use()}
	switch {
	case !changewords.HoldsText(one.Kind):
	case one.Kind == changewords.HiddenTools:
		hidden, shown := toolsMoved(one.before, one.value)
		out.Tools = &ToolsMoved{Hidden: hidden, Shown: shown, All: toolList(one.value)}
	default:
		out.Text = &Text{Before: one.before, After: one.value}
	}
	return out, nil
}

// use is the text of this entry when a newer one is in use, or the one before
// it when this is the newest; nothing when that was the original.
func (o *Change) use() *Use {
	text, at := o.value, o.At
	if o.Newest && o.beforeAt != nil {
		text, at = o.before, *o.beforeAt
	} else if o.Newest {
		text = nil
	}
	if !changewords.HoldsText(o.Kind) || text == nil {
		return nil
	}
	return &Use{Key: o.key, Value: *text, At: at, Version: strconv.FormatInt(o.newestID, decimal), Now: o.newestHolding}
}
