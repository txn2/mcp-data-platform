//go:build integration

package postgres

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
)

// migrateValues runs migration 390 again over what a test stored as the
// release before did.
func migrateValues(t *testing.T, db *sql.DB) {
	t.Helper()
	raw, err := os.ReadFile("../../database/migrate/migrations/000390_prompt_values_and_requests.up.sql")
	require.NoError(t, err)
	_, err = db.ExecContext(context.Background(), string(raw))
	require.NoError(t, err)
}

// TestValuesMigration_RealDB: the texts of prompts change once to {{name}},
// only for the prompt's own values, and the text there was stays (#3429).
func TestValuesMigration_RealDB(t *testing.T) {
	db := testdb.New(t)
	store := New(db)
	ctx := context.Background()
	was := func(name, content, source string) *prompt.Prompt {
		p := &prompt.Prompt{
			Name: name, Content: "x", Scope: prompt.ScopeGlobal, Source: source, Enabled: true, OwnerEmail: "jane@example.com",
			Status: prompt.StatusApproved, Arguments: []prompt.Argument{{Name: "date"}, {Name: "region"}},
		}
		require.NoError(t, store.Create(ctx, p))
		for _, table := range []string{"UPDATE prompts SET content = $2 WHERE id = $1", "UPDATE prompt_versions SET content = $2 WHERE prompt_id = $1"} {
			_, err := db.ExecContext(ctx, table, p.ID, content)
			require.NoError(t, err)
		}
		return p
	}
	single := was("single", `On {date}, {"a": {region}}, not {other}`, prompt.SourceOperator)
	double := was("double", "On {{date}}", prompt.SourceOperator)
	both := was("both", "On {{date}}, {date}", prompt.SourceOperator)
	system := was("from-config", "On {date}", prompt.SourceSystem)
	proposed := *single
	proposed.Content = "Draft for {date}"
	draft, err := store.CreateDraftVersion(ctx, single.ID, &proposed, "sam@example.com")
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, "UPDATE prompt_versions SET content = 'Draft for {date}', text_only = FALSE WHERE version = $1", draft)
	require.NoError(t, err)

	migrateValues(t, db)
	migrateValues(t, db)

	for p, want := range map[*prompt.Prompt]string{
		single: `On {{date}}, {"a": {{region}}}, not {other}`,
		double: "On {{date}}", both: "On {{date}}, {{date}}", system: "On {date}",
	} {
		got, err := store.GetByID(ctx, p.ID)
		require.NoError(t, err)
		assert.Equal(t, want, got.Content, p.Name)
	}
	got, err := store.GetByID(ctx, single.ID)
	require.NoError(t, err)
	assert.Equal(t, 3, got.Version)
	versions, err := store.ListVersions(ctx, single.ID)
	require.NoError(t, err)
	require.Len(t, versions, 3)
	assert.Equal(t, prompt.VersionStatusApplied, versions[0].Status)
	assert.NotEmpty(t, versions[0].Note)
	assert.Equal(t, "Draft for {{date}}", versions[1].Content)
	assert.Equal(t, `On {date}, {"a": {region}}, not {other}`, versions[2].Content, "the text there was stays")
	none, err := store.ListVersions(ctx, double.ID)
	require.NoError(t, err)
	assert.Len(t, none, 1, "a prompt that needs no change gets no version")
}

// TestRequests_RealDB: a request keeps its person, words and time, ends with
// them, and leaves its refusal until the next one (#3428).
func TestRequests_RealDB(t *testing.T) {
	db := testdb.New(t)
	store := New(db)
	ctx := context.Background()
	p := &prompt.Prompt{Name: "stock", Content: "x", Scope: prompt.ScopePersonal, Source: prompt.SourceOperator, Enabled: true, OwnerEmail: "jane@example.com"}
	require.NoError(t, store.Create(ctx, p))

	require.NoError(t, p.ApplyPromotionRequest(prompt.ScopeGlobal, nil))
	p.RequestMessage = "All managers ask for it."
	require.NoError(t, store.Update(ctx, p))
	got, err := store.GetByID(ctx, p.ID)
	require.NoError(t, err)
	assert.Equal(t, "All managers ask for it.", got.RequestMessage)
	assert.Equal(t, "jane@example.com", got.RequestedBy)
	require.NotNil(t, got.RequestedAt)
	first := *got.RequestedAt

	got.Description = "A change does not restart the request"
	require.NoError(t, store.UpdateWithVersion(ctx, got, "jane@example.com"))
	got, err = store.GetByID(ctx, p.ID)
	require.NoError(t, err)
	assert.True(t, first.Equal(*got.RequestedAt))

	got.RefusePromotion("admin@example.com", "Name the table.", time.Now())
	require.NoError(t, store.Update(ctx, got))
	got, err = store.GetByID(ctx, p.ID)
	require.NoError(t, err)
	assert.Equal(t, "Name the table.", got.Refusal)
	assert.Equal(t, "admin@example.com", got.RefusedBy)
	assert.Empty(t, got.RequestMessage)
	assert.Nil(t, got.RequestedAt)

	// The release before knows none of these columns: its request must not
	// show the words of the one before it.
	_, err = db.ExecContext(ctx, "UPDATE prompts SET request_message = 'old', review_requested = TRUE WHERE id = $1", p.ID)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, "UPDATE prompts SET review_requested = FALSE, status = 'draft' WHERE id = $1", p.ID)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, "UPDATE prompts SET review_requested = TRUE, requested_scope = 'global' WHERE id = $1", p.ID)
	require.NoError(t, err)
	got, err = store.GetByID(ctx, p.ID)
	require.NoError(t, err)
	assert.Empty(t, got.RequestMessage)
	assert.Empty(t, got.Refusal, "a new request takes the old refusal away")
	assert.Equal(t, "jane@example.com", got.RequestedBy)
}

// TestPromptWrites_RealDB covers a name that is taken, a stale base and a
// replacing prompt that is deleted.
func TestPromptWrites_RealDB(t *testing.T) {
	store := New(testdb.New(t))
	ctx := context.Background()
	add := func(name string) *prompt.Prompt {
		p := &prompt.Prompt{
			Name: name, Content: "x", Scope: prompt.ScopeGlobal, Source: prompt.SourceOperator, Enabled: true,
			OwnerEmail: "jane@example.com", Status: prompt.StatusApproved,
		}
		require.NoError(t, store.Create(ctx, p))
		p, err := store.GetByID(ctx, p.ID)
		require.NoError(t, err)
		return p
	}
	a, b := add("a"), add("b")
	require.ErrorIs(t, store.Create(ctx, &prompt.Prompt{Name: "a", Content: "x", Scope: prompt.ScopeGlobal, Source: prompt.SourceOperator}), prompt.ErrNameTaken)
	renamed := *b
	renamed.Name = "a"
	require.ErrorIs(t, store.UpdateWithVersion(ctx, &renamed, "jane@example.com"), prompt.ErrNameTaken)

	opened := basedon.With(ctx, a.BaseVersion())
	changed := *a
	changed.Description = "Sam was first"
	require.NoError(t, store.UpdateWithVersion(opened, &changed, "sam@example.com"))
	mine := *a
	mine.Description = "Mine"
	err := store.UpdateWithVersion(opened, &mine, "jane@example.com")
	var stale *basedon.StaleError
	require.True(t, errors.As(err, &stale))
	assert.Equal(t, "sam@example.com", stale.By)
	_, err = store.CreateDraftVersion(opened, a.ID, &mine, "jane@example.com")
	require.True(t, errors.As(err, &stale))

	before := *a
	old, err := store.GetByID(ctx, a.ID)
	require.NoError(t, err)
	require.NoError(t, old.ApplyStatusTransition(prompt.StatusSuperseded, "b", "admin@example.com", true, time.Now()))
	require.NoError(t, prompt.LinkSuccessor(ctx, store, &before, old))
	require.NoError(t, store.Update(ctx, old))
	old, err = store.GetByID(ctx, a.ID)
	require.NoError(t, err)
	assert.Equal(t, b.ID, old.SupersededByID)
	require.NoError(t, store.DeleteByID(ctx, b.ID))
	old, err = store.GetByID(ctx, a.ID)
	require.NoError(t, err)
	assert.Empty(t, old.SupersededByID)
	assert.Equal(t, "b", old.SupersededBy, "the name stays to be read")
}

// TestARequestIsNotAnsweredByAnEdit_RealDB: an edit that gives a prompt to
// others while a request for that waits needs the version somebody read,
// wherever it comes from.
func TestARequestIsNotAnsweredByAnEdit_RealDB(t *testing.T) {
	store, ctx := New(testdb.New(t)), context.Background()
	p := &prompt.Prompt{
		Name: "weekly", Content: "x", Scope: prompt.ScopePersonal, Source: prompt.SourceOperator, Enabled: true,
		OwnerEmail: "jane@example.com", Status: prompt.StatusApproved, ReviewRequested: true, RequestedScope: prompt.ScopeGlobal,
	}
	require.NoError(t, store.Create(ctx, p))
	edit := func(ctx context.Context) error {
		before, err := store.GetByID(ctx, p.ID)
		require.NoError(t, err)
		after := *before
		after.Scope = prompt.ScopeGlobal
		_, err = prompt.ApplyEdit(ctx, store, before, &after, "admin@example.com")
		return err
	}
	var unread *basedon.NewerError
	require.ErrorAs(t, edit(ctx), &unread)
	now, err := store.GetByID(ctx, p.ID)
	require.NoError(t, err)
	assert.Equal(t, prompt.ScopePersonal, now.Scope)

	require.NoError(t, edit(basedon.With(ctx, now.BaseVersion())))
	now, err = store.GetByID(ctx, p.ID)
	require.NoError(t, err)
	assert.Equal(t, prompt.ScopeGlobal, now.Scope)
}
