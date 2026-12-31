//go:build integration

package timeline

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/project/timeline/change"
	"github.com/txn2/mcp-data-platform/internal/project/timeline/discussed"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
)

const (
	olga   = "olga@example.com" // comments, and is on no team
	mark   = "zebrafish"        // a word of an internal comment
	hidden = "salamander.pdf"   // a file of a comment that priya cannot open
)

// talking is opening with discussions: of the item OPS-41, of the epic and of a
// page, internal but for the epic's, and one of an item of the sub-project.
func talking(t *testing.T) (*Service, shared) {
	t.Helper()
	s := opening(t)
	s.Discussions = func(project.Actor) (reads, sharedOnly bool) { return true, false }
	run(t, s, `INSERT INTO portal_knowledge_pages (id, title, project_id, work_kind) VALUES ('w9', 'Pick the colors', 'prj_b', 'work_item')`,
		`INSERT INTO project_work (page_id, project_id, kind, number, epic_id) SELECT 'w9', 'prj_b', 'work_item', 7, page_id FROM project_work WHERE project_id = 'prj_b' AND kind = 'epic' LIMIT 1`,
		`UPDATE projects SET work_key = 'APP' WHERE id = 'prj_b'`,
		`INSERT INTO portal_threads (id, kind, target_type, knowledge_page_id, author_id, author_email, visibility) VALUES
			('th_item', 'comment', 'knowledge_page', 'w1', 'd', 'dana@example.com', 'internal'), ('th_epic', 'comment', 'knowledge_page', 'ep', 'p', 'priya@example.com', 'shared'),
			('th_page', 'comment', 'knowledge_page', 'notes', 'o', 'olga@example.com', 'internal'), ('th_sub', 'comment', 'knowledge_page', 'w9', 'd', 'dana@example.com', 'internal')`,
		`INSERT INTO portal_thread_events (id, thread_id, event_type, author_id, author_email, body, format, created_at) VALUES
			('ev_first', 'th_item', 'comment', 'd', 'dana@example.com', E'![](mcp:resource:shot)\n\nThe desk wants **January** first, says @priya(example.com).\n\nThe `+mark+` is for later.', 'markdown', '2026-12-14T09:00:00Z'),
			('ev_state', 'th_item', 'status_change', 'd', 'dana@example.com', 'answered', NULL, '2026-12-14T09:30:00Z'),
			('ev_epic', 'th_epic', 'comment', 'p', 'priya@example.com', E'2 * 3 * 4 stores\nthen the rest', NULL, '2026-12-14T10:00:00Z'),
			('ev_reply', 'th_epic', 'comment', 'd', 'dana@example.com', 'Agreed.', 'markdown', '2026-12-14T11:00:00Z'),
			('ev_page', 'th_page', 'comment', 'o', 'olga@example.com', '# Who may come first?', NULL, '2026-12-14T12:00:00Z'),
			('ev_sub', 'th_sub', 'comment', 'd', 'dana@example.com', 'Blue is taken.', 'markdown', '2026-12-14T13:00:00Z')`,
		`INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub) VALUES
			('shot', 'project', 'prj_a', 'discussions/ops-41', 'shot.png', 'shot.png', '', 'image/png', 1, 'k', 'mcp:resource:shot', 'u'),
			('quote', 'project', 'prj_a', 'discussions/ops-41', 'quote.pdf', 'quote.pdf', '', 'application/pdf', 1, 'k', 'mcp:resource:quote', 'u'),
			('waits', 'project', 'prj_a', 'discussions/ops-41', 'waits.png', 'waits.png', '', 'image/png', 1, 'k', 'mcp:resource:waits', 'u')`,
		`INSERT INTO resource_versions (resource_id, version, mime_type, size_bytes, s3_key, uploader_sub, uploader_email, created_at)
			SELECT id, 1, mime_type, 1, 'k', 'u', 'dana@example.com', '2026-12-14T08:58:00Z' FROM resources WHERE path = 'discussions/ops-41'`,
		`INSERT INTO portal_thread_files (page_id, event_id, resource_id, name, position) VALUES ('w1', 'ev_first', 'shot', 'shot.png', 0), ('w1', 'ev_first', 'quote', 'quote.pdf', 1),
			('w1', 'ev_first', 'plan', 'Drawings', 2), ('w1', 'ev_first', 'secret', '`+hidden+`', 3)`,
		`INSERT INTO portal_thread_uploads (resource_id, page_id, uploaded_by) VALUES ('waits', 'w1', 'dana@example.com')`,
	)
	items := s.Projects.Items.(shared)
	items.types = map[string]string{"resource/shot": "image/png", "resource/quote": "application/pdf", "resource/plan": "application/pdf", "resource/secret": "application/pdf"}
	items.names["resource/quote"], items.names["resource/plan"], items.names["resource/shot"], items.names["resource/secret"] = "quote.pdf", "Drawings", "shot.png", hidden
	for _, id := range []string{"shot", "quote", "plan"} {
		items.opens[dana][ref("resource", id)], items.opens[priya][ref("resource", id)] = Reach{}, Reach{}
	}
	items.opens[dana]["resource/secret"] = Reach{}
	s.Projects.Items, s.Histories = items, items
	return s, items
}

func run(t *testing.T, s *Service, statements ...string) {
	t.Helper()
	for _, q := range statements {
		_, err := s.DB.Exec(q)
		require.NoError(t, err, q)
	}
}

var onlyComments = Ask{What: []string{"work:comment", "knowledge_page:comment"}}

func said3735(l Line) string { return spoken(l.Said, nil) + " | " + l.Actor + " | " + l.Note }

func allSaid(l *Lines) []string {
	out := []string{}
	for _, l := range l.Lines {
		out = append(out, said3735(l))
	}
	return out
}

// TestCommentsAreLinesRealDB (#3735): a comment and a reply are lines with who,
// where and how they begin, counted in every place that counts, and what is
// said in a sub-project is there with the sub-projects.
func TestCommentsAreLinesRealDB(t *testing.T) {
	s, _ := talking(t)
	got := asked(t, s, dana, onlyComments)
	assert.Equal(t, []string{
		"commented on Launch notes | " + olga + " | Who may come first?",
		"replied to a comment on the epic Open the store | " + dana + " | Agreed.",
		"commented on the epic Open the store | " + priya + " | 2 * 3 * 4 stores",
		"commented on OPS-41 Order the tills with quote.pdf, Drawings, " + hidden + " | " + dana + " | The desk wants January first, says @priya(example.com).",
	}, allSaid(got))
	assert.Equal(t, []any{4, 4}, []any{got.Total, got.Sum.Changes})
	assert.Equal(t, []string{"knowledge_page", KindWork, KindWork, KindWork}, []string{got.Lines[0].Kind, got.Lines[1].Kind, got.Lines[2].Kind, got.Lines[3].Kind})
	assert.Equal(t, "/portal/projects/prj_a/knowledge/notes#thread-th_page", got.Lines[0].Said[1].Path)
	assert.Equal(t, "/portal/projects/prj_a/work/OPS-40#comment-ev_reply", got.Lines[1].Said[1].Path)
	assert.Equal(t, "/portal/projects/prj_a/work/OPS-41#comment-ev_first", got.Lines[3].Said[1].Path)
	assert.Equal(t, []Picture{{ResourceID: "shot", Name: "shot.png"}}, got.Lines[3].Pictures)

	all := asked(t, s, dana, Ask{Limit: 500, IncludeSubProjects: true})
	assert.Contains(t, allSaid(all), "commented on APP-7 Pick the colors | "+dana+" | Blue is taken.")
	for _, l := range all.Lines {
		if strings.Contains(spoken(l.Said, nil), "APP-7") {
			assert.Equal(t, "Acme booking app", l.ProjectName)
		}
	}
	for _, never := range []string{"uploaded shot.png", "uploaded quote.pdf", "uploaded waits.png"} {
		assert.NotContains(t, sentences(all), never, "the comment it came with, or will come with, has it")
	}
	assert.Contains(t, sentences(all), "uploaded Drawings", "a file of the library that a comment names was uploaded all the same")

	ctx, who := context.Background(), project.Actor{Email: dana}
	table, err := s.Table(ctx, who, onlyComments.of("prj_a"))
	require.NoError(t, err)
	assert.Equal(t, Sum{Changes: 4}, table.Sum)
	offered, err := s.Offer(ctx, who, Ask{}.of("prj_a"))
	require.NoError(t, err)
	assert.Contains(t, offered.What, Count{Value: "work:comment", Label: "commented", Count: 3})
	assert.Contains(t, offered.What, Count{Value: "knowledge_page:comment", Label: "commented", Count: 1})
	assert.Contains(t, offered.People, Count{Value: olga, Count: 1})
}

// TestFindingACommentRealDB: by what it is, by who wrote it, and by a word
// anywhere in it, also one far below what a line shows.
func TestFindingACommentRealDB(t *testing.T) {
	s, _ := talking(t)
	run(t, s, `UPDATE portal_thread_events SET body = body || repeat(' and so on', 2000) || ' Walrus' WHERE id = 'ev_reply'`)
	assert.Len(t, asked(t, s, dana, Ask{What: []string{"work:comment"}, People: []string{priya}}).Lines, 1)
	for q, want := range map[string]string{
		mark: "ev_first", "JANUARY dana": "ev_first", "ops-41 " + mark: "ev_first", "walrus": "ev_reply", "olga first": "ev_page", "replied agreed": "ev_reply",
	} {
		got := asked(t, s, dana, Ask{Text: q})
		if assert.Len(t, got.Lines, 1, q) {
			assert.Equal(t, change.CommentKey+want, got.Lines[0].ID, q)
		}
		assert.Equal(t, 1, got.Total, q)
	}
	assert.Empty(t, asked(t, s, dana, Ask{Text: "walrus " + mark}).Lines, "no comment has both")
	assert.LessOrEqual(t, len([]rune(asked(t, s, dana, Ask{Text: "walrus"}).Lines[0].Note)), discussed.MaxText+1)
}

// readAll is all that a person is answered about a project, in every form there
// is, with a search for each of words.
func readAll(t *testing.T, s *Service, who project.Actor, words ...string) string {
	t.Helper()
	ctx, out := context.Background(), []any{}
	keep := func(v any, err error) {
		require.NoError(t, err)
		out = append(out, v)
	}
	asks := []Ask{{Limit: 500, IncludeSubProjects: true}, {Limit: 500}, {Limit: 1}}
	for _, w := range words {
		got, err := s.Lines(ctx, who, Ask{Text: w}.of("prj_a"))
		require.NoError(t, err)
		assert.Empty(t, got.Lines, "a search for %q", w)
		assert.Zero(t, got.Total, w)
	}
	for _, a := range asks {
		keep(s.Lines(ctx, who, a.of("prj_a")))
		keep(s.Table(ctx, who, a.of("prj_a")))
		keep(s.Offer(ctx, who, a.of("prj_a")))
		q := Query{Project: "prj_a", Limit: MaxLimit, IncludeSubProjects: a.IncludeSubProjects, To: at(20, 0, 0)}
		keep(s.List(ctx, who, q))
		keep(s.Draw(ctx, who, q))
		keep(s.Choices(ctx, who, q))
	}
	raw, err := json.Marshal(out)
	require.NoError(t, err)
	return string(raw)
}

// TestWhoDoesNotReadDiscussionsRealDB (#3735): a persona without discussions is
// answered as if nobody had written anything: no line, count, choice, person,
// time or search result.
func TestWhoDoesNotReadDiscussionsRealDB(t *testing.T) {
	s, _ := talking(t)
	who := project.Actor{Email: priya}
	assert.Contains(t, readAll(t, s, who), "January", "it is there for one who reads discussions")
	for name, rule := range map[string]func(project.Actor) (bool, bool){
		"a persona without them":  func(project.Actor) (bool, bool) { return false, false },
		"an external one without": func(project.Actor) (bool, bool) { return false, true },
		"no rule at all":          nil,
	} {
		s.Discussions = rule
		got := readAll(t, s, who, mark, "January", "agreed", "olga")
		for _, word := range []string{"January", "Agreed", "Who may come", "stores", olga, "comment", "ev_first", "th_page", "shot.png", "quote.pdf", "waits.png", hidden} {
			for _, f := range forms(word) {
				assert.NotContains(t, got, f, name)
			}
		}
	}
	silent := readAll(t, s, who)
	run(t, s, `DELETE FROM portal_threads`)
	assert.JSONEq(t, silent, readAll(t, s, who), "as many changes, people and times as without a comment")
}

// TestOutsideOnlySharedDiscussionsRealDB: whoever reads the shared discussions
// alone has the lines of those, as the discussion itself is opened.
func TestOutsideOnlySharedDiscussionsRealDB(t *testing.T) {
	s, _ := talking(t)
	s.Discussions = func(project.Actor) (reads, sharedOnly bool) { return true, true }
	got := asked(t, s, dana, onlyComments)
	assert.Equal(t, []string{"replied to a comment on the epic Open the store | " + dana + " | Agreed.", "commented on the epic Open the store | " + priya + " | 2 * 3 * 4 stores"}, allSaid(got))
	all := readAll(t, s, project.Actor{Email: dana}, mark, "January", "olga")
	for _, word := range []string{"January", "Who may come", olga, "ev_first", "Blue is taken"} {
		assert.NotContains(t, all, word)
	}
}

// TestACommentWhoseProjectIsClosedToTheReaderRealDB: what is written in a
// sub-project they do not open, in a deleted item or page, or in a discussion
// that was deleted, is no line and is not counted.
func TestACommentWhoseProjectIsClosedToTheReaderRealDB(t *testing.T) {
	s, _ := talking(t)
	run(t, s, `DELETE FROM project_members WHERE project_id = 'prj_a' AND email = 'priya@example.com'`, `INSERT INTO project_members (project_id, email, role, added_by) VALUES ('prj_b', 'priya@example.com', 'viewer', 'test')`)
	_, err := s.Lines(context.Background(), project.Actor{Email: priya}, Ask{IncludeSubProjects: true}.of("prj_a"))
	require.ErrorIs(t, err, project.ErrNotFound)
	own, err := s.Lines(context.Background(), project.Actor{Email: priya}, onlyComments.of("prj_b"))
	require.NoError(t, err)
	assert.Equal(t, []string{"commented on APP-7 Pick the colors | " + dana + " | Blue is taken."}, allSaid(own))

	run(t, s, `UPDATE portal_knowledge_pages SET deleted_at = NOW() WHERE id = 'w1'`, `UPDATE portal_threads SET deleted_at = NOW() WHERE id = 'th_page'`)
	got := asked(t, s, dana, onlyComments)
	assert.Equal(t, []any{2, 2}, []any{len(got.Lines), got.Total})
	raw := readAll(t, s, project.Actor{Email: dana}, mark, "Who may come")
	assert.NotContains(t, raw, "January")
	assert.NotContains(t, raw, "Who may come")
}

// TestAnEditedAndADeletedCommentRealDB: a line has the text of now, and what is
// deleted leaves the list, the table and every count.
func TestAnEditedAndADeletedCommentRealDB(t *testing.T) {
	s, _ := talking(t)
	before := asked(t, s, dana, Ask{}).Total
	run(t, s, `UPDATE portal_thread_events SET body = 'The desk wants *February*.', edited_at = NOW() WHERE id = 'ev_first'`)
	assert.Equal(t, "The desk wants February.", asked(t, s, dana, onlyComments).Lines[3].Note)
	assert.Empty(t, asked(t, s, dana, Ask{Text: "january"}).Lines)

	run(t, s, `UPDATE portal_thread_events SET deleted_at = NOW(), deleted_by = 'dana@example.com' WHERE id = 'ev_epic'`)
	got := asked(t, s, dana, onlyComments)
	assert.Equal(t, 3, got.Total)
	assert.Equal(t, before-1, asked(t, s, dana, Ask{}).Total)
	assert.Equal(t, "replied to a comment on the epic Open the store", spoken(got.Lines[1].Said, nil), "it is an answer all the same")
	assert.NotContains(t, readAll(t, s, project.Actor{Email: dana}, "stores"), "2 * 3")
}

// TestTheTextOfACommentIsKeptInItsDiscussionRealDB: reading a timeline writes no
// word of a comment, or of what an entry holds, anywhere.
func TestTheTextOfACommentIsKeptInItsDiscussionRealDB(t *testing.T) {
	s, _ := talking(t)
	readAll(t, s, project.Actor{Email: dana})
	var n int
	require.NoError(t, s.DB.QueryRow(`SELECT count(*) FROM project_events e WHERE e::text ~* 'january|zebrafish|agreed'`).Scan(&n))
	assert.Zero(t, n)
}

// TestTheFilesOfACommentRealDB: a file the reader cannot open is not named, and
// one that is no picture stands in the sentence.
func TestTheFilesOfACommentRealDB(t *testing.T) {
	s, _ := talking(t)
	got := asked(t, s, priya, onlyComments).Lines[3]
	assert.Equal(t, "commented on OPS-41 Order the tills with quote.pdf, Drawings", spoken(got.Said, nil))
	assert.Equal(t, "/portal/resources/quote", got.Said[3].Path)
	assert.NotContains(t, readAll(t, s, project.Actor{Email: priya}), hidden)
	run(t, s, `UPDATE portal_thread_events SET body = '![](mcp:resource:shot)' WHERE id = 'ev_first'`)
	assert.Len(t, asked(t, s, priya, onlyComments).Lines[3].Pictures, 1, "a comment that is a picture is a line of its own")
	assert.Len(t, asked(t, s, priya, onlyComments).Lines, 4)
}

// TestAnAgentIsAnsweredCommentsRealDB: an entry's summary is the timeline's own
// words, and what was written stands apart with who wrote it.
func TestAnAgentIsAnsweredCommentsRealDB(t *testing.T) {
	s, _ := talking(t)
	page, err := s.List(context.Background(), project.Actor{Email: dana}, Query{Project: "prj_a", Actions: []string{change.Commented}, To: at(20, 0, 0), Zone: time.UTC})
	require.NoError(t, err)
	require.Len(t, page.Entries, 4)
	assert.Equal(t, "Replied to a comment on OPS-40 Open the store", page.Entries[1].Summary)
	first := page.Entries[3]
	assert.Equal(t, []string{"Commented on OPS-41 Order the tills", "", "/portal/projects/prj_a/work/OPS-41#comment-ev_first", KindProject}, []string{first.Summary, first.Note, first.Path, first.Kind})
	assert.Equal(t, &discussed.Comment{ID: "ev_first", By: dana, Text: "The desk wants January first, says @priya(example.com).", Files: []discussed.File{
		{ResourceID: "shot", Name: "shot.png", Path: "/portal/resources/shot", Picture: true},
		{ResourceID: "quote", Name: "quote.pdf", Path: "/portal/resources/quote"},
		{ResourceID: "plan", Name: "Drawings", Path: "/portal/resources/plan"},
		{ResourceID: "secret", Name: hidden, Path: "/portal/resources/secret"},
	}}, first.Comment)
	choices, err := s.Choices(context.Background(), project.Actor{Email: dana}, Query{Project: "prj_a"})
	require.NoError(t, err)
	assert.Contains(t, choices.Actions, change.Commented)
	assert.Contains(t, choices.People, olga)
	marks, err := s.Draw(context.Background(), project.Actor{Email: dana}, Query{Project: "prj_a", Actions: []string{change.Commented}, From: at(1, 0, 0), To: at(20, 0, 0)})
	require.NoError(t, err)
	assert.Equal(t, map[string]int{KindProject: 3, project.KindKnowledgePage: 1}, counts(marks))
}
