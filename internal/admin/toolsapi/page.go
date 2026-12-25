package toolsapi

import (
	"cmp"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/admin/toolhide"
	"github.com/txn2/mcp-data-platform/internal/configlog/changewords"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/period"
	"github.com/txn2/mcp-data-platform/internal/platform/callnumbers"
	"github.com/txn2/mcp-data-platform/internal/toollist"
	"github.com/txn2/mcp-data-platform/internal/toolwrite/personarun"
)

const noTool = "There is no tool with this name."

// Page is one tool.
type Page struct {
	Tool
	// Original is what assistants would be told if nobody here had rewritten
	// it, and OriginalFrom where that text comes from.
	Original     string `json:"original"`
	OriginalFrom string `json:"original_from" example:"tool" enums:"tool,file"`
	// TextKey takes a new description: PUT /admin/config/entries/{TextKey},
	// with TextVersion in If-Match. DELETE brings the original back.
	TextKey     string `json:"text_key" example:"tool.trino_query.description"`
	TextVersion string `json:"text_version,omitempty" example:"412"`
	// Arguments is the JSON Schema of the arguments, and Added those the
	// platform adds and the tool itself does not get.
	Arguments any      `json:"arguments"`
	Added     []string `json:"added"`
	// Access is every persona with whether it may use the tool, and why.
	Access []Access `json:"access"`
	// AlsoHidden are the other tools that the rule in hidden.rule hides.
	AlsoHidden []Named `json:"also_hidden"`
	// Connections are what the tool can be called with, when the connection is
	// chosen with each call.
	Connections []string `json:"connections"`
	Counted     bool     `json:"counted"`
	ReadOnly    bool     `json:"read_only"`
	// RunAs is what of the tool cannot be tried with the rights of a persona.
	RunAs personarun.Limits `json:"run_as"`
}

// find is a tool among all, or nothing.
func find(all []Tool, name string) *Tool {
	i := slices.IndexFunc(all, func(t Tool) bool { return t.Name == name })
	if i < 0 {
		return nil
	}
	return &all[i]
}

// page handles GET /api/v1/admin/tools/{name}/page.
//
// @Summary      Get the page of a tool
// @Description  One tool: what assistants are told about it beside the original text and who changed it, its arguments, each persona with whether it may use the tool, the rule that decides and how many people have it, what hides it with the other tools the same rule hides, its connections, and what of it cannot be tried with the rights of a persona.
// @Tags         Tools
// @Produce      json
// @Param        name  path  string  true  "Name of the tool"
// @Success      200  {object}  Page
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/tools/{name}/page [get]
func (c *Config) page(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	all, err := c.read(ctx)
	if err != nil {
		listanswer.Failed(w, r, "the tool", err)
		return
	}
	t := find(all, r.PathValue("name"))
	if t == nil {
		httpjson.WriteError(w, http.StatusNotFound, noTool)
		return
	}
	out := Page{
		Tool: *t, Original: t.original, OriginalFrom: "tool", TextKey: changewords.ToolKey(t.Name), Arguments: t.schema,
		Added: []string{}, Access: []Access{}, AlsoHidden: alsoHidden(all, t), Connections: []string{},
		Counted: c.Calls != nil, ReadOnly: c.Hidden.ReadOnly(), RunAs: personarun.LimitsOf(t.Name),
	}
	if t.fromFile {
		out.OriginalFrom = "file"
	}
	last, _, err := toolhide.LastOf(ctx, c.Store, out.TextKey)
	if err != nil {
		listanswer.Failed(w, r, "the tool", err)
		return
	}
	out.TextVersion = last.Version
	for _, name := range toollist.PlatformArguments {
		if slices.Contains(t.args, name) {
			out.Added = append(out.Added, name)
		}
	}
	c.reach(r, t, &out)
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// reach fills in the personas and the connections.
func (c *Config) reach(r *http.Request, t *Tool, out *Page) {
	kind := c.Toolkit(t.Name).Kind
	connections := c.Connections(r.Context())
	for _, con := range connections {
		if t.Chosen && con.Kind == kind {
			out.Connections = append(out.Connections, con.Name)
		}
	}
	var people map[string]int
	if c.People != nil {
		people = c.People(r.Context())
	}
	for _, p := range c.Personas() {
		a := access(p, t, kind, connections)
		if people != nil {
			a.People = new(people[p.Name])
		}
		out.Access = append(out.Access, a)
	}
	slices.SortFunc(out.Access, func(a, b Access) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.Persona, b.Persona))
	})
}

func alsoHidden(all []Tool, t *Tool) []Named {
	out := []Named{}
	if t.Hidden == nil || t.Hidden.Rule == "" {
		return out
	}
	for _, other := range all {
		if other.Name != t.Name && toolhide.Fits(t.Hidden.Rule, other.Name) {
			out = append(out, Named{Name: other.Name, Title: other.Title})
		}
	}
	return out
}

// activityTimes are the times the page of a tool offers beside own days.
var activityTimes = []string{"1h", "6h", "24h", "7d"}

// activity handles GET /api/v1/admin/tools/{name}/activity.
//
// @Summary      Get how a tool is used
// @Description  The calls of one tool in a time (at is 1h, 6h, 24h, 7d or days such as 2026-12-01..2026-12-05, 24h by default) beside the same time before: how many, failed and held, how long they took, in steps, and by reason of the failure, person, persona and source.
// @Tags         Tools
// @Produce      json
// @Param        name  path   string  true   "Name of the tool"
// @Param        at    query  string  false  "Time"
// @Param        tz    query  string  false  "Time zone the days are in"
// @Success      200  {object}  callnumbers.Numbers
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail  "The server does not record calls"
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/tools/{name}/activity [get]
func (c *Config) activity(w http.ResponseWriter, r *http.Request) {
	if c.Calls == nil {
		httpjson.WriteError(w, http.StatusNotFound, "Events are not recorded on this server.")
		return
	}
	p, err := period.Read(r, "24h", time.Now(), activityTimes...)
	if err != nil {
		listanswer.Failed(w, r, "the calls of the tool", err)
		return
	}
	numbers, err := c.Calls.Numbers(r.Context(), p, callnumbers.Of{Kinds: callnumbers.ToolCalls, Tool: r.PathValue("name")})
	if err != nil {
		listanswer.Failed(w, r, "the calls of the tool", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, numbers)
}
