package threads

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// TestApplyThreadFilterConditions checks the SQL conditions for the #618 filter
// additions (standalone inclusion, unresolved, author exclusion) and the
// existing target-id OR, by building the query and inspecting the SQL/args.
func TestApplyThreadFilterConditions(t *testing.T) {
	tests := []struct {
		name      string
		filter    ThreadFilter
		wantSQL   []string
		wantArgs  []any
		absentSQL []string
	}{
		{
			name:      "empty filter adds no conditions",
			filter:    ThreadFilter{},
			absentSQL: []string{"target_type", "status", "author_id"},
		},
		{
			name:    "unresolved excludes terminal statuses",
			filter:  ThreadFilter{Unresolved: true},
			wantSQL: []string{"t.status NOT IN"},
			// resolved + wont_fix are the two terminal statuses.
			wantArgs: []any{ThreadStatusResolved, ThreadStatusWontFix},
		},
		{
			name:    "exclude author by id and email",
			filter:  ThreadFilter{ExcludeAuthorID: "u1", ExcludeAuthorEmail: "U1@Example.com"},
			wantSQL: []string{"t.author_id <>", "LOWER(t.author_email) <> LOWER("},
		},
		{
			name:    "include standalone alone matches the channel",
			filter:  ThreadFilter{IncludeStandalone: true},
			wantSQL: []string{"t.target_type ="},
			// the standalone OR term binds the standalone discriminator
			wantArgs: []any{targetTypeStandalone},
		},
		{
			name: "artifact ids OR standalone",
			filter: ThreadFilter{
				TargetAssetIDs:    []string{"a1", "a2"},
				IncludeStandalone: true,
			},
			wantSQL: []string{"t.asset_id IN", "t.target_type ="},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			qb := applyThreadFilter(psq.Select("t.id").From("portal_threads t"), tt.filter)
			sql, args, err := qb.ToSql()
			require.NoError(t, err)
			for _, want := range tt.wantSQL {
				assert.Contains(t, sql, want, "sql: %s", sql)
			}
			for _, absent := range tt.absentSQL {
				assert.NotContains(t, sql, absent, "sql: %s", sql)
			}
			for _, wantArg := range tt.wantArgs {
				assert.Contains(t, args, wantArg, "args: %v", args)
			}
		})
	}
}

// TestApplyThreadFilterExcludeAuthorEmailLowercases verifies the excluded email
// is matched case-insensitively (mirrors the inclusive author filter).
func TestApplyThreadFilterExcludeAuthorEmailLowercases(t *testing.T) {
	qb := applyThreadFilter(psq.Select("t.id").From("portal_threads t"),
		ThreadFilter{ExcludeAuthorEmail: "Owner@Example.com"})
	sql, args, err := qb.ToSql()
	require.NoError(t, err)
	assert.True(t, strings.Contains(sql, "LOWER(t.author_email) <> LOWER("), "sql: %s", sql)
	assert.Contains(t, args, "Owner@Example.com")
}

// The mentions inbox matches events by jsonb containment on the indexed
// mentions array, with the address normalized the same way the write path
// stores it.
func TestApplyThreadFilterMention(t *testing.T) {
	qb := applyThreadFilter(psq.Select("t.id").From("portal_threads t"),
		ThreadFilter{MentionedEmail: "Marcus.Johnson@Example.com"})
	sql, args, err := qb.ToSql()
	require.NoError(t, err)

	assert.Contains(t, sql, "EXISTS (SELECT 1 FROM portal_thread_events e", "sql: %s", sql)
	assert.Contains(t, sql, "e.metadata -> 'mentions' @>", "sql: %s", sql)
	assert.Contains(t, args, `["marcus.johnson@example.com"]`,
		"the filter binds the same lower-cased address the write path records")
}

func TestApplyThreadFilterMention_AbsentWithoutAnAddress(t *testing.T) {
	sql, _, err := applyThreadFilter(psq.Select("t.id").From("portal_threads t"), ThreadFilter{}).ToSql()
	require.NoError(t, err)
	assert.NotContains(t, sql, "mentions", "sql: %s", sql)
}

// The session-start notice digest (#1278) asks for threads that MOVED since the
// caller was last briefed, which is an event-level question: the thread's own
// updated_at moves for reasons that are not new feedback.
func TestApplyThreadFilterActivityAfter(t *testing.T) {
	after := time.Date(2026, 8, 10, 9, 0, 0, 0, time.UTC)
	qb := applyThreadFilter(psq.Select("t.id").From("portal_threads t"),
		ThreadFilter{ActivityAfter: &after})
	sql, args, err := qb.ToSql()
	require.NoError(t, err)

	assert.Contains(t, sql, "EXISTS (SELECT 1 FROM portal_thread_events ea", "sql: %s", sql)
	assert.Contains(t, sql, "ea.thread_id = t.id", "sql: %s", sql)
	assert.Contains(t, sql, "ea.created_at >", "sql: %s", sql)
	assert.Contains(t, args, after)
}

// The caller's own reply is not activity awaiting the caller, so the author
// exclusion has to reach INSIDE the EXISTS. Excluding only at thread level
// would leave a thread someone else opened re-raised by the owner's own answer.
func TestApplyThreadFilterActivityAfterExcludesTheCallersOwnEvents(t *testing.T) {
	after := time.Date(2026, 8, 10, 9, 0, 0, 0, time.UTC)
	qb := applyThreadFilter(psq.Select("t.id").From("portal_threads t"), ThreadFilter{
		ActivityAfter:      &after,
		ExcludeAuthorID:    "u1",
		ExcludeAuthorEmail: "Owner@Example.com",
	})
	sql, args, err := qb.ToSql()
	require.NoError(t, err)

	assert.Contains(t, sql, "ea.author_id <>", "sql: %s", sql)
	assert.Contains(t, sql, "LOWER(ea.author_email) <> LOWER(", "sql: %s", sql)
	assert.Contains(t, args, "u1")
	assert.Contains(t, args, "Owner@Example.com")
}

func TestApplyThreadFilterActivityAfter_AbsentWithoutAnInstant(t *testing.T) {
	sql, _, err := applyThreadFilter(psq.Select("t.id").From("portal_threads t"), ThreadFilter{}).ToSql()
	require.NoError(t, err)
	assert.NotContains(t, sql, "portal_thread_events ea", "sql: %s", sql)
}

// A list and its count leave out the threads on pages the caller may not read,
// and the topics of projects they do not open, and ask nothing more of a caller
// who reads everything.
func TestOnReadable(t *testing.T) {
	render := func() (string, []any) {
		sql, args, err := onReadable(context.Background(), psq.Select("t.id").From("portal_threads t").Where("t.status = ?", "open")).ToSql()
		require.NoError(t, err)
		return sql, args
	}
	sql, _ := render()
	assert.NotContains(t, sql, "portal_knowledge_pages")
	assert.NotContains(t, sql, "project_id")

	knowledgepage.SetProjectScope(func(context.Context) knowledgepage.ProjectAccess {
		return knowledgepage.ProjectAccess{Projects: []string{"prj_1"}}
	})
	t.Cleanup(func() { knowledgepage.SetProjectScope(nil) })
	sql, args := render()
	assert.Contains(t, sql, "t.knowledge_page_id IS NULL OR EXISTS (SELECT 1 FROM portal_knowledge_pages WHERE portal_knowledge_pages.id = t.knowledge_page_id AND (project_id IS NULL OR project_id = ANY($2)))")
	assert.Contains(t, sql, "(t.project_id IS NULL OR t.project_id = ANY($3))")
	assert.Len(t, args, 3)

	knowledgepage.SetVendorScope(func(context.Context) knowledgepage.VendorAccess {
		return knowledgepage.VendorAccess{Catalogs: []string{"vectorline"}}
	})
	t.Cleanup(func() { knowledgepage.SetVendorScope(nil) })
	sql, args = render()
	assert.Contains(t, sql, "vendor_catalog = ANY($2)")
	assert.Contains(t, sql, "project_id = ANY($3)")
	assert.Contains(t, sql, "t.project_id = ANY($4)")
	assert.Len(t, args, 4)
}
