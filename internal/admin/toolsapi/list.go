package toolsapi

import (
	"cmp"
	"net/http"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/toolkind"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// List is a page of the tools.
type List struct {
	Items []Tool `json:"items"`
	listquery.Counts
	// Counted is false where calls are not recorded: the numbers of calls are
	// then not known.
	Counted bool `json:"counted"`
	// ReadOnly is a server whose configuration file decides what is hidden and
	// how a tool is described.
	ReadOnly bool `json:"read_only"`
	// PersonasTotal is how many personas there are.
	PersonasTotal int `json:"personas_total" example:"5"`
}

// The values of filters that are not a name.
const (
	noPersona     = "-"
	connNone      = "-"
	connChosen    = "*"
	usedYes       = "called"
	usedNo        = "not_called"
	filterPersona = "persona"
	filterEffect  = "effect"
	filterKind    = "kind"
	filterConn    = "conn"
)

var statusWords = map[string]string{statusShown: "Shown", statusHidden: "Hidden", statusFailing: "Frequent errors", statusChanged: "Description changed here"}

var effectWords = map[string]string{
	effectReads: "Read-only", effectAdds: "Adds", effectChanges: "Can change or delete", effectUnstated: "Not stated",
}

var effectOrder = []string{effectReads, effectAdds, effectChanges, effectUnstated}

func labelOf(words map[string]string) func(string) string {
	return func(value string) string { return words[value] }
}

// statusOrder is Shown, Hidden, Fails often.
func statusOrder(t Tool) int {
	switch {
	case t.Hidden != nil:
		return 1
	case t.FailsOften:
		return 2
	default:
		return 0
	}
}

func connectionOf(t Tool) string {
	switch {
	case t.Connection != "":
		return t.Connection
	case t.Chosen:
		return connChosen
	default:
		return connNone
	}
}

func connectionName(value string) string {
	switch value {
	case connChosen:
		return "Chosen in each call"
	case connNone:
		return "None"
	default:
		return value
	}
}

func by[V cmp.Ordered](of func(Tool) V) func(a, b Tool) int {
	return func(a, b Tool) int { return cmp.Compare(of(a), of(b)) }
}

func tools(personas []*persona.Persona) listquery.Memory[Tool] {
	return listquery.Memory[Tool]{
		Text: func(t Tool) []string {
			return []string{t.Title, t.Name, t.Description, connectionName(connectionOf(t)), t.KindName}
		},
		Name: func(t Tool) []string { return []string{t.Title, t.Name} },
		Filters: map[string]func(Tool) []string{
			"st":         func(t Tool) []string { return t.status() },
			filterEffect: func(t Tool) []string { return []string{t.Effect} },
			filterKind:   func(t Tool) []string { return []string{t.Kind} },
			filterConn:   func(t Tool) []string { return []string{connectionOf(t)} },
			filterPersona: func(t Tool) []string {
				if len(t.may) == 0 {
					return []string{noPersona}
				}
				return t.may
			},
			"use": func(t Tool) []string {
				if t.Calls > 0 {
					return []string{usedYes}
				}
				return []string{usedNo}
			},
		},
		Sorts: map[string]func(a, b Tool) int{
			"title":      byTitle,
			"name":       by(func(t Tool) string { return t.Name }),
			"st":         by(statusOrder),
			filterEffect: by(func(t Tool) int { return slices.Index(effectOrder, t.Effect) }),
			"calls":      by(func(t Tool) int { return t.Calls }),
			"failed":     by(func(t Tool) int { return t.Failed }),
			"people":     by(func(t Tool) int { return t.Personas }),
			filterKind:   by(func(t Tool) int { return toolkind.Order(t.Kind) }),
			// Tools with no connection of their own come last.
			filterConn: by(func(t Tool) string {
				if t.Connection == "" {
					return "\uffff"
				}
				return strings.ToLower(t.Connection)
			}),
			"desc": by(func(t Tool) string { return strings.ToLower(t.Description) }),
		},
		Default: byTitle,
		Labels: map[string]func(string) string{
			"st": labelOf(statusWords), filterEffect: labelOf(effectWords), filterKind: toolkind.Name, filterConn: connectionName,
			filterPersona: func(value string) string {
				if value == noPersona {
					return "No persona"
				}
				i := slices.IndexFunc(personas, func(p *persona.Persona) bool { return p.Name == value })
				if i < 0 {
					return value
				}
				return cmp.Or(personas[i].DisplayName, value)
			},
			"use": labelOf(map[string]string{usedYes: "Called in the last 24 hours", usedNo: "Not called"}),
		},
	}
}

// list handles GET /api/v1/admin/tools/list.
//
// @Summary      List the tools
// @Description  Every tool the platform has, the hidden ones too: what assistants are told about it, its kind and connection, what it may do to data, its calls in the last 24 hours, how many personas may use it, and why it is hidden. The filters are st (shown, hidden, failing, changed), effect (reads, adds, changes, unstated), kind, conn (a connection, * for one chosen with each call, - for none), persona (a persona that may use it, - for no persona) and use (called, not_called).
// @Tags         Tools
// @Produce      json
// @Param        q          query  string    false  "Words of the title, name, description, connection or kind"
// @Param        f.st       query  []string  false  "Status"  collectionFormat(multi)
// @Param        f.effect   query  []string  false  "What it can do"  collectionFormat(multi)
// @Param        f.kind     query  []string  false  "Kind"  collectionFormat(multi)
// @Param        f.conn     query  []string  false  "Connection"  collectionFormat(multi)
// @Param        f.persona  query  []string  false  "Persona that may use it"  collectionFormat(multi)
// @Param        f.use      query  []string  false  "Use"  collectionFormat(multi)
// @Param        sort       query  string    false  "title, name, st, effect, calls, failed, people, kind, conn or desc, with a leading minus for the other direction"
// @Param        page       query  int       false  "Page, from 1"
// @Param        per_page   query  int       false  "Rows on a page (default 50, max 200)"
// @Success      200  {object}  List
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/tools/list [get]
func (c *Config) list(w http.ResponseWriter, r *http.Request) {
	personas := c.Personas()
	m := tools(personas)
	req, err := listquery.Read(r, m.Fields())
	if err != nil {
		listanswer.Failed(w, r, "the tools", err)
		return
	}
	all, err := c.read(r.Context())
	if err != nil {
		listanswer.Failed(w, r, "the tools", err)
		return
	}
	items, counts := m.Of(all, req)
	httpjson.WriteJSON(w, http.StatusOK, List{
		Items: items, Counts: counts, Counted: c.Calls != nil, ReadOnly: c.Hidden.ReadOnly(), PersonasTotal: len(personas),
	})
}

// Register mounts the routes behind auth.
func Register(mux *http.ServeMux, auth func(http.Handler) http.Handler, c *Config) {
	mux.Handle("GET /api/v1/admin/tools/list", auth(http.HandlerFunc(c.list)))
	mux.Handle("GET /api/v1/admin/tools/hidden", auth(http.HandlerFunc(c.hidden)))
	mux.Handle("POST /api/v1/admin/tools/bulk", auth(http.HandlerFunc(c.bulk)))
	mux.Handle("GET /api/v1/admin/tools/{name}/page", auth(http.HandlerFunc(c.page)))
	mux.Handle("GET /api/v1/admin/tools/{name}/activity", auth(http.HandlerFunc(c.activity)))
	mux.Handle("POST /api/v1/admin/tools/{name}/try", auth(http.HandlerFunc(c.try)))
}
