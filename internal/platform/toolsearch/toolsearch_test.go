package toolsearch

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/pkg/toolkits/tools/toolsindex"
)

func corpus() []*mcp.Tool {
	return []*mcp.Tool{
		{Name: "search", Description: "Search everything."},
		{Name: "manage_site", Description: "Publish a static site and manage its releases.", InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"command": map[string]any{"type": "string", "enum": []any{"create", "publish", "list"}},
				"site":    map[string]any{"type": "string", "description": "publish: the site. Required for publish."},
			},
		}},
		{Name: "manage_asset", Description: "Manage portal assets.", InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"action": map[string]any{"type": "string", "enum": []any{"get", "list", "search", "delete"}},
				"scope":  map[string]any{"type": "string", "enum": []any{"mine", "shared", "all"}, "description": "Which assets list and search cover."},
			},
		}},
		{Name: "trino_query", Description: "Run read-only SQL.", InputSchema: map[string]any{
			"type": "object", "required": []any{"sql"},
			"properties": map[string]any{"sql": map[string]any{"type": "string"}},
		}},
	}
}

func ranker() *Ranker {
	tools := corpus()
	return &Ranker{
		Enumerate: func(context.Context) ([]*mcp.Tool, error) { return tools, nil },
		Exclude:   []string{"search"},
	}
}

func TestRankTools_LexicalWithExamples(t *testing.T) {
	got := ranker().RankTools(context.Background(), "publish a static site", nil, nil, 5)
	if len(got) == 0 || got[0].Name != "manage_site" {
		t.Fatalf("first tool = %+v, want manage_site", got)
	}
	if got[0].Example["command"] != "publish" || got[0].Example["site"] != "<string>" {
		t.Errorf("example = %v, want command publish with its required site", got[0].Example)
	}

	shared := ranker().RankTools(context.Background(), "assets shared with me", nil, nil, 5)
	if len(shared) == 0 || shared[0].Name != "manage_asset" {
		t.Fatalf("first tool = %+v, want manage_asset", shared)
	}
	if shared[0].Example["action"] != "list" || shared[0].Example["scope"] != "shared" {
		t.Errorf("example = %v, want action list with scope shared", shared[0].Example)
	}
}

func TestRankTools_ExcludesSearchAndFiltersByPersona(t *testing.T) {
	r := ranker()
	r.Allowed = func(_ context.Context, _ []string, tool string) bool { return tool != "manage_site" }
	for _, m := range r.RankTools(context.Background(), "search publish site", nil, []string{"analyst"}, 10) {
		if m.Name == "search" || m.Name == "manage_site" {
			t.Errorf("returned %s", m.Name)
		}
	}
	// A caller with no roles is asked about like any other: no roles reaches
	// no persona, as tools/list and a tool call read it (#2888).
	r.Allowed = func(_ context.Context, roles []string, _ string) bool { return len(roles) > 0 }
	if got := r.RankTools(context.Background(), "publish a static site", nil, nil, 10); len(got) != 0 {
		t.Errorf("a caller with no roles was shown %+v", got)
	}
	if got := r.RankTools(context.Background(), "publish a static site", nil, []string{}, 10); len(got) != 0 {
		t.Errorf("a caller with an empty role list was shown %+v", got)
	}
}

func TestRankTools_EdgeCases(t *testing.T) {
	var nilRanker *Ranker
	if nilRanker.RankTools(context.Background(), "x", nil, nil, 5) != nil {
		t.Error("a nil ranker ranked")
	}
	if ranker().RankTools(context.Background(), "  ", nil, nil, 5) != nil {
		t.Error("an empty intent ranked")
	}
	failing := &Ranker{Enumerate: func(context.Context) ([]*mcp.Tool, error) { return nil, errors.New("down") }}
	if failing.RankTools(context.Background(), "x", nil, nil, 5) != nil {
		t.Error("a failed listing ranked")
	}
	if got := ranker().RankTools(context.Background(), "publish site query", nil, nil, 1); len(got) != 1 {
		t.Errorf("limit not applied: %d", len(got))
	}
}

func TestRankTools_SemanticPath(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	mock.ExpectQuery("ORDER BY embedding").WillReturnRows(sqlmock.NewRows([]string{"tool_name", "score"}).
		AddRow("trino_query", 0.9).AddRow("search", 0.8).AddRow("unknown_tool", 0.7))
	r := ranker()
	store := toolsindex.NewStore(db)
	r.Index = func() *toolsindex.Store { return store }
	got := r.RankTools(context.Background(), "run a query", []float32{1, 0, 0}, nil, 5)
	if len(got) != 1 || got[0].Name != "trino_query" || got[0].Score != 0.9 {
		t.Fatalf("semantic = %+v, want only trino_query@0.9", got)
	}
	if got[0].Example["sql"] != "<string>" {
		t.Errorf("example = %v", got[0].Example)
	}

	// A search without the intent's embedding ranks by words, and asks the index nothing.
	if got := r.RankTools(context.Background(), "run read-only sql", nil, nil, 5); len(got) == 0 || got[0].Name != "trino_query" {
		t.Errorf("fallback = %+v", got)
	}
}

// The index gives every tool a similarity. Only those near enough to the intent,
// or that hold all of its words, are results (#3717).
func TestRankTools_LeavesOutWhatIsTooFar(t *testing.T) {
	names := func(intent string) []string {
		db, mock, err := sqlmock.New()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = db.Close() }()
		mock.ExpectQuery("ORDER BY embedding").WillReturnRows(sqlmock.NewRows([]string{"tool_name", "score"}).
			AddRow("trino_query", 0.48).AddRow("manage_site", 0.40).AddRow("manage_asset", 0.39))
		r, store := ranker(), toolsindex.NewStore(db)
		r.Index = func() *toolsindex.Store { return store }
		ranked := r.RankTools(context.Background(), intent, []float32{1}, nil, 5)
		out := make([]string, 0, len(ranked))
		for _, m := range ranked {
			out = append(out, m.Name)
		}
		return out
	}
	if got := names("zxqvkplorb"); len(got) != 0 {
		t.Errorf("a made-up word found %v", got)
	}
	if got := names("how many rows are there"); !slices.Equal(got, []string{"trino_query"}) {
		t.Errorf("a question found %v, want the near tool alone", got)
	}
	if got := names("portal"); !slices.Equal(got, []string{"manage_asset"}) {
		t.Errorf("a word found %v, want the tool that holds it", got)
	}
}

func TestSchemaOfAndZero(t *testing.T) {
	if schemaOf(nil) != nil || schemaOf(&mcp.Tool{}) != nil {
		t.Error("a tool with no schema has one")
	}
	if schemaOf(&mcp.Tool{InputSchema: struct {
		Type string `json:"type"`
	}{"object"}})["type"] != "object" {
		t.Error("a struct schema did not decode")
	}
	if !zero([]float32{0, 0}) || zero([]float32{0, 1}) {
		t.Error("zero misread")
	}
}
