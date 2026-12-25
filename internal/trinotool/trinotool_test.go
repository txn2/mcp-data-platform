package trinotool

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/trinodb/trino-go-client/trino"
	trinoclient "github.com/txn2/mcp-trino/pkg/client"
	trinotools "github.com/txn2/mcp-trino/pkg/tools"
)

// fakeTrino answers every query with err, or with one row.
type fakeTrino struct {
	trinotools.TrinoClient
	err error
}

func (f fakeTrino) Query(context.Context, string, trinoclient.QueryOptions) (*trinoclient.QueryResult, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &trinoclient.QueryResult{Rows: []map[string]any{{"n": 1}}}, nil
}

func connect(t *testing.T, register func(*mcp.Server)) *mcp.ClientSession {
	t.Helper()
	s := mcp.NewServer(&mcp.Implementation{Name: "trino", Version: "v0"}, nil)
	register(s)
	st, ct := mcp.NewInMemoryTransports()
	ss, err := s.Connect(t.Context(), st, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "v0"}, nil).Connect(t.Context(), ct, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// A failed statement reaches the client as an error that says what Trino
// reported, from both tools.
func TestRegister_AFailedStatementKeepsItsClassification(t *testing.T) {
	failed := &trino.ErrQueryFailed{StatusCode: 200, Reason: &trino.ErrTrino{
		ErrorType: "USER_ERROR", ErrorName: "TABLE_NOT_FOUND", Message: "no such table", ErrorCode: 1,
	}}
	cs := connect(t, func(s *mcp.Server) {
		Register(s, trinotools.NewToolkit(fakeTrino{err: failed}, trinotools.DefaultConfig()), Presentation{})
	})
	for _, tool := range []string{"trino_query", "trino_execute"} {
		res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: map[string]any{"sql": "SELECT * FROM t"}})
		require.NoError(t, err)
		require.True(t, res.IsError, tool)
		raw, err := json.Marshal(res.StructuredContent)
		require.NoError(t, err)
		var got struct {
			Error struct {
				Code  string `json:"code"`
				Trino struct {
					Name string `json:"error_name"`
				} `json:"trino"`
			} `json:"error"`
		}
		require.NoError(t, json.Unmarshal(raw, &got), "%s", raw)
		assert.Equal(t, trinotools.QueryErrorCode, got.Error.Code, tool)
		assert.Equal(t, "TABLE_NOT_FOUND", got.Error.Trino.Name, tool)
	}
}

// The tools advertise what mcp-trino's own registration advertises, unless
// the deployment overrides it.
func TestRegister_AdvertisesWhatMCPTrinoDoes(t *testing.T) {
	list := func(register func(*mcp.Server)) map[string]*mcp.Tool {
		res, err := connect(t, register).ListTools(t.Context(), nil)
		require.NoError(t, err)
		out := map[string]*mcp.Tool{}
		for _, tool := range res.Tools {
			out[tool.Name] = tool
		}
		return out
	}
	tk := func() *trinotools.Toolkit {
		return trinotools.NewToolkit(fakeTrino{err: errors.New("unused")}, trinotools.DefaultConfig())
	}
	own := list(func(s *mcp.Server) {
		tk().Register(s, trinotools.ToolQuery, trinotools.ToolExecute, trinotools.ToolBrowse, trinotools.ToolDescribeTable)
	})
	ours := list(func(s *mcp.Server) { Register(s, tk(), Presentation{}) })
	require.Len(t, ours, 4)
	for name, want := range own {
		a, err := json.Marshal(want)
		require.NoError(t, err)
		b, err := json.Marshal(ours[name])
		require.NoError(t, err)
		assert.JSONEq(t, string(a), string(b), name)
	}

	named := list(func(s *mcp.Server) {
		Register(s, tk(), Presentation{
			Titles:       map[trinotools.ToolName]string{trinotools.ToolQuery: "Ask"},
			Descriptions: map[trinotools.ToolName]string{trinotools.ToolQuery: "Asks."},
			Annotations:  map[trinotools.ToolName]*mcp.ToolAnnotations{trinotools.ToolQuery: {Title: "Ours"}},
		})
	})
	assert.Equal(t, "Ask", named["trino_query"].Title)
	assert.Equal(t, "Asks.", named["trino_query"].Description)
	assert.Equal(t, "Ours", named["trino_query"].Annotations.Title)
	assert.Equal(t, own["trino_execute"].Title, named["trino_execute"].Title)
}

func TestACallCarriesItsConnectionsBounds(t *testing.T) {
	p := Presentation{Bounds: func(connection string) (string, Bounds) {
		assert.Empty(t, connection)
		return "main", Bounds{Rows: 50, MostRows: 100, Time: time.Minute, MostTime: 10 * time.Minute}
	}}
	unsaid, asks := trinotools.QueryInput{}, trinotools.ExecuteInput{Limit: 5000, TimeoutSeconds: 9000}
	p.bind(&unsaid)
	p.bind(&asks)
	assert.Equal(t, trinotools.QueryInput{Connection: "main", Limit: 50, TimeoutSeconds: 60}, unsaid)
	assert.Equal(t, trinotools.ExecuteInput{Connection: "main", Limit: 100, TimeoutSeconds: 600}, asks)
	browse, describe := trinotools.BrowseInput{}, trinotools.DescribeTableInput{}
	p.bind(&browse)
	p.bind(&describe)
	assert.Equal(t, []string{"main", "main"}, []string{browse.Connection, describe.Connection})
}

func TestSameServer(t *testing.T) {
	from := trinoclient.Config{Host: "trino.example.com", Port: 443, SSL: true, SSLVerify: true}
	for name, tc := range map[string]struct {
		change func(*trinoclient.Config)
		same   bool
	}{
		"as it is":             {func(*trinoclient.Config) {}, true},
		"written otherwise":    {func(c *trinoclient.Config) { c.Host = "TRINO.example.com." }, true},
		"another letter":       {func(c *trinoclient.Config) { c.Host = "tr\u0130no.example.com" }, false},
		"another port":         {func(c *trinoclient.Config) { c.Port = 8443 }, false},
		"no TLS":               {func(c *trinoclient.Config) { c.SSL = false }, false},
		"certificates ignored": {func(c *trinoclient.Config) { c.SSLVerify = false }, false},
	} {
		to := from
		tc.change(&to)
		assert.Equal(t, tc.same, SameServer(to, from), name)
	}
	assert.True(t, SameServer(from, trinoclient.Config{Host: "trino.example.com", Port: 443}), "more protection than before")
}
