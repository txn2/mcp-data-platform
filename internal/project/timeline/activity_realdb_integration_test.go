//go:build integration

package timeline

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
)

// opening is acme with work: an epic, and an item closed twice, and a file of
// the project.
func opening(t *testing.T) *Service {
	t.Helper()
	s, db, _ := acme(t)
	s.Names = func(_ context.Context, _ []string) (map[string]string, error) {
		return map[string]string{dana: "Dana Shah", priya: "Zoë Ångström-Núñez"}, nil
	}
	for _, q := range []string{
		`UPDATE project_events SET created_at = '2026-12-02T00:00:00Z' WHERE action = 'member_added'`,
		`UPDATE projects SET work_key = 'OPS' WHERE id = 'prj_a'`,
		`INSERT INTO portal_knowledge_pages (id, title, project_id, work_kind) VALUES ('ep', 'Open the store', 'prj_a', 'epic'), ('w1', 'Order the tills', 'prj_a', 'work_item')`,
		`INSERT INTO project_work (page_id, project_id, kind, number, epic_id) VALUES ('ep', 'prj_a', 'epic', 40, NULL), ('w1', 'prj_a', 'work_item', 41, 'ep')`,
		`INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, position, text_value, set_by) VALUES ('iv1', 'knowledge_page', 'w1', 'atr_work_outcome', 0, 'ato_work_done', 'dana@example.com')`,
		`INSERT INTO project_events (project_id, action, actor, by_agent, subject_kind, subject_id, from_value, to_value, created_at) VALUES
			('prj_a', 'work_due', 'dana@example.com', FALSE, 'work_item', 'w1', '2026-12-11', '2026-12-18', '2026-12-10T09:00:00Z'),
			('prj_a', 'work_assigned', 'dana@example.com', TRUE, 'work_item', 'w1', '', 'priya@example.com', '2026-12-10T10:00:00Z'),
			('prj_a', 'work_moved', 'dana@example.com', FALSE, 'work_item', 'w1', '', 'ep', '2026-12-10T11:00:00Z'),
			('prj_a', 'work_state', 'dana@example.com', FALSE, 'work_item', 'w1', 'todo', 'closed', '2026-12-11T09:00:00Z'),
			('prj_a', 'work_state', 'dana@example.com', FALSE, 'work_item', 'w1', 'closed', 'todo', '2026-12-11T10:00:00Z'),
			('prj_a', 'work_state', 'priya@example.com', FALSE, 'work_item', 'w1', 'todo', 'closed', '2026-12-11T11:00:00Z'),
			('prj_b', 'described', 'dana@example.com', FALSE, 'project', '', '', '', '2026-12-11T12:00:00Z')`,
		`INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub)
			VALUES ('plan', 'project', 'prj_a', '', 'plan.pdf', 'Drawings', '', 'application/pdf', 1, 'k', 'mcp:resource:plan', 'u'),
			       ('gone', 'project', 'prj_a', '', 'gone.pdf', 'Thrown away', '', 'application/pdf', 1, 'k', 'mcp:resource:gone', 'u'),
			       ('other', 'project', 'prj_b', '', 'other.pdf', 'Elsewhere', '', 'application/pdf', 1, 'k', 'mcp:resource:other', 'u')`,
		`UPDATE resources SET deleted_at = NOW() WHERE id = 'gone'`,
		`INSERT INTO resource_versions (resource_id, version, mime_type, size_bytes, s3_key, uploader_sub, uploader_email, created_at)
			SELECT id, 1, 'application/pdf', 1, 'k', 'u', 'dana@example.com', '2026-12-13T09:00:00Z' FROM resources WHERE scope = 'project'`,
	} {
		_, err := db.Exec(q)
		require.NoError(t, err, q)
	}
	return s
}

func (a Ask) of(project string) Ask {
	a.Project = project
	if a.To.IsZero() {
		a.To = at(20, 0, 0)
	}
	return a
}

func asked(t *testing.T, s *Service, who string, a Ask) *Lines {
	t.Helper()
	out, err := s.Lines(context.Background(), project.Actor{Email: who}, a.of("prj_a"))
	require.NoError(t, err)
	return out
}

func sentences(l *Lines) []string {
	out := []string{}
	for _, l := range l.Lines {
		if l.Runs != nil {
			out = append(out, l.Runs.Name+" ran")
			continue
		}
		out = append(out, spoken(l.Said, nil))
	}
	return out
}

// TestLinesAreSentencesRealDB (#3322): work is a kind of its own, with its
// number; how an item ended stands at its last closing alone; the project's own
// file is there and one thrown away or of another project is not.
func TestLinesAreSentencesRealDB(t *testing.T) {
	s := opening(t)
	work := asked(t, s, dana, Ask{Kinds: []string{KindWork}})
	assert.Equal(t, []string{
		"closed OPS-41 Order the tills as done", "moved OPS-41 Order the tills from Closed to To Do", "closed OPS-41 Order the tills",
		"moved OPS-41 Order the tills to the epic Open the store", "assigned OPS-41 Order the tills to  priya@example.com",
		"changed the due date of OPS-41 Order the tills from December 11 2026-12-11 to December 18 2026-12-18",
	}, sentences(work))
	assert.Equal(t, Sum{Changes: 6}, work.Sum)
	assert.Equal(t, 6, work.Total)
	assert.Equal(t, []string{"uploaded Drawings"}, sentences(asked(t, s, dana, Ask{Kinds: []string{"resource"}, What: []string{"resource:up"}})))

	all := sentences(asked(t, s, dana, Ask{Limit: 500}))
	for _, want := range []string{
		"created the project", "added  priya@example.com to the team as Viewer", "added acme-preview to the project",
		"released acme-preview, release 13 to dev", "rolled acme-preview on prod back to release 13", "released version 22 of booking",
		"rolled booking on prod back to version 21", "saved version 3 of Logo options", "marked Logo options as final", "edited Booking flow",
		"restored version 1 of holidays.md", "saved version 2 of weekly-summary",
	} {
		assert.Contains(t, all, want)
	}
	assert.NotContains(t, all, "uploaded Thrown away")
	assert.NotContains(t, all, "edited the description")
	assert.Contains(t, sentences(asked(t, s, dana, Ask{Limit: 500, IncludeSubProjects: true})), "edited the description")
}

// TestABlockedItemSaysWhatItWaitsOnRealDB (#3735): the line of an item that went
// to Blocked has the reason under it, until its state changes again.
func TestABlockedItemSaysWhatItWaitsOnRealDB(t *testing.T) {
	s := opening(t)
	moved := func(from, to, at string) Line {
		_, err := s.DB.Exec(`INSERT INTO project_events (project_id, action, actor, subject_kind, subject_id, from_value, to_value, created_at)
			VALUES ('prj_a', 'work_state', 'dana@example.com', 'work_item', 'w1', $1, $2, $3)`, from, to, at)
		require.NoError(t, err)
		return asked(t, s, dana, Ask{Kinds: []string{KindWork}}).Lines[0]
	}
	_, err := s.DB.Exec(`INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, position, text_value, set_by)
		VALUES ('iv2', 'knowledge_page', 'w1', 'atr_work_blocked_reason', 0, 'The vendor is shut', 'dana@example.com')`)
	require.NoError(t, err)

	blocked := moved("closed", "blocked", "2026-12-11T12:30:00Z")
	assert.Equal(t, "moved OPS-41 Order the tills from Closed to Blocked", spoken(blocked.Said, nil))
	assert.Equal(t, "The vendor is shut", blocked.Note)

	assert.Empty(t, moved("blocked", "todo", "2026-12-11T13:00:00Z").Note)
	assert.Empty(t, asked(t, s, dana, Ask{Kinds: []string{KindWork}}).Lines[1].Note)
}

// TestThePagesOfAProjectAreInItsHistoryRealDB (#3323): a move, a delete and an
// undo, by the page's title, which a deleted page keeps.
func TestThePagesOfAProjectAreInItsHistoryRealDB(t *testing.T) {
	s := opening(t)
	for _, q := range []string{
		`INSERT INTO portal_knowledge_pages (id, title, project_id, deleted_at) VALUES ('kp_keys', 'Keys', 'prj_a', NULL), ('kp_old', 'Old prices', 'prj_a', NOW())`,
		`INSERT INTO project_events (project_id, action, actor, subject_kind, subject_id, to_value, created_at) VALUES
			('prj_a', 'page_moved', 'dana@example.com', 'project_page', 'kp_keys', 'kp_old', '2026-12-12T09:00:00Z'),
			('prj_a', 'page_deleted', 'dana@example.com', 'project_page', 'kp_old', '', '2026-12-12T10:00:00Z'),
			('prj_a', 'page_restored', 'dana@example.com', 'project_page', 'kp_none', '', '2026-12-12T11:00:00Z')`,
	} {
		_, err := s.DB.Exec(q)
		require.NoError(t, err)
	}
	pages := asked(t, s, dana, Ask{Kinds: []string{project.KindKnowledgePage}, What: []string{"knowledge_page:gone", "knowledge_page:state"}})
	assert.Equal(t, []string{"restored the page that no longer exists", "deleted the page Old prices", "moved the page Keys to another place in Knowledge"}, sentences(pages))
	old, err := s.List(context.Background(), project.Actor{Email: dana}, Query{Project: "prj_a", Zone: time.UTC, To: at(20, 0, 0), Actions: []string{"page_moved", "page_deleted"}})
	require.NoError(t, err)
	require.Len(t, old.Entries, 2)
	assert.Equal(t, "Deleted the page Old prices", old.Entries[0].Summary)
	assert.Equal(t, "/portal/projects/prj_a/knowledge/kp_keys", old.Entries[1].Path)
}

// TestEntriesOfALogAreInItsHistoryRealDB (#3712): the logbook and the item. An
// entry that is gone holds nothing to say (#3735).
func TestEntriesOfALogAreInItsHistoryRealDB(t *testing.T) {
	s := opening(t)
	for _, q := range []string{
		`INSERT INTO attribute_groups (id, key, label, kinds, is_log) VALUES ('agr_t', 'log/time', 'Time', '{log_entry}', TRUE)`,
		`INSERT INTO attributes (id, group_id, key, label, type, visibility) VALUES ('atr_h', 'agr_t', 'hours', 'Hours', 'duration', 'readers')`,
		`INSERT INTO project_events (project_id, action, actor, subject_kind, subject_id, from_value, to_value, created_at) VALUES
			('prj_a', 'log_on', 'dana@example.com', 'attribute_group', 'agr_t', '', '', '2026-12-12T08:00:00Z'),
			('prj_a', 'log_entry_added', 'dana@example.com', 'log_entry', 'ent_1', 'w1', 'agr_t', '2026-12-12T09:00:00Z'),
			('prj_a', 'log_entry_changed', 'dana@example.com', 'log_entry', 'ent_1', '', 'agr_t', '2026-12-12T10:00:00Z'),
			('prj_a', 'log_entry_removed', 'dana@example.com', 'log_entry', 'ent_1', 'none', 'agr_none', '2026-12-12T11:00:00Z'),
			('prj_a', 'log_closed', 'dana@example.com', 'attribute_group', 'agr_t', '', '2026-11-30', '2026-12-12T12:00:00Z'),
			('prj_a', 'log_opened', 'dana@example.com', 'attribute_group', 'agr_t', '2026-11-30', '', '2026-12-12T13:00:00Z')`,
	} {
		_, err := s.DB.Exec(q)
		require.NoError(t, err, q)
	}
	lines := asked(t, s, dana, Ask{What: []string{"work:log_add", "work:log_change", "work:log_remove", "project:log", "project:log_days"}})
	assert.Equal(t, []string{
		"opened all days of Time", "closed Time up to November 30 2026-11-30",
		"deleted an entry from a logbook that no longer exists on an item that no longer exists", "changed Time on the project",
		"recorded Time on OPS-41 Order the tills", "turned on Time",
	}, sentences(lines))
	assert.Equal(t, []string{KindWork, "log_add"}, []string{lines.Lines[4].Kind, lines.Lines[4].What})
	old, err := s.List(context.Background(), project.Actor{Email: dana}, Query{Project: "prj_a", Zone: time.UTC, To: at(20, 0, 0), Actions: []string{"log_on", "log_entry_added", "log_entry_changed", "log_entry_removed", "log_closed", "log_opened"}})
	require.NoError(t, err)
	said := []string{}
	for _, e := range old.Entries {
		said = append(said, e.Summary)
	}
	assert.Equal(t, []string{
		"Opened all days of Time", "Closed Time up to 2026-11-30",
		"Deleted an entry from a logbook that no longer exists on an item that no longer exists", "Changed Time on the project", "Recorded Time on OPS-41 Order the tills", "Turned on Time",
	}, said)
	assert.Equal(t, "/portal/projects/prj_a/work/OPS-41", old.Entries[4].Path)
}

// TestRunsAreCountedAndFailuresShownRealDB: a day stands where its last failed
// run started, with when they failed; days that did well are only counted.
func TestRunsAreCountedAndFailuresShownRealDB(t *testing.T) {
	s := opening(t)
	runs := Ask{Kinds: []string{"automation"}, What: []string{"automation:ran"}}
	got := asked(t, s, dana, runs)
	assert.Equal(t, Sum{Runs: 200, Failed: 3}, got.Sum)
	assert.Equal(t, 2, got.Total)
	assert.Equal(t, 160, got.QuietRuns)
	require.Len(t, got.Lines, 2)
	day := got.Lines[1]
	assert.Equal(t, at(2, 8, 30), day.At)
	assert.Equal(t, []any{20, 2, at(2, 0, 30), at(2, 7, 30), at(2, 8, 30)}, []any{day.Runs.Runs, day.Runs.Failed, day.Runs.First, day.Runs.FailedFrom.UTC(), day.Runs.FailedTo.UTC()})
	assert.True(t, day.Wrong, "a day with failed runs")
	runs.AllRuns = true
	got = asked(t, s, dana, runs)
	assert.Equal(t, []int{10, 0, 10}, []int{len(got.Lines), got.QuietRuns, got.Total})

	wrong := asked(t, s, dana, Ask{Wrong: true})
	assert.Equal(t, Sum{Changes: 2, RolledBack: 2, Runs: 3, Failed: 3}, wrong.Sum)
	assert.Equal(t, 4, wrong.Total)
	assert.Len(t, wrong.Lines, 4)

	list, err := s.Runs(context.Background(), project.Actor{Email: dana}, Query{Project: "prj_a", From: at(2, 0, 0), To: at(3, 0, 0), FailedFirst: true}, nightly)
	require.NoError(t, err)
	assert.Equal(t, []string{"failed", "failed", "succeeded"}, []string{list.Runs[0].Status, list.Runs[1].Status, list.Runs[2].Status})
	assert.NotEmpty(t, list.Runs[0].Why)
	assert.Equal(t, []string{"schedule", ""}, []string{list.Runs[0].Started, list.Runs[0].By}, "a schedule's runs name nobody")
}

// TestSearchAndPeopleRealDB: words are looked for in the sentence, the note and
// the names of people, and several people are asked for at once.
func TestSearchAndPeopleRealDB(t *testing.T) {
	s := opening(t)
	for q, want := range map[string]int{"tills DECEMBER 18": 1, "ångström closed": 1, "dana shah closed": 2, "from closed": 1, "booking form": 1, "tills nothing": 0, "nightly-import": 4} {
		got := asked(t, s, dana, Ask{Text: q, Limit: 500})
		assert.Len(t, got.Lines, want, q)
		assert.Equal(t, want, got.Total, q)
	}
	both := asked(t, s, dana, Ask{People: []string{dana, "PRIYA@example.com"}, Limit: 500})
	one := asked(t, s, dana, Ask{People: []string{priya}, Limit: 500})
	assert.Zero(t, both.Sum.Runs)
	assert.Greater(t, both.Sum.Changes, one.Sum.Changes)
	assert.Equal(t, Sum{Runs: 200, Failed: 3}, asked(t, s, dana, Ask{People: []string{Automations}}).Sum)
}

// TestPagesOfLinesRealDB: page after page holds every line once.
func TestPagesOfLinesRealDB(t *testing.T) {
	s := opening(t)
	whole := asked(t, s, dana, Ask{Limit: 500, AllRuns: true})
	seen, a := []string{}, Ask{Limit: 7, AllRuns: true}
	for {
		page := asked(t, s, dana, a)
		for _, l := range page.Lines {
			seen = append(seen, l.ID)
		}
		if a.Cursor = page.NextCursor; a.Cursor == "" {
			break
		}
	}
	ids := []string{}
	for _, l := range whole.Lines {
		ids = append(ids, l.ID)
	}
	assert.Equal(t, ids, seen)
	assert.Equal(t, whole.Total, len(seen))
}

// TestTableAndFiltersCountTheSameRealDB: the table, the list and the filters
// agree, and someone who opens none of the items sees and counts nothing of
// them.
func TestTableAndFiltersCountTheSameRealDB(t *testing.T) {
	s, ctx := opening(t), context.Background()
	for _, who := range []string{dana, priya} {
		a := Ask{Limit: 500, From: at(1, 0, 0)}
		table, err := s.Table(ctx, project.Actor{Email: who}, a.of("prj_a"))
		require.NoError(t, err)
		listed := asked(t, s, who, a)
		assert.Equal(t, listed.Sum, table.Sum, who)
		assert.Equal(t, "1d", table.Step)
		assert.Len(t, table.Cuts, 20)
		offered, err := s.Offer(ctx, project.Actor{Email: who}, a.of("prj_a"))
		require.NoError(t, err)
		kinds := 0
		for _, k := range offered.Kinds {
			kinds += k.Count
			assert.True(t, slices.ContainsFunc(table.Rows, func(r TableRow) bool { return r.Kind == k.Value }), k.Value)
		}
		assert.Equal(t, listed.Sum.Changes+listed.Sum.Runs, kinds)
		assert.Equal(t, offered.All, kinds)
		if who == priya {
			assert.Zero(t, listed.Sum.Runs)
			for _, l := range listed.Lines {
				assert.Contains(t, []string{"project", KindWork, "knowledge_page", "resource"}, l.Kind)
				assert.NotContains(t, spoken(l.Said, nil), "acme-preview")
			}
		}
	}
	// A range with nothing in it offers nothing, as empty lists: the page reads
	// each of them (#3627).
	none, err := s.Offer(ctx, project.Actor{Email: dana}, Ask{From: at(30, 0, 0), To: at(30, 1, 0)}.of("prj_a"))
	require.NoError(t, err)
	assert.NotNil(t, none.Kinds)
	assert.NotNil(t, none.What)
	assert.NotNil(t, none.People)

	_, err = s.Table(ctx, project.Actor{Email: nobody}, Ask{}.of("prj_a"))
	require.ErrorIs(t, err, project.ErrNotFound)

	late, err := s.Offer(ctx, project.Actor{Email: dana}, Ask{From: at(18, 0, 0)}.of("prj_a"))
	require.NoError(t, err)
	assert.Equal(t, at(17, 9, 0), late.Before.UTC(), "the newest change before a quiet time")
	assert.Zero(t, late.Wrong)
	assert.Contains(t, late.What, Count{Value: "work:close", Label: "closed", Count: 0})

	since, err := s.Lines(ctx, project.Actor{Email: dana}, Ask{Project: "prj_a"})
	require.NoError(t, err)
	assert.Equal(t, at(1, 0, 0), since.From)
	assert.True(t, since.To.After(time.Now()))
}
