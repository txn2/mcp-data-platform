package viewsapi

import (
	"cmp"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/views"
)

// Row is a view in the list.
type Row struct {
	views.View
	Mine    bool `json:"mine"`
	Starred bool `json:"starred"`
	// SharedWith is who else the view is for, on the caller's own views.
	SharedWith *SharedWith `json:"shared_with,omitempty"`
	// owner is the name the pages show of the owner.
	owner string
}

// SharedWith counts a view's audiences.
type SharedWith struct {
	People   int  `json:"people" example:"3"`
	Personas int  `json:"personas" example:"1"`
	Everyone bool `json:"everyone"`
}

// Page is a page of the list of views.
type Page struct {
	Items []Row `json:"items"`
	listquery.Counts
}

const yes = "yes"

// listed is the list of a person's views (#3358).
var listed = listquery.Memory[Row]{
	Text:   func(r Row) []string { return []string{r.Name, r.Description} },
	Owners: func(r Row) []listquery.Owner { return []listquery.Owner{{Address: r.OwnerEmail, Name: r.owner}} },
	Name:   func(r Row) []string { return []string{r.Name} },
	Filters: map[string]func(Row) []string{
		"scope": func(r Row) []string {
			if r.Mine {
				return []string{"mine"}
			}
			return []string{"shared"}
		},
		"starred": func(r Row) []string {
			if r.Starred {
				return []string{yes}
			}
			return nil
		},
		"owner":  func(r Row) []string { return []string{strings.ToLower(r.OwnerEmail)} },
		"layout": func(r Row) []string { return []string{string(r.Layout)} },
	},
	Times: map[string]func(Row) time.Time{"updated": func(r Row) time.Time { return r.UpdatedAt }},
	Sorts: map[string]func(a, b Row) int{
		"name":    byName,
		"owner":   func(a, b Row) int { return cmp.Compare(strings.ToLower(a.owner), strings.ToLower(b.owner)) },
		"updated": func(a, b Row) int { return a.UpdatedAt.Compare(b.UpdatedAt) },
		"created": func(a, b Row) int { return a.CreatedAt.Compare(b.CreatedAt) },
	},
	Default: func(a, b Row) int { return cmp.Or(b.UpdatedAt.Compare(a.UpdatedAt), cmp.Compare(a.ID, b.ID)) },
}

func byName(a, b Row) int {
	return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
}

// page handles GET /api/v1/portal/views/list.
//
// @Summary      List saved views with filters and counts
// @Description  The caller's views and the ones shared with them, a page at a time (#3358). list on each view is the request for GET /portal/assets/list it stands for, with the names of the collections and projects in it; a collection the caller cannot open is counted in hidden_collections and not named. shared_with counts the audiences of the caller's own views.
// @Tags         Views
// @Produce      json
// @Param        q          query  string    false  "Words in the name, the purpose or the owner"
// @Param        f.scope    query  []string  false  "mine, shared"  collectionFormat(multi)
// @Param        f.starred  query  string    false  "yes"
// @Param        f.owner    query  []string  false  "Owner addresses"  collectionFormat(multi)
// @Param        f.layout   query  []string  false  "grid, table, board_status, board_tag"  collectionFormat(multi)
// @Param        f.updated  query  []string  false  "7d, 30d or days such as 2026-12-01..2026-12-05"  collectionFormat(multi)
// @Param        sort       query  string    false  "name, owner, updated or created; a leading minus turns it around"
// @Param        page       query  int       false  "Page, from 1"
// @Param        per_page   query  int       false  "Views a page, at most 200 (default 50)"
// @Param        tz         query  string    false  "The time zone days are in"
// @Success      200  {object}  Page
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/views/list [get]
func (a *API) page(w http.ResponseWriter, r *http.Request) {
	user, reach, ok := a.caller(w, r)
	if !ok {
		return
	}
	req, err := listquery.Read(r, listed.Fields())
	if refused, ok := errors.AsType[*listquery.RefusedError](err); ok {
		httpjson.WriteError(w, http.StatusBadRequest, refused.Msg)
		return
	}
	all, err := a.cfg.Store.List(r.Context(), reach)
	if err != nil {
		fail(w, r, errRead, err)
		return
	}
	stars, err := a.cfg.Stars(r.Context(), user)
	if err != nil {
		fail(w, r, errRead, err)
		return
	}
	names, err := a.cfg.Store.OwnerNames(r.Context(), all)
	if err != nil {
		fail(w, r, errRead, err)
		return
	}
	rows := make([]Row, len(all))
	for i, v := range all {
		rows[i] = Row{View: v, Mine: v.Permission == views.PermissionOwner, Starred: stars[v.ID], owner: names[v.OwnerEmail]}
		if rows[i].Mine {
			rows[i].SharedWith = audiences(v.Shares)
		}
	}
	var out Page
	out.Items, out.Counts = listed.Of(rows, req)
	shown := make([]*views.View, len(out.Items))
	for i := range out.Items {
		shown[i] = &out.Items[i].View
	}
	if err := a.asList(r.Context(), reach, shown...); err != nil {
		fail(w, r, errRead, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func audiences(shares []views.Share) *SharedWith {
	out := &SharedWith{}
	for _, s := range shares {
		switch {
		case s.Everyone:
			out.Everyone = true
		case s.SharedWithPersona != "":
			out.Personas++
		default:
			out.People++
		}
	}
	return out
}
