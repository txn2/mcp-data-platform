package tablepage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/platform/callnumbers"
	"github.com/txn2/mcp-data-platform/internal/platform/resultbudget"
	"github.com/txn2/mcp-data-platform/internal/platform/tablelist"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/regrecord"
	"github.com/txn2/mcp-data-platform/internal/toolrun"
)

// firstRows is how many rows the page shows.
const firstRows = 5

// The seconds a table has to answer its first rows and its number of rows,
// which reads the whole file.
const (
	rowsSeconds  = 30
	countSeconds = 15
)

// Column is a column of the rows with the type the query answered.
type Column struct {
	Name string `json:"name" example:"store"`
	Type string `json:"type" example:"varchar"`
}

// Rows are the first rows of a table.
type Rows struct {
	Columns []Column `json:"columns"`
	Rows    [][]any  `json:"rows"`
	// Total is the number of rows, absent when it could not be counted in time.
	Total *int64 `json:"total,omitempty" example:"184"`
}

// Query runs a query as the person who asks, through the query tool with every
// check it has.
type Query struct {
	Server  *mcp.Server
	Callers toolrun.Callers
}

// errPersona is a persona without the query tool or the connection.
var errPersona = errors.New("your persona cannot run queries on this connection")

type answered struct {
	Columns []Column         `json:"columns"`
	Rows    []map[string]any `json:"rows"`
	Error   struct {
		Category string `json:"category"`
		Message  string `json:"message"`
	} `json:"error"`
}

func (q Query) run(r *http.Request, connection, statement string, seconds int) (*answered, error) {
	ctx, own := resultbudget.Recorded(q.Callers.Own(r))
	session, done, err := toolrun.Open(ctx, q.Server)
	if err != nil {
		return nil, fmt.Errorf("opening a session: %w", err)
	}
	defer done()
	res, err := session.CallTool(r.Context(), &mcp.CallToolParams{Name: "trino_query", Arguments: map[string]any{
		"connection": connection, "sql": statement, "timeout_seconds": seconds,
	}})
	if err != nil {
		return nil, fmt.Errorf("running a query: %w", err)
	}
	structured := res.StructuredContent
	if _, ok := own.Blocks(); ok && !res.IsError {
		// What the tool answered, before it was cut to what an assistant reads.
		structured = own.Structured()
	}
	out := &answered{}
	raw, err := json.Marshal(structured)
	if err == nil {
		err = json.Unmarshal(raw, out)
	}
	switch {
	case callnumbers.ReasonOf(out.Error.Category) == "persona":
		return nil, errPersona
	case res.IsError:
		return nil, errors.New("the query was refused: " + out.Error.Message)
	case err != nil:
		return nil, fmt.Errorf("reading the answer of a query: %w", err)
	}
	return out, nil
}

func (q Query) first(r *http.Request, t *tablelist.Row, from string, known *int64) (*Rows, error) {
	g, ctx := errgroup.WithContext(r.Context())
	r = r.WithContext(ctx)
	out := &Rows{Columns: []Column{}, Rows: [][]any{}, Total: known}
	g.Go(func() error {
		got, err := q.run(r, t.Connection, fmt.Sprintf("SELECT * FROM %s LIMIT %d", from, firstRows), rowsSeconds)
		if err != nil {
			return err
		}
		out.Columns = append(out.Columns, got.Columns...)
		for _, row := range got.Rows {
			values := make([]any, len(got.Columns))
			for i, c := range got.Columns {
				values[i] = row[c.Name]
			}
			out.Rows = append(out.Rows, values)
		}
		return nil
	})
	if known == nil {
		g.Go(func() error {
			// Without the number the rows are still worth showing.
			out.Total, _ = q.count(r, t.Connection, from)
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading the first rows: %w", err)
	}
	return out, nil
}

func (q Query) count(r *http.Request, connection, from string) (*int64, error) {
	got, err := q.run(r, connection, "SELECT count(*) AS n FROM "+from, countSeconds)
	if err != nil {
		return nil, err
	}
	if len(got.Rows) != 1 {
		return nil, errors.New("a count answered no row")
	}
	n, ok := got.Rows[0]["n"].(float64)
	if !ok {
		return nil, errors.New("a count answered no number")
	}
	total := int64(n)
	return &total, nil
}

// rows handles GET /api/v1/tables/{regID}/rows.
//
// @Summary      Get the first rows of a scratch table
// @Description  The first five rows and the number of rows (#3432), read by the query tool as the caller and recorded like every query. total is absent when the table could not be counted in time.
// @Tags         Tables
// @Produce      json
// @Param        regID  path  string  true  "Table ID"
// @Success      200  {object}  Rows
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      503  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /tables/{regID}/rows [get]
func (a *api) rows(w http.ResponseWriter, r *http.Request) {
	v, ok := a.viewer(w, r)
	if !ok {
		return
	}
	t, err := a.Store.Row(r.Context(), v, r.PathValue("regID"))
	if err != nil {
		failed(w, "reading a scratch table", err)
		return
	}
	reg, err := a.Store.Registrations.Get(r.Context(), t.ID)
	if err != nil {
		failed(w, "reading a scratch table", err)
		return
	}
	if !reg.Created() {
		httpjson.WriteError(w, http.StatusConflict, "The table has not been created yet.")
		return
	}
	var known *int64
	if reg.ConvertedKey != "" {
		known = &reg.Rows
	}
	from := regrecord.QuoteIdentifier(reg.Catalog) + "." + regrecord.QuoteIdentifier(reg.Schema) + "." + regrecord.QuoteIdentifier(reg.Table)
	out, err := a.Query.first(r, t, from, known)
	switch {
	case errors.Is(err, errPersona):
		httpjson.WriteError(w, http.StatusForbidden, "Your persona does not allow queries on this connection.")
	case errors.Is(r.Context().Err(), context.Canceled):
	case err != nil:
		logged("reading the rows of a scratch table", err)
		httpjson.WriteError(w, http.StatusServiceUnavailable, "The rows could not be loaded.")
	default:
		httpjson.WriteJSON(w, http.StatusOK, out)
	}
}
