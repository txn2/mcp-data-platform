package connserved

import (
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/query"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	"github.com/txn2/mcp-data-platform/pkg/semantic"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

func TestMergeConnections(t *testing.T) {
	t.Run("file and DB overlap uses both source", func(t *testing.T) {
		live := []Live{
			{Kind: "trino", Name: "prod", Connection: "prod", Tools: []string{"trino_query"}},
		}
		db := []platform.ConnectionInstance{
			{Kind: "trino", Name: "prod", Description: "DB", Config: map[string]any{"host": "h"}},
		}

		result := Merge(live, db)
		require.Len(t, result, 1)
		assert.Equal(t, "both", result[0].Source)
		assert.Equal(t, "DB", result[0].Description)
		assert.Equal(t, []string{"trino_query"}, result[0].Tools)
	})

	t.Run("DB-only entries are merged in by name", func(t *testing.T) {
		live := []Live{
			{Kind: "trino", Name: "prod", Connection: "prod", Tools: []string{"trino_query"}},
		}
		db := []platform.ConnectionInstance{
			{Kind: "s3", Name: "lake", Description: "Lake"},
		}

		result := Merge(live, db)
		require.Len(t, result, 2)
		assert.Equal(t, "database", result[0].Source)
		assert.Equal(t, "file", result[1].Source)
	})

	// Every connection list a person picks from is in name order, case-
	// insensitive with numbers compared by value, whatever order the toolkits
	// were registered and the rows stored; a name held by two kinds is ordered
	// by kind (#2389).
	t.Run("listed by name, then kind", func(t *testing.T) {
		live := []Live{
			{Kind: "trino", Name: "conn-10"}, {Kind: "trino", Name: "Beta"}, {Kind: "trino", Name: "shared"},
		}
		db := []platform.ConnectionInstance{
			{Kind: "s3", Name: "conn-2"}, {Kind: "api", Name: "alpha"}, {Kind: "api", Name: "shared"},
		}
		got := make([]string, 0, 6)
		for _, c := range Merge(live, db) {
			got = append(got, c.Kind+"/"+c.Name)
		}
		assert.Equal(t, []string{"api/alpha", "trino/Beta", "s3/conn-2", "trino/conn-10", "api/shared", "trino/shared"}, got)
	})

	t.Run("file-only connection attributed to system", func(t *testing.T) {
		live := []Live{
			{Kind: "api", Name: "platform-admin", Connection: "platform-admin", Description: "Built-in.", Tools: []string{"api_invoke_endpoint"}},
		}
		result := Merge(live, nil)
		require.Len(t, result, 1)
		assert.Equal(t, "file", result[0].Source)
		assert.Equal(t, "system", result[0].CreatedBy)
		assert.Equal(t, "Built-in.", result[0].Description)
	})

	t.Run("DB instance overrides system attribution", func(t *testing.T) {
		live := []Live{
			{Kind: "trino", Name: "prod", Connection: "prod", Tools: []string{"trino_query"}},
		}
		db := []platform.ConnectionInstance{
			{Kind: "trino", Name: "prod", Description: "DB", CreatedBy: "admin@test.com"},
		}
		result := Merge(live, db)
		require.Len(t, result, 1)
		assert.Equal(t, "both", result[0].Source)
		assert.Equal(t, "admin@test.com", result[0].CreatedBy)
	})

	t.Run("nil inputs return empty array", func(t *testing.T) {
		result := Merge(nil, nil)
		assert.NotNil(t, result)
		assert.Len(t, result, 0)
	})

	t.Run("nil Tools from live connection normalizes to empty slice", func(t *testing.T) {
		live := []Live{
			{Kind: "mcp", Name: "gateway", Connection: "", Tools: nil},
		}
		result := Merge(live, nil)
		require.Len(t, result, 1)
		assert.NotNil(t, result[0].Tools, "Tools must not be nil after merge")
		assert.Equal(t, []string{}, result[0].Tools)
	})

	t.Run("DB-only entries get empty Tools slice not nil", func(t *testing.T) {
		db := []platform.ConnectionInstance{
			{Kind: "trino", Name: "prod", Description: "DB"},
		}
		result := Merge(nil, db)
		require.Len(t, result, 1)
		assert.NotNil(t, result[0].Tools, "DB-only Tools must not be nil")
		assert.Equal(t, []string{}, result[0].Tools)
	})
}

// A connection the file declares runs on what the file says; its stored record
// is empty and used to hide its address and what it waits for (#3461).
func TestAFileDeclaredConnectionShowsTheFilesConfig(t *testing.T) {
	file := map[string]any{"trino": map[string]any{"instances": map[string]any{
		"warehouse": map[string]any{"host": "trino.example.com"},
	}}}
	live := Serving([]registry.Toolkit{many{names: []string{"warehouse", "saved"}}, other{}}, file)
	require.Len(t, live, 2)
	got := Merge(live, []platform.ConnectionInstance{
		{Kind: "trino", Name: "warehouse", Config: map[string]any{}},
		{Kind: "trino", Name: "saved", Config: map[string]any{"host": "saved.example.com"}},
	})
	require.Len(t, got, 2)
	assert.Equal(t, "saved.example.com", got[0].Config["host"])
	assert.Equal(t, "trino.example.com", got[1].Config["host"])
	got[1].Config["host"] = "changed"
	assert.Equal(t, "trino.example.com", Serving([]registry.Toolkit{many{names: []string{"warehouse"}}}, file)[0].Config["host"],
		"the list holds a copy, never the running configuration")
}

type other struct{}

func (other) Kind() string                          { return "portal" }
func (other) Name() string                          { return "portal" }
func (other) Connection() string                    { return "" }
func (other) RegisterTools(*mcp.Server)             {}
func (other) Tools() []string                       { return nil }
func (other) SetSemanticProvider(semantic.Provider) {}
func (other) SetQueryProvider(query.Provider)       {}
func (other) Close() error                          { return nil }

type many struct {
	other
	names []string
}

func (many) Kind() string { return "trino" }

func (m many) ListConnections() []toolkit.ConnectionDetail {
	out := make([]toolkit.ConnectionDetail, 0, len(m.names))
	for _, n := range m.names {
		out = append(out, toolkit.ConnectionDetail{Name: n})
	}
	return out
}
