package scriptlayer

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/script"
)

// seedThree gives jane two scripts and bob one, each with a long description.
func seedThree(t *testing.T, h *Handle) {
	t.Helper()
	long := strings.Repeat("A paragraph about what this does. ", 40)
	call(t, h, authorCtx(), manageScriptInput{Command: cmdCreate, Name: "a-jane", Description: long, Source: tested(inMain("print(1)\n"))})
	call(t, h, authorCtx(), manageScriptInput{Command: cmdCreate, Name: "b-jane", Description: long, Source: tested(inMain("print(1)\n"))})
	call(t, h, callerCtx("bob@example.com", "analyst"), manageScriptInput{
		Command: cmdCreate, Name: "c-bob", Description: long, Source: tested(inMain("print(1)\n")),
	})
}

func TestList_OwnerEmailNarrowsToThatPerson(t *testing.T) {
	h, _ := newHandle()
	seedThree(t, h)
	fields := resultFields(t, call(t, h, callerCtx("bob@example.com", "analyst"), manageScriptInput{Command: cmdList, OwnerEmail: "jane@example.com"}))
	assert.ElementsMatch(t, []string{"a-jane", "b-jane"}, listedNames(t, fields), "any caller lists another person's scripts by owner")
	_, cut := fields["total"]
	assert.False(t, cut, "a list the limit did not cut carries no total")
}

func TestList_BriefLeavesOutDescriptions(t *testing.T) {
	h, _ := newHandle()
	seedThree(t, h)
	brief := call(t, h, authorCtx(), manageScriptInput{Command: cmdList, Brief: true})
	full := call(t, h, authorCtx(), manageScriptInput{Command: cmdList})
	fields := resultFields(t, brief)
	items, ok := fields["scripts"].([]any)
	require.True(t, ok)
	require.Len(t, items, 3)
	for _, item := range items {
		row, ok := item.(map[string]any)
		require.True(t, ok)
		_, has := row["description"]
		assert.False(t, has, "a brief row has no description")
		for _, k := range []string{"name", "display_name", "owner_email", "category", "tags", "status", "version"} {
			assert.Contains(t, row, k)
		}
	}
	b, err := json.Marshal(brief)
	require.NoError(t, err)
	f, err := json.Marshal(full)
	require.NoError(t, err)
	assert.Less(t, len(b)*3, len(f), "the brief answer does not grow with the descriptions")
}

func TestList_CutListReportsTotal(t *testing.T) {
	h, _ := newHandle()
	seedThree(t, h)
	fields := resultFields(t, call(t, h, authorCtx(), manageScriptInput{Command: cmdList, Limit: 2}))
	assert.EqualValues(t, 2, fields["count"])
	assert.EqualValues(t, 3, fields["total"], "a list cut by its limit says how many matched")
	assert.Equal(t, true, fields["truncated"])
	assert.Contains(t, fields["message"], "2 of 3")

	fields = resultFields(t, call(t, h, authorCtx(), manageScriptInput{Command: cmdList, Limit: 3}))
	_, has := fields["total"]
	assert.False(t, has, "a limit that equals the matches cuts nothing")
}

// countFails is a store whose Count fails, so a cut list cannot state a total.
type countFails struct{ *memStore }

func (countFails) Count(context.Context, script.ListFilter) (int, error) {
	return 0, errors.New("database unavailable")
}

func TestList_CountFailureLeavesTheListAsItIs(t *testing.T) {
	store := newMemStore()
	h := New(Config{Store: countFails{store}})
	seedThree(t, h)
	fields := resultFields(t, call(t, h, authorCtx(), manageScriptInput{Command: cmdList, Limit: 2}))
	assert.EqualValues(t, 2, fields["count"])
	_, has := fields["total"]
	assert.False(t, has, "no total is stated when it cannot be counted")
}
