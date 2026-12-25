//go:build integration

package textsapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	configpg "github.com/txn2/mcp-data-platform/pkg/configstore/postgres"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

const (
	desKey = "server.description"
	insKey = "server.agent_instructions"
)

func ask(t *testing.T, c *Config, method, path, body string, into any) int {
	t.Helper()
	mux := http.NewServeMux()
	Register(mux, func(h http.Handler) http.Handler { return h }, c)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), method, "/api/v1/admin/texts/"+path, strings.NewReader(body)))
	if into != nil {
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), into))
	}
	return w.Code
}

func TestTexts_RealDB(t *testing.T) {
	db := testdb.New(t)
	store := configpg.New(db)
	original := map[string]string{insKey: "Weeks start on Monday."}
	inForce := func(key string) func(context.Context) string {
		return func(ctx context.Context) string {
			if e, err := store.Get(ctx, key); err == nil {
				return e.Value
			}
			return original[key]
		}
	}
	c := &Config{
		DB: db, Name: "acme", Editable: true, Originals: original, Description: inForce(desKey), Instructions: inForce(insKey),
		DescriptionKey: desKey, InstructionsKey: insKey,
		Tools: func() []string { return []string{"search", "trino_query", "trino_describe_table"} },
		Personas: func() []*persona.Persona {
			return []*persona.Persona{
				{Name: "plain"},
				{Name: "store", DisplayName: "Store manager", Context: persona.ContextOverrides{DescriptionPrefix: "You sell.", AgentInstructionsSuffix: "Be kind."}},
				{Name: "finance", Context: persona.ContextOverrides{AgentInstructionsOverride: "Only money.", AgentInstructionsSuffix: "Not used."}},
			}
		},
	}
	var got Text
	ask(t, c, "GET", "instructions", "", &got)
	assert.Equal(t, "file", got.Origin)
	assert.Equal(t, "0", got.Version)
	assert.Equal(t, 32768, got.MaxBytes)
	assert.Equal(t, []Persona{{Name: "finance", Title: "finance", Does: "replaces", Text: "Only money."}, {Name: "store", Title: "Store manager", Does: "after", Text: "Be kind."}}, got.Personas)
	require.NotEmpty(t, got.Rules)
	for _, r := range got.Rules {
		assert.NotEmpty(t, r.Short)
		assert.Contains(t, got.Baseline, r.Text)
	}
	var vs Versions
	ask(t, c, "GET", "instructions/versions", "", &vs)
	assert.Empty(t, vs.Items)

	require.NoError(t, store.Set(t.Context(), insKey, "Use trino_explain and trino_table_list.", "dana@example.com"))
	ask(t, c, "GET", "instructions", "", &got)
	assert.Equal(t, "portal", got.Origin)
	assert.Equal(t, "dana@example.com", got.ChangedBy)
	assert.NotEqual(t, "0", got.Version)
	assert.Equal(t, "Weeks start on Monday.", got.Original)
	assert.Equal(t, []Unknown{{Name: "trino_explain", Use: "trino_query with EXPLAIN (TYPE ...)"}, {Name: "trino_table_list"}}, got.UnknownTools)
	require.NoError(t, store.Delete(t.Context(), insKey, "ben@example.com"))
	ask(t, c, "GET", "instructions", "", &got)
	assert.Equal(t, "file", got.Origin)
	ask(t, c, "GET", "instructions/versions", "", &vs)
	require.Len(t, vs.Items, 3)
	assert.True(t, vs.Items[0].Original)
	assert.Equal(t, "Weeks start on Monday.", vs.Items[0].Start)
	assert.Equal(t, "Use trino_explain and trino_table_list.", vs.Items[1].Start)
	assert.Equal(t, "original", vs.Items[2].ID)

	var des Text
	ask(t, c, "GET", "description", "", &des)
	assert.Equal(t, "none", des.Origin)
	assert.Empty(t, des.Rules)
	assert.Equal(t, []Persona{{Name: "store", Title: "Store manager", Does: "before", Text: "You sell."}}, des.Personas)

	var checked Checked
	ask(t, c, "POST", "instructions/check", `{"value":"Use trino_explain."}`, &checked)
	assert.Equal(t, Checked{Bytes: 18, UnknownTools: []Unknown{{Name: "trino_explain", Use: "trino_query with EXPLAIN (TYPE ...)"}}}, checked)
	ask(t, c, "POST", "instructions/check", `{"value":"`+strings.Repeat("a ", 20000)+`"}`, &checked)
	assert.NotEmpty(t, checked.TooLong)

	for path, want := range map[string]int{"GET other": 404, "GET other/versions": 404, "POST other/check": 404, "POST description/check": 400} {
		method, address, _ := strings.Cut(path, " ")
		assert.Equal(t, want, ask(t, c, method, address, "", nil), path)
	}
	require.NoError(t, db.Close())
	assert.Equal(t, 500, ask(t, c, "GET", "description", "", nil))
	assert.Equal(t, 500, ask(t, c, "GET", "description/versions", "", nil))
	c.DB = nil
	assert.Equal(t, 200, ask(t, c, "GET", "description", "", nil))
	assert.Equal(t, 200, ask(t, c, "GET", "description/versions", "", nil))
}
