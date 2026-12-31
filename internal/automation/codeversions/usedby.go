package codeversions

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	sq "github.com/Masterminds/squirrel"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
)

// User is one automation that loads the library.
type User struct {
	Named
	Owner string `json:"owner" example:"priya@example.com"`
	// Library is that it is a library too.
	Library bool `json:"library,omitempty"`
	// Version is the version it loads, and Older that there is a newer one.
	Version int  `json:"version" example:"11"`
	Older   bool `json:"older"`
}

// Users is a page of the automations that load a library.
type Users struct {
	Items []User `json:"items"`
	listquery.Counts
	// Line is the line that loads the newest version, with all its functions,
	// to copy into the code of an automation.
	Line string `json:"line" example:"load(\"lib:dates@12\", \"is_holiday\")"`
	// Libraries is how many of all are libraries.
	Libraries int `json:"libraries" example:"1"`
}

const showOlder = "older"

func usersQuery(au *automation) listquery.SQL {
	const person = "(SELECT u.first_name || ' ' || u.last_name FROM users u WHERE u.email = lower(s.owner_email))"
	return listquery.SQL{
		From:  "scripts lib JOIN scripts s ON TRUE CROSS JOIN LATERAL (SELECT DISTINCT split_part(l, '@', 2)::int AS version FROM unnest(s.library_loads) l WHERE split_part(l, '@', 1) = lib.name) u",
		Reach: sq.Expr("lib.id = ?::uuid", au.id),
		Search: func(text string) sq.Sqlizer {
			return listquery.Owned(text, []listquery.Owner{{Address: "s.owner_email", Name: person}}, "s.display_name", "s.name")
		},
		Named: []string{"s.display_name", "s.name"},
		Filters: map[string]listquery.Filter{"show": {Fixed: []string{showOlder}, Match: func(v []string) (sq.Sqlizer, error) {
			for _, one := range v {
				if one != showOlder {
					return nil, &listquery.RefusedError{Msg: "show is older"}
				}
			}
			return sq.Expr("u.version < ?::bigint", au.version), nil
		}}},
		Sorts: map[string]string{
			"version": "u.version", "name": "lower(COALESCE(NULLIF(s.display_name, ''), s.name))",
			"owner": "lower(COALESCE(NULLIF(trim(" + person + "), ''), s.owner_email))",
		},
		Default: "u.version, lower(COALESCE(NULLIF(s.display_name, ''), s.name))", Tie: "s.id",
	}
}

// usedBy answers who loads the library.
//
// @Summary      List the automations that use a library
// @Description  A page of the automations whose saved code loads this library, the ones with an older version first, and the line that loads its newest version. q searches the name and the owner. f.show=older leaves the ones that load an older version. sort: version, name, owner, with - for descending. An automation that is no library has none.
// @Tags         Scripts
// @Produce      json
// @Param        id        path   string  true   "Script ID"
// @Param        q         query  string  false  "Search words"
// @Param        sort      query  string  false  "Order, such as name"
// @Param        page      query  int     false  "Page, from 1"
// @Param        per_page  query  int     false  "Items on a page (50, at most 200)"
// @Success      200  {object}  Users
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/used-by/list [get]
func (a *api) usedBy(w http.ResponseWriter, r *http.Request, au *automation) {
	query := usersQuery(au)
	req, err := listquery.Read(r, query.Fields())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := Users{Items: []User{}, Line: loadLine(au)}
	if !au.library {
		out.Page, out.PerPage, out.Filters = req.Page, req.PerPage, map[string][]listquery.Value{}
		httpjson.WriteJSON(w, http.StatusOK, out)
		return
	}
	g, ctx := errgroup.WithContext(r.Context())
	g.Go(func() (err error) { out.Counts, err = query.Count(ctx, a.DB, req); return err })
	g.Go(func() error { return a.users(ctx, au, query, req, &out) })
	g.Go(func() error {
		err := a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM scripts s WHERE s.library
			AND EXISTS (SELECT 1 FROM unnest(s.library_loads) l WHERE split_part(l, '@', 1) = $1)`, au.name).Scan(&out.Libraries)
		if err != nil {
			return fmt.Errorf("counting the libraries: %w", err)
		}
		return nil
	})
	if err := g.Wait(); err != nil {
		a.fail(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func (a *api) users(ctx context.Context, au *automation, query listquery.SQL, req listquery.Request, out *Users) error {
	q, err := query.Rows(req, "s.id::text", "s.name", "s.display_name", "s.owner_email", "s.library", "u.version")
	if err != nil {
		return fmt.Errorf("asking who loads the library: %w", err)
	}
	err = query.Read(ctx, a.DB, q, func(rows *sql.Rows) error {
		var u User
		if err := rows.Scan(&u.ID, &u.Name, &u.DisplayName, &u.Owner, &u.Library, &u.Version); err != nil {
			return fmt.Errorf("one that loads the library: %w", err)
		}
		u.Older = u.Version < au.version
		out.Items = append(out.Items, u)
		return nil
	})
	if err != nil {
		return fmt.Errorf("reading who loads the library: %w", err)
	}
	return nil
}

// loadLine is the line that loads the library's newest version.
func loadLine(au *automation) string {
	functions := offered(au.source)
	if !au.library || len(functions) == 0 {
		return ""
	}
	for i, name := range functions {
		functions[i] = strconv.Quote(name)
	}
	return fmt.Sprintf("load(%q, %s)", fmt.Sprintf("lib:%s@%d", au.name, au.version), strings.Join(functions, ", "))
}
