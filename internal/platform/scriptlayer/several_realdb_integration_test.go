//go:build integration

package scriptlayer

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptlayer/several"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestRealDB_OneChangeAcrossSeveralScripts is #3200 through the tool and the
// real store: a refused script saves none and keeps nothing, one patch saves
// all and each version lists the others, and calls that overlap leave each
// script at a version one of them reported.
func TestRealDB_OneChangeAcrossSeveralScripts(t *testing.T) {
	db := testdb.New(t)
	h, ctx := New(Config{DB: db}), authorCtx()
	names := several.Names{"orders-export", "orders-rollup", "orders-sync"}
	for _, name := range names {
		out := resultFields(t, call(t, h, ctx, manageScriptInput{Command: cmdCreate, Name: name, Source: tested(inMain(`print("start")`))}))
		require.Equal(t, "created", out[fieldStatus], out)
	}
	rows := func(query string) (n int) {
		t.Helper()
		require.NoError(t, db.QueryRowContext(ctx, query).Scan(&n))
		return n
	}

	refused := resultFields(t, call(t, h, ctx, manageScriptInput{Command: cmdPatch, Named: several.Named{Scripts: several.List{
		{Name: names[0], Edits: replace("start", "one")}, {Name: names[1], Edits: replace("absent", "one")},
	}}}))
	assert.Equal(t, "invalid", refused[fieldStatus], refused)
	assert.Equal(t, 3, rows(`SELECT count(*) FROM script_versions`))
	assert.Zero(t, rows(`SELECT count(*) FROM script_pending_changes`))

	saved := resultFields(t, call(t, h, ctx, manageScriptInput{
		Command: cmdPatch, Named: several.Named{Names: names}, Edits: replace("start", "round-0"), ChangeSummary: "Prints the round.", UserAgreed: true,
	}))
	require.Equal(t, "updated", saved[fieldStatus], saved)
	history := resultFields(t, call(t, h, ctx, manageScriptInput{Command: cmdVersions, Name: names[1]}))
	versions, _ := history["versions"].([]any)
	require.Len(t, versions, 2)
	newest, _ := versions[0].(map[string]any)
	assert.Equal(t, "Prints the round.", newest["change_summary"])
	together, _ := newest["saved_together"].(map[string]any)
	assert.EqualValues(t, 0, together["others"])
	listed, _ := together["scripts"].([]any)
	require.Len(t, listed, 3)
	first, _ := listed[0].(map[string]any)
	assert.Equal(t, names[1], first["name"], "the script whose history it is comes first")

	want := 2
	for round := range 5 {
		answers := make([]*mcp.CallToolResult, 2)
		var both sync.WaitGroup
		for i := range answers {
			both.Go(func() {
				in := manageScriptInput{
					Command: cmdPatch, Named: several.Named{Names: several.Names{names[i], names[2]}},
					Edits: replace("round-", "saved, round-"),
				}
				answers[i], _, _ = h.handleManageScript(ctx, in)
			})
		}
		both.Wait()
		for _, res := range answers {
			if !res.IsError {
				require.Equal(t, "updated", resultFields(t, res)[fieldStatus])
				want++
				continue
			}
			assert.Contains(t, resultText(res), names[2]+`" changed`)
		}
		shared := resultFields(t, call(t, h, ctx, manageScriptInput{Command: cmdGet, Name: names[2]}))
		assert.EqualValues(t, want, shared["version"], "round %d", round)
	}
	source := fmt.Sprint(resultFields(t, call(t, h, ctx, manageScriptInput{Command: cmdGet, Name: names[2]}))["source"])
	assert.Equal(t, want-2, strings.Count(source, "saved, "), "every call that saved left its text, and no other did")
}
