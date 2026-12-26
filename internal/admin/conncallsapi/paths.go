package conncallsapi

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/apireadop"
	"github.com/txn2/mcp-data-platform/internal/cfgmap"
	"github.com/txn2/mcp-data-platform/internal/conncalls"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/pathtemplate"
)

// Paths are the paths of an API that people changed something with, and the
// ones marked as only reading.
type Paths struct {
	// Items are the paths called with POST, PUT, PATCH or DELETE, the most
	// called first, at most 200. More says that there were others.
	Items []Path `json:"items"`
	More  bool   `json:"more"`
	// Marks are the operations marked as only reading.
	Marks []Mark `json:"marks"`
	Looked
}

// Path is one path with its calls. A path the description knows is given as it
// is written there, /orders/{id}; another one as it was called.
type Path struct {
	Method    string `json:"method" example:"POST"`
	Path      string `json:"path" example:"/orders/search"`
	Calls     int    `json:"calls" example:"214"`
	Described bool   `json:"described"`
	// Marked is that a mark covers it already.
	Marked bool `json:"marked"`
}

// Mark is an operation marked as only reading, with the calls it covered.
type Mark struct {
	apireadop.Operation
	Calls int `json:"calls" example:"9"`
	// Gone is a mark of an operation that the description does not have. It is
	// false when the connection has no description.
	Gone bool `json:"gone"`
}

const pathsNamed = 200

// paths handles GET /api/v1/admin/connections/{kind}/{name}/calls/paths.
//
// @Summary      List the paths of an API that were called
// @Description  For the operations of an API that only read (#3462): the paths that were called with POST, PUT, PATCH or DELETE in the last days with the number of calls, and each marked operation with the calls it covered and whether the API description still has it.
// @Tags         Connections
// @Produce      json
// @Param        kind  path   string  true   "api"
// @Param        name  path   string  true   "Name of the connection"
// @Param        days  query  int     false  "Days back, 30 without it, at most 90"
// @Success      200  {object}  Paths
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connections/{kind}/{name}/calls/paths [get]
func (a *api) paths(w http.ResponseWriter, r *http.Request) {
	if r.PathValue("kind") != "api" || a.Template == nil || a.Marks == nil {
		httpjson.WriteError(w, http.StatusNotFound, "Only a connection of the kind API has paths.")
		return
	}
	days, err := daysOf(r, pathDays)
	if err != nil {
		listanswer.Failed(w, r, what, err)
		return
	}
	connection := a.connection(r)
	marks, err := a.Marks.List(r.Context(), connection)
	if err != nil {
		listanswer.Failed(w, r, what, err)
		return
	}
	p := &pathCount{api: a, connection: connection, calls: map[Path]int{}, seen: map[[2]string]string{}}
	looked, err := a.each(r, days, p.add)
	if err != nil {
		listanswer.Failed(w, r, what, err)
		return
	}
	out := p.answer(r.Context(), marks)
	out.Looked = looked
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// pathCount counts calls by path.
type pathCount struct {
	*api
	connection string
	calls      map[Path]int
	// seen is the template of a method and a path, so that a path called
	// often is looked up once.
	seen map[[2]string]string
}

// seenMost bounds the paths kept in seen.
const seenMost = 5000

func (p *pathCount) add(ctx context.Context, c conncalls.Call) {
	method := strings.ToUpper(cfgmap.String(c.Args, "method"))
	path := pathtemplate.StripQuery(cfgmap.String(c.Args, "path"))
	if path == "" && p.Shapes != nil {
		s := p.shape(ctx, p.connection, c)
		method, path = strings.ToUpper(s.Method), s.Path
	}
	if !slices.Contains(apireadop.Methods(), method) || !strings.HasPrefix(path, "/") {
		return
	}
	if tpl := p.template(ctx, method, path); tpl != "" {
		p.calls[Path{Method: method, Path: tpl, Described: true}]++
		return
	}
	p.calls[Path{Method: method, Path: path}]++
}

func (p *pathCount) template(ctx context.Context, method, path string) string {
	key := [2]string{method, path}
	tpl, ok := p.seen[key]
	if !ok {
		tpl = p.Template(ctx, p.connection, method, path)
		if len(p.seen) < seenMost {
			p.seen[key] = tpl
		}
	}
	return tpl
}

func (p *pathCount) answer(ctx context.Context, marks []apireadop.Operation) Paths {
	out := Paths{Items: make([]Path, 0, len(p.calls)), Marks: make([]Mark, len(marks))}
	described := p.Described != nil && p.Described(ctx, p.connection)
	for i, m := range marks {
		out.Marks[i] = Mark{Operation: m, Gone: described && p.template(ctx, m.Method, m.Path) == ""}
	}
	for path, n := range p.calls {
		path.Calls = n
		for i := range out.Marks {
			if covers(out.Marks[i].Operation, path) {
				out.Marks[i].Calls += n
				path.Marked = true
			}
		}
		out.Items = append(out.Items, path)
	}
	slices.SortFunc(out.Items, func(x, y Path) int {
		return cmp.Or(cmp.Compare(y.Calls, x.Calls), cmp.Compare(x.Path, y.Path), cmp.Compare(x.Method, y.Method))
	})
	if len(out.Items) > pathsNamed {
		out.Items, out.More = out.Items[:pathsNamed], true
	}
	return out
}

// covers is the rule of apireadop.Store.Reads for a path that was counted: a
// mark with a placeholder covers a path only when the description does not have
// them as two operations.
func covers(m apireadop.Operation, p Path) bool {
	if m.Method != p.Method {
		return false
	}
	return m.Path == p.Path || (!p.Described && pathtemplate.CountPlaceholders(m.Path) > 0 && pathtemplate.Match(p.Path, m.Path))
}
