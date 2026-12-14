package notifylayer

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
)

func TestScriptOutputs_ReadsOneScriptsOwn(t *testing.T) {
	assert.Nil(t, NewScriptOutputs(nil))
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	store := NewScriptOutputs(db)

	mock.ExpectQuery("SELECT a.id, a.idempotency_key").WithArgs("s1", "script:s1:", "script:", "weekly", maxNamedOutputs+1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "key"}).AddRow("a1", "script:s1:weekly").AddRow("a2", "script:s1:by: region"))
	got, err := store.Outputs(context.Background(), "s1", "weekly")
	require.NoError(t, err)
	assert.Equal(t, []ScriptOutput{{Name: "weekly", AssetID: "a1"}, {Name: "by: region", AssetID: "a2"}}, got)

	mock.ExpectQuery("SELECT a.id").WillReturnError(errors.New("down"))
	_, err = store.Outputs(context.Background(), "s1", "weekly")
	require.ErrorContains(t, err, "reading the script's outputs")
	mock.ExpectQuery("SELECT a.id").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("a1"))
	_, err = store.Outputs(context.Background(), "s1", "weekly")
	require.Error(t, err)
	mock.ExpectQuery("SELECT a.id").WillReturnRows(sqlmock.NewRows([]string{"id", "key"}).AddRow("a1", "k").RowError(0, errors.New("cut")))
	_, err = store.Outputs(context.Background(), "s1", "weekly")
	require.Error(t, err)
}

// outputsOf answers for the scripts it holds, by id.
type outputsOf map[string][]ScriptOutput

func (o outputsOf) Outputs(_ context.Context, scriptID, _ string) ([]ScriptOutput, error) {
	if scriptID == "broken" {
		return nil, errors.New("down")
	}
	return o[scriptID], nil
}

func TestNamedOutput(t *testing.T) {
	many := make([]ScriptOutput, maxNamedOutputs+1)
	for i := range many {
		many[i] = ScriptOutput{Name: "day-" + strings.Repeat("x", i), AssetID: "a"}
	}
	h := &Handle{cfg: Config{Outputs: outputsOf{"s1": {{Name: "weekly", AssetID: "a1"}, {Name: "daily", AssetID: "a2"}}, "busy": many}}}
	for _, tc := range []struct{ script, name, id, hint string }{
		{"", "weekly", "", ""},
		{"s1", "weekly", "a1", ""},
		{"s1", "monthly", "", `; this script's outputs are "weekly", "daily"`},
		{"s2", "weekly", "", "; this script has written no outputs of its own"},
	} {
		id, hint, err := h.namedOutput(scriptsession.WithScript(context.Background(), tc.script), tc.name)
		require.NoError(t, err)
		assert.Equal(t, tc.id, id, "%s %s", tc.script, tc.name)
		assert.Equal(t, tc.hint, hint, "%s %s", tc.script, tc.name)
	}
	_, hint, err := h.namedOutput(scriptsession.WithScript(context.Background(), "busy"), "other")
	require.NoError(t, err)
	assert.True(t, strings.HasSuffix(hint, " and more"), hint)
	assert.Equal(t, maxNamedOutputs, strings.Count(hint, `"day-`))
	_, _, err = h.namedOutput(scriptsession.WithScript(context.Background(), "broken"), "weekly")
	require.Error(t, err)
	_, hint, err = (&Handle{}).namedOutput(scriptsession.WithScript(context.Background(), "s1"), "weekly")
	require.NoError(t, err)
	assert.Empty(t, hint)
}
