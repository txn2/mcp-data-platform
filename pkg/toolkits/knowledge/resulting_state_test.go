package knowledge

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// An apply that changes a column's description reports that column's new
// curation in resulting_state, and one that raises an incident reports the
// dataset's incidents (#3111); a dataset-only change adds neither.
func TestApplyResultingStateCarriesColumnsAndIncidents(t *testing.T) {
	csStore := &spyChangesetStore{}
	tk := newApplyToolkit(t, &fullSpyStore{}, csStore, testCatalog())

	m, _ := applyOK(t, tk, csStore, ApplyChange{ChangeType: "update_description", Target: "column:amount", Detail: "In cents"})
	state := resultingState(t, m)
	cols, ok := state["columns"].(map[string]any)
	require.True(t, ok, "resulting_state carries the written column: %v", state)
	amount, ok := cols["amount"].(map[string]any)
	require.True(t, ok, "the column is a document: %v", cols)
	assert.Equal(t, "In cents", amount["description"])
	assert.Equal(t, []any{}, amount["tags"])
	assert.NotContains(t, state, "incidents")

	m, _ = applyOK(t, tk, csStore, ApplyChange{ChangeType: "flag_quality_issue", Detail: "Nulls in amount since Monday"})
	state = resultingState(t, m)
	incidents, ok := state["incidents"].([]any)
	require.True(t, ok, "resulting_state carries the incidents: %v", state)
	assert.NotEmpty(t, incidents)
	assert.NotContains(t, state, "columns")

	m, _ = applyOK(t, tk, csStore, ApplyChange{ChangeType: "add_tag", Detail: "finance"})
	state = resultingState(t, m)
	assert.NotContains(t, state, "columns")
	assert.NotContains(t, state, "incidents")
}

func TestWrittenParts(t *testing.T) {
	col := catalog.ColumnRef(testDataset, "amount").String()
	cols, inc := writtenParts([]catalog.Change{
		{Reference: col, Aspect: catalog.AspectDescription},
		{Reference: col, Aspect: catalog.AspectTags},
		{Reference: "not a reference"},
		{Reference: testDataset.String(), Aspect: catalog.AspectIncidents},
	})
	assert.Equal(t, []string{"amount"}, cols)
	assert.True(t, inc)
	assert.Equal(t, []catalog.Incident{}, nonNilIncidents(nil))
}

// resultingState is the answer's resulting_state document.
func resultingState(t *testing.T, m map[string]any) map[string]any {
	t.Helper()
	state, ok := m["resulting_state"].(map[string]any)
	require.True(t, ok, "the answer carries resulting_state: %v", m)
	return state
}
