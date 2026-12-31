package toolsapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/configlog"
	"github.com/txn2/mcp-data-platform/internal/configlog/changemade"
	"github.com/txn2/mcp-data-platform/internal/configlog/changewords"
	"github.com/txn2/mcp-data-platform/internal/nojit/nojittest"
	"github.com/txn2/mcp-data-platform/internal/period"
	"github.com/txn2/mcp-data-platform/internal/platform/callnumbers"
	"github.com/txn2/mcp-data-platform/internal/toollist"
	"github.com/txn2/mcp-data-platform/pkg/configstore"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// texts is the database what administrators changed is in.
type texts struct {
	configstore.Store
	held              map[string]configstore.Entry
	fails, noVersions error
}

func (*texts) Mode() string { return "database" }

func (s *texts) Get(_ context.Context, key string) (*configstore.Entry, error) {
	e, ok := s.held[key]
	if !ok {
		return nil, configstore.ErrNotFound
	}
	return &e, nil
}

func (s *texts) Set(ctx context.Context, key, value, author string) error {
	if s.fails != nil {
		return s.fails
	}
	s.held[key] = configstore.Entry{Key: key, Value: value, UpdatedBy: author}
	changemade.Tell(ctx, 42)
	return nil
}

func (s *texts) List(context.Context) ([]configstore.Entry, error) {
	out := make([]configstore.Entry, 0, len(s.held))
	for _, e := range s.held {
		out = append(out, e)
	}
	return out, s.fails
}

func (s *texts) Versions(_ context.Context, _, key string) ([]configlog.Latest, error) {
	if e, ok := s.held[key]; ok {
		return []configlog.Latest{{Version: "7", ChangedBy: e.UpdatedBy, ChangedAt: e.UpdatedAt}}, nil
	}
	return nil, s.noVersions
}

// hidden is the stored list of hidden tools.
func (s *texts) hidden(context.Context) []string {
	var out []string
	_ = json.Unmarshal([]byte(s.held[changewords.KeyHiddenTools].Value), &out)
	return out
}

func stored(db *texts) func(*Config) {
	return func(c *Config) { c.Store, c.Hidden.Store, c.Hidden.Hide = db, db, db.hidden }
}

// counted is an audit log with one row for each tool.
func counted(t *testing.T, rows *sqlmock.Rows, fails error) func(*Config) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	nojittest.Opens(mock)
	q := mock.ExpectQuery("audit_logs")
	q.WillReturnRows(rows)
	if fails != nil {
		q.WillReturnError(fails)
	}
	mock.ExpectCommit()
	return func(c *Config) {
		c.Calls = &callnumbers.Log{DB: db, Titles: func(context.Context) toollist.Titles { return nil }}
	}
}

func effects(c *Config) {
	object, yes, no := map[string]any{"type": "object"}, true, false
	for name, a := range map[string]*mcp.ToolAnnotations{
		"alpha_read": {ReadOnlyHint: true}, "alpha_add": {DestructiveHint: &no}, "alpha_drop": {DestructiveHint: &yes}, "alpha_silent": {},
	} {
		c.Server.AddTool(&mcp.Tool{Name: name, Title: "Alpha", InputSchema: object, Annotations: a}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{}, nil
		})
	}
}

func toolNames(l List) []string {
	out := make([]string, 0, len(l.Items))
	for _, t := range l.Items {
		out = append(out, t.Name)
	}
	return out
}

func TestList_WhatEachToolDoes(t *testing.T) {
	p := start(t, effects)
	var l List
	require.Equal(t, http.StatusOK, p.send(t, adminKey, "GET list?q=alpha&sort=effect", "", &l))
	require.Len(t, l.Items, 4)
	got := map[string]string{}
	for _, one := range l.Items {
		got[one.Name] = one.Effect
	}
	assert.Equal(t, map[string]string{"alpha_read": "reads", "alpha_add": "adds", "alpha_drop": "changes", "alpha_silent": "unstated"}, got)
	assert.Equal(t, []string{"alpha_read", "alpha_add", "alpha_drop", "alpha_silent"}, toolNames(l), "the harmless first")
	require.Equal(t, http.StatusOK, p.send(t, adminKey, "GET list?q=alpha", "", &l))
	assert.Equal(t, []string{"alpha_add", "alpha_drop", "alpha_read", "alpha_silent"}, toolNames(l), "tools with one title are in the order of their names")
	require.Equal(t, http.StatusOK, p.send(t, adminKey, "GET list?f.persona=analyst&f.effect=reads", "", &l))
	assert.Empty(t, l.Items, "the analyst has no rule for it")
	require.Equal(t, http.StatusOK, p.send(t, adminKey, "GET list?f.conn=-", "", &l))
	assert.Equal(t, 4, l.Total, "no connection of its own and none to choose")
	assert.Equal(t, http.StatusBadRequest, p.send(t, adminKey, "GET list?f.color=red", "", nil))
	assert.Equal(t, http.StatusBadRequest, p.send(t, adminKey, "GET list?sort=color", "", nil))
}

func TestList_CallsAndChanges(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	db := &texts{held: map[string]configstore.Entry{
		changewords.ToolKey("trino_query"):  {Key: changewords.ToolKey("trino_query"), Value: "Ask the warehouse", UpdatedBy: "sam@example.com", UpdatedAt: at},
		changewords.ToolKey("trino_export"): {Key: changewords.ToolKey("trino_export"), Value: ""},
		"server.name":                       {Key: "server.name", Value: "x"},
	}}
	rows := func() *sqlmock.Rows {
		return sqlmock.NewRows([]string{"tool_name", "calls", "failed", "held"}).
			AddRow("broken", 40, 5, 0).AddRow("trino_query", 100, 9, 0).AddRow("trino_export", 45, 5, 0)
	}
	for query, want := range map[string][]string{
		"f.st=failing":                      {"broken", "trino_export"},
		"f.st=changed":                      {"trino_query"},
		"f.use=called&sort=-calls":          {"trino_query", "trino_export", "broken"},
		"f.use=called&sort=-failed&q=trino": {"trino_query", "trino_export"},
		"sort=conn&per_page=1":              {"crm__delete_note"},
		"f.use=called&sort=-st&per_page=1":  {"broken"},
	} {
		p := start(t, stored(db), counted(t, rows(), nil))
		var l List
		require.Equal(t, http.StatusOK, p.send(t, adminKey, "GET list?"+query, "", &l), query)
		assert.Equal(t, want, toolNames(l), query)
		assert.True(t, l.Counted)
		assert.False(t, l.ReadOnly)
		if query == "f.st=changed" {
			assert.Equal(t, &Changed{By: "sam@example.com", At: at}, l.Items[0].Changed)
			assert.Equal(t, 100, l.Items[0].Calls)
		}
	}
}

// Sorting each way is the same list turned round.
func TestList_EveryOrder(t *testing.T) {
	p := start(t, effects)
	for _, by := range []string{"people", "kind", "desc", "name", "title"} {
		var up, down List
		require.Equal(t, http.StatusOK, p.send(t, adminKey, "GET list?sort="+by, "", &up), by)
		require.Equal(t, http.StatusOK, p.send(t, adminKey, "GET list?sort=-"+by, "", &down), by)
		assert.ElementsMatch(t, toolNames(up), toolNames(down), by)
		first, last := up.Items[0], up.Items[len(up.Items)-1]
		switch by {
		case "people":
			assert.Less(t, first.Personas, last.Personas)
			assert.Less(t, down.Items[len(down.Items)-1].Personas, down.Items[0].Personas)
		case "desc":
			assert.Less(t, strings.ToLower(first.Description), strings.ToLower(last.Description))
		case "kind":
			assert.NotEqual(t, first.Kind, last.Kind)
			assert.Equal(t, first.Kind, down.Items[len(down.Items)-1].Kind)
		default:
			assert.Less(t, strings.ToLower(first.Title), strings.ToLower(last.Title))
		}
	}
}

func TestList_NoPersonaMayUseIt(t *testing.T) {
	p := start(t, func(c *Config) {
		all := c.Personas() // in no order
		analyst := all[slices.IndexFunc(all, func(p *persona.Persona) bool { return p.Name == "analyst" })]
		c.Personas = func() []*persona.Persona {
			return []*persona.Persona{analyst, {Name: "guest", Tools: persona.ToolRules{Allow: []string{"trino_query"}}, Connections: analyst.Connections}}
		}
	})
	var l List
	require.Equal(t, http.StatusOK, p.send(t, adminKey, "GET list?f.persona=-&per_page=100", "", &l))
	if assert.NotEmpty(t, l.Items) {
		assert.NotContains(t, toolNames(l), "trino_query")
		assert.Zero(t, l.Items[0].Personas)
	}
	raw, err := json.Marshal(l.Counts)
	require.NoError(t, err)
	assert.Contains(t, string(raw), "No persona")
	assert.Contains(t, string(raw), `"guest"`, "a persona without a name of its own is called what it is")
}

func TestWhatCannotBeLoaded(t *testing.T) {
	hush := errors.New("password=hush")
	db := &texts{held: map[string]configstore.Entry{}, fails: hush}
	for name, p := range map[string]*platform{
		"the audit log": start(t, counted(t, sqlmock.NewRows([]string{"a"}), hush)),
		"the changes":   start(t, stored(db)),
	} {
		var why struct{ Detail string }
		assert.Equal(t, http.StatusInternalServerError, p.send(t, adminKey, "GET list", "", &why), name)
		assert.Equal(t, "Could not load the tools. Try again.", why.Detail, name)
	}
	var why struct{ Detail string }
	p := start(t, stored(db))
	assert.Equal(t, http.StatusInternalServerError, p.send(t, adminKey, "GET broken/page", "", &why))
	assert.Equal(t, "Could not load the tool. Try again.", why.Detail)
	p = start(t, stored(&texts{held: map[string]configstore.Entry{}, noVersions: hush}))
	assert.Equal(t, http.StatusInternalServerError, p.send(t, adminKey, "GET broken/page", "", nil))
	assert.Equal(t, http.StatusInternalServerError, p.send(t, adminKey, "GET hidden", "", &why))
	assert.Equal(t, "Could not load the hidden tools. Try again.", why.Detail)
}

func TestPage_WhereItsTextComesFrom(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	key := changewords.ToolKey("broken")
	db := &texts{held: map[string]configstore.Entry{key: {Key: key, Value: "Told here", UpdatedBy: "sam@example.com", UpdatedAt: at}}}
	object := map[string]any{"type": "object", "properties": map[string]any{toollist.PlatformArguments[0]: map[string]any{"type": "string"}}}
	p := start(t, stored(db), func(c *Config) {
		c.InFile = map[string]string{"broken": "From the file"}
		c.People = func(context.Context) map[string]int { return map[string]int{"analyst": 12} }
		for _, name := range []string{"crm__delete_note", "crm__delete_deal"} {
			c.Server.AddTool(&mcp.Tool{Name: name, InputSchema: object}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return &mcp.CallToolResult{}, nil
			})
		}
		c.Hidden.Hide = func(context.Context) []string { return []string{"crm__delete_*"} }
	})
	var page Page
	require.Equal(t, http.StatusOK, p.send(t, adminKey, "GET broken/page", "", &page))
	assert.Equal(t, []string{"Told here", "From the file", "file", "7"}, []string{page.Description, page.Original, page.OriginalFrom, page.TextVersion})
	require.Len(t, page.Access, 2)
	assert.Equal(t, 0, *page.Access[0].People)
	assert.Equal(t, 12, *page.Access[1].People)
	assert.Empty(t, page.AlsoHidden)

	require.Equal(t, http.StatusOK, p.send(t, adminKey, "GET crm__delete_note/page", "", &page))
	require.Len(t, page.AlsoHidden, 1, "showing it means a change of the rule, which shows these as well")
	assert.Equal(t, "crm__delete_deal", page.AlsoHidden[0].Name)
	assert.Equal(t, toollist.PlatformArguments[:1], page.Added)
}

func TestHidingSeveral(t *testing.T) {
	db := &texts{held: map[string]configstore.Entry{}}
	p := start(t, stored(db))
	var out bulkroute.Result
	require.Equal(t, http.StatusOK, p.send(t, adminKey, "POST bulk", `{"action":"hide","ids":["broken","no_such","trino_query"]}`, &out))
	assert.Equal(t, []string{"broken", "trino_query"}, out.Applied)
	assert.Equal(t, 3, out.Requested)
	assert.Equal(t, []bulkroute.Skipped{{ID: "no_such", Reason: "This tool was not found."}}, out.Skipped)
	assert.Equal(t, []string{"broken", "trino_query"}, db.hidden(t.Context()))
	assert.Equal(t, "alex@example.com", db.held[changewords.KeyHiddenTools].UpdatedBy)

	require.Equal(t, http.StatusOK, p.send(t, adminKey, "POST bulk", `{"action":"hide","ids":["broken","broken"]}`, &out))
	assert.Empty(t, out.Applied)
	assert.Equal(t, []bulkroute.Skipped{{ID: "broken", Reason: "The tool is already hidden."}}, out.Skipped, "named twice, it is one tool")
	require.Equal(t, http.StatusOK, p.send(t, adminKey, "POST bulk", `{"action":"show","ids":["broken"]}`, &out))
	assert.Equal(t, []string{"trino_query"}, db.hidden(t.Context()))

	var list HiddenList
	require.Equal(t, http.StatusOK, p.send(t, adminKey, "GET hidden", "", &list))
	assert.Equal(t, []string{"7", "alex@example.com"}, []string{list.Version, list.ChangedBy})
	assert.Nil(t, list.ChangedAt, "a time that is not known is not shown as the year 1")
	assert.True(t, list.Rules[0].IsName)

	var many strings.Builder
	for i := range bulkroute.MaxItems + 1 {
		_, _ = many.WriteString(`,"t` + strings.Repeat("x", i) + `"`)
	}
	for body, why := range map[string]string{
		`{"action":"hide","ids":[]}`:                          "Choose at least one tool.",
		`{"action":"hide","ids":[` + many.String()[1:] + `]}`: "Choose up to 500 tools.",
		`{"action":`: "",
	} {
		var said struct{ Detail string }
		assert.Equal(t, http.StatusBadRequest, p.send(t, adminKey, "POST bulk", body, &said))
		assert.Contains(t, said.Detail, why)
	}
	db.fails = errors.New("disk full")
	var said struct{ Detail string }
	assert.Equal(t, http.StatusInternalServerError, p.send(t, adminKey, "POST bulk", `{"action":"hide","ids":["broken"]}`, &said))
	assert.NotContains(t, said.Detail, "disk full")
}

func TestTheCallsOfATool(t *testing.T) {
	var why struct{ Detail string }
	assert.Equal(t, http.StatusNotFound, start(t).send(t, adminKey, "GET broken/activity", "", &why))
	assert.Equal(t, "Events are not recorded on this server.", why.Detail)
	p := start(t, counted(t, sqlmock.NewRows([]string{"a"}), errors.New("password=hush")))
	assert.Equal(t, http.StatusBadRequest, p.send(t, adminKey, "GET broken/activity?"+period.Param+"=forever", "", &why))
	assert.Equal(t, http.StatusInternalServerError, p.send(t, adminKey, "GET broken/activity", "", &why))
	assert.Equal(t, "Could not load the calls of the tool. Try again.", why.Detail)
}

func TestTry_WhatIsNotARun(t *testing.T) {
	p := start(t)
	assert.Equal(t, http.StatusBadRequest, p.send(t, adminKey, "POST trino_query/try", `{"arguments":`, nil))
	assert.Nil(t, p.seen)
}

func TestTry_EveryKindOfAnswer(t *testing.T) {
	size := int64(2048)
	blocks := []mcp.Content{
		&mcp.AudioContent{Data: []byte("wav"), MIMEType: "audio/wav"},
		&mcp.ResourceLink{URI: "https://files.example.com/a", Name: "a.csv", Title: "Orders", MIMEType: "text/csv", Size: &size},
		&mcp.ResourceLink{URI: "https://files.example.com/b", Name: "b.csv"},
		&mcp.EmbeddedResource{Resource: &mcp.ResourceContents{URI: "file:///notes/", Text: "héllo"}},
	}
	got := make([]Block, len(blocks))
	for i, b := range blocks {
		got[i] = block(b)
	}
	assert.Equal(t, []Block{
		{Type: "audio", Data: []byte("wav"), MIME: "audio/wav", Size: 3},
		{Type: "link", Name: "Orders", MIME: "text/csv", URI: "https://files.example.com/a", Size: 2048},
		{Type: "link", Name: "b.csv", URI: "https://files.example.com/b"},
		{Type: "file", Name: "notes", Text: "héllo", URI: "file:///notes/", Size: 6},
	}, got)
	assert.Equal(t, Block{Type: "file"}, block(&mcp.EmbeddedResource{}))
	assert.Equal(t, Block{Type: "text"}, block(nil), "what nobody knows shows as nothing")

	assert.Equal(t, []Added{{Key: "note", Title: "A note", Value: "Ask first."}}, addedIn(&mcp.TextContent{Text: "Ask first."}))
	assert.Nil(t, addedIn(&mcp.ImageContent{}))
}

func TestTry_AnErrorInWords(t *testing.T) {
	for want, content := range map[string][]mcp.Content{
		"The disk is full.":                           {&mcp.ImageContent{}, &mcp.TextContent{}, &mcp.TextContent{Text: "The disk is full."}},
		"The tool returned an error without details.": {&mcp.ImageContent{}},
	} {
		p := start(t, func(c *Config) {
			c.Server.AddTool(&mcp.Tool{Name: "plain", InputSchema: map[string]any{"type": "object"}}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return &mcp.CallToolResult{IsError: true, Content: content}, nil
			})
		})
		out := p.try(t, "plain", `{}`)
		assert.Equal(t, []string{"failed", "tool", want}, []string{out.Outcome, out.Reason, out.Message})
	}
}

func TestWhyThePersonaMayNot(t *testing.T) {
	assert.Empty(t, (&trial{tool: "x"}).mayNot(), "the caller's own access has no persona to name")
	as := &persona.Persona{Name: "analyst", Tools: persona.ToolRules{Allow: []string{"*"}}}
	assert.Equal(t, "Persona “analyst” may not use the connection of this tool.", (&trial{tool: "x", as: as}).mayNot())
}
