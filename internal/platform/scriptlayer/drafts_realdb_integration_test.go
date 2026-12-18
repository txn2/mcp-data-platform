//go:build integration

package scriptlayer

// The real-schema proof for #3167 and #3168: the edits a test is sent kept in
// script_pending_changes and read by the next call, a dry run leaving the row
// as it was, and one patch saving it with the summary and who agreed on the
// version.

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptrec"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

func TestRealDB_APendingChangeIsDraftedAndSavedInOneCall(t *testing.T) {
	db := testdb.New(t)
	ctx := authorCtx()
	h := New(Config{DB: db})
	created := resultFields(t, call(t, h, ctx, manageScriptInput{Command: cmdCreate, Name: "nightly", Source: behavior(1)}))
	require.Equal(t, "created", created[fieldStatus], created)
	id, _ := created["id"].(string)
	data, err := scriptrec.Encode(&scriptrec.Recording{Header: scriptrec.Header{RunID: "dpx_real"}})
	require.NoError(t, err)
	require.NoError(t, h.recordings.Save(context.Background(), scriptrec.Stored{Data: data, Meta: scriptrec.Meta{
		RunID: "dpx_real", ScriptID: id, ScriptName: "nightly", Kind: scriptrec.KindRun, RecordedBy: "jane@example.com", Version: 1, Succeeded: true,
	}}))
	row := func() (source, fields string) {
		t.Helper()
		require.NoError(t, db.QueryRowContext(ctx, `SELECT source, fields::text FROM script_pending_changes WHERE script_id = $1 AND author = 'jane@example.com'`, id).
			Scan(&source, &fields))
		return source, fields
	}

	failing := resultFields(t, call(t, h, ctx, manageScriptInput{Command: cmdTest, Name: "nightly", Edits: edits(`result, {"v": 1}`, `result, {"v": 2}`), Tags: []string{"kept"}}))
	assert.Equal(t, false, failing["ok"])
	source, fields := row()
	assert.Contains(t, source, `result, {"v": 2}`)
	assert.Contains(t, fields, "kept")

	fix := edits(`result({"v": 1})`, `result({"v": 2})`)
	dry := resultFields(t, call(t, h, ctx, manageScriptInput{Command: cmdPatch, Name: "nightly", DryRun: true, Edits: fix}))
	assert.Equal(t, true, dry["change_needed"], dry)
	assert.Equal(t, []any{"dpx_real"}, dry["replayed"])
	after, _ := row()
	assert.Equal(t, source, after, "a dry run leaves the pending change as it was")

	saved := resultFields(t, call(t, h, ctx, manageScriptInput{
		Command: cmdPatch, Name: "nightly", Edits: fix, ChangeSummary: "Publishes two.", UserAgreed: true,
	}))
	require.Equal(t, "updated", saved[fieldStatus], saved)
	var left int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM script_pending_changes`).Scan(&left))
	assert.Zero(t, left)
	history := resultFields(t, call(t, h, ctx, manageScriptInput{Command: cmdVersions, Name: "nightly"}))
	versions, _ := history["versions"].([]any)
	require.Len(t, versions, 2)
	newest, _ := versions[0].(map[string]any)
	assert.Equal(t, "Publishes two.", newest["change_summary"])
	assert.Equal(t, "jane@example.com", newest["change_agreed_by"])
}
