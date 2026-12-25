// Package toolsapi serves the administrators' pages of the tools (#3441 to
// #3444): the list, one tool with who may use it and why, its calls, hiding
// several at once, and trying one out.
package toolsapi

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/admin/toolhide"
	"github.com/txn2/mcp-data-platform/internal/configlog/changewords"
	"github.com/txn2/mcp-data-platform/internal/platform/callnumbers"
	"github.com/txn2/mcp-data-platform/internal/toolkind"
	"github.com/txn2/mcp-data-platform/internal/toollist"
	"github.com/txn2/mcp-data-platform/internal/toolrun"
	"github.com/txn2/mcp-data-platform/pkg/configstore"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/registry"
)

// Connection is one connection of the platform.
type Connection struct{ Name, Kind string }

// Config is what the pages read.
type Config struct {
	Server *mcp.Server
	// Toolkit is which toolkit has a tool; one that is not found belongs to
	// the platform itself.
	Toolkit func(tool string) registry.ToolkitMatch
	Hidden  *toolhide.Service
	// InFile are the descriptions the configuration file replaces.
	InFile map[string]string
	// Descriptions are the replacements in force, the file's among them.
	Descriptions func(context.Context) map[string]string
	// Store holds what administrators changed, nil on a server without one.
	Store       configstore.Store
	Personas    func() []*persona.Persona
	Connections func(context.Context) []Connection
	// People counts the people of each persona, nil without a directory.
	People func(context.Context) map[string]int
	// Calls reads the audit log, nil where it is off.
	Calls *callnumbers.Log
	// Admin is the address of the caller.
	Admin func(*http.Request) string
	// Callers tells who tries a tool out.
	Callers toolrun.Callers
}

// recent is the time the list counts the calls of.
const recent = 24 * time.Hour

// From when on a tool fails often: this many failed calls, and this part of
// all.
const (
	oftenFailed = 5
	oftenPart   = 10
)

// Changed is who changed a description last, and when.
type Changed struct {
	By string    `json:"by" example:"alex@example.com"`
	At time.Time `json:"at"`
}

// Tool is one row of the list.
type Tool struct {
	// Name is what assistants call it.
	Name  string `json:"name" example:"trino_query"`
	Title string `json:"title" example:"Run a query"`
	// Description is what assistants are told.
	Description string `json:"description"`
	// Changed is set when somebody here rewrote the description.
	Changed  *Changed `json:"changed,omitempty"`
	Kind     string   `json:"kind" example:"trino"`
	KindName string   `json:"kind_name" example:"Databases"`
	// Effect is what the tool may do to data, by what it says of itself.
	Effect string `json:"effect" example:"reads" enums:"reads,adds,changes,unstated"`
	// Connection is the connection the tool comes from. Chosen is a tool that
	// is told the connection with each call.
	Connection string `json:"connection" example:"crm"`
	Chosen     bool   `json:"connection_chosen"`
	// Calls, Failed and Held are of the last 24 hours. Held waited for an
	// approval or an answer.
	Calls  int `json:"calls" example:"1184"`
	Failed int `json:"failed" example:"58"`
	Held   int `json:"held" example:"4"`
	// FailsOften is 5 or more failed calls and at least 1 in 10.
	FailsOften bool `json:"fails_often"`
	// Personas is how many personas may use it.
	Personas int              `json:"personas" example:"4"`
	Hidden   *toolhide.Hidden `json:"hidden,omitempty"`

	original string
	fromFile bool
	schema   any
	may      []string
	args     []string
}

const (
	statusShown   = "shown"
	statusHidden  = "hidden"
	statusFailing = "failing"
	statusChanged = "changed"
)

// status is what the filter Status finds a tool under.
func (t *Tool) status() []string {
	out := []string{statusShown}
	if t.Hidden != nil {
		out[0] = statusHidden
	}
	if t.FailsOften {
		out = append(out, statusFailing)
	}
	if t.Changed != nil {
		out = append(out, statusChanged)
	}
	return out
}

// read is every tool with what is known about it, by its title.
func (c *Config) read(ctx context.Context) ([]Tool, error) {
	var (
		raw         []*mcp.Tool
		calls       map[string]callnumbers.Figures
		changed     map[string]Changed
		connections []Connection
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		raw, err = toollist.List(gctx, c.Server)
		return err
	})
	g.Go(func() (err error) {
		if c.Calls != nil {
			calls, err = c.Calls.PerTool(gctx, time.Now().Add(-recent))
		}
		return err
	})
	g.Go(func() (err error) {
		changed, err = c.changed(gctx)
		return err
	})
	g.Go(func() error {
		connections = c.Connections(gctx)
		return nil
	})
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading the tools: %w", err)
	}
	from := about{
		rules: c.Hidden.Rules(ctx), told: middleware.MergedDescriptionOverrides(c.Descriptions(ctx)),
		personas: c.Personas(), connections: connections, calls: calls, changed: changed,
	}
	out := make([]Tool, len(raw))
	for i, t := range raw {
		out[i] = c.tool(t, from)
	}
	slices.SortFunc(out, byTitle)
	return out, nil
}

// changed are the descriptions somebody here rewrote.
func (c *Config) changed(ctx context.Context) (map[string]Changed, error) {
	if c.Store == nil {
		return map[string]Changed{}, nil
	}
	entries, err := c.Store.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the descriptions: %w", err)
	}
	out := map[string]Changed{}
	for _, e := range entries {
		if tool := changewords.ToolOf(e.Key); tool != "" && e.Value != "" {
			out[tool] = Changed{By: e.UpdatedBy, At: e.UpdatedAt}
		}
	}
	return out, nil
}

// about is what the rows of one answer are made from.
type about struct {
	rules       toolhide.Rules
	told        map[string]string
	personas    []*persona.Persona
	connections []Connection
	calls       map[string]callnumbers.Figures
	changed     map[string]Changed
}

func (c *Config) tool(raw *mcp.Tool, from about) Tool {
	match := c.Toolkit(raw.Name)
	kind := toolkind.Of(match.Kind)
	t := Tool{
		Name: raw.Name, Title: toollist.Title(raw), Kind: kind, KindName: toolkind.Name(kind), Effect: effect(raw),
		Hidden: from.rules.Of(raw.Name), schema: raw.InputSchema, args: toollist.Arguments(raw),
	}
	t.Description, t.original, t.fromFile = c.words(raw, from.told)
	if by, ok := from.changed[raw.Name]; ok {
		t.Changed = &by
	}
	if match.ConnectionResolved {
		t.Connection = match.Connection
	} else {
		t.Chosen = slices.Contains(t.args, "connection")
	}
	f := from.calls[raw.Name]
	t.Calls, t.Failed, t.Held = f.Calls, f.Failed, f.Held
	t.FailsOften = f.Failed >= oftenFailed && f.Failed*oftenPart >= f.Calls-f.Held
	t.may = []string{}
	for _, p := range from.personas {
		if a := access(p, &t, match.Kind, from.connections); a.May {
			t.may = append(t.may, p.Name)
		}
	}
	t.Personas = len(t.may)
	return t
}

// words is what assistants are told, and what they would be told if nobody
// here had rewritten it: the text of the configuration file, or the tool's own.
func (c *Config) words(raw *mcp.Tool, told map[string]string) (now, original string, fromFile bool) {
	original = raw.Description
	if text := middleware.MergedDescriptionOverrides(nil)[raw.Name]; text != "" {
		original = text
	}
	if text := c.InFile[raw.Name]; text != "" {
		original, fromFile = text, true
	}
	if text, ok := told[raw.Name]; ok {
		return text, original, fromFile
	}
	return raw.Description, original, fromFile
}

func byTitle(a, b Tool) int {
	if n := strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)); n != 0 {
		return n
	}
	return strings.Compare(a.Name, b.Name)
}
