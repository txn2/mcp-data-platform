//go:build integration

package timeline

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/project/timeline/change"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

const (
	dana   = "dana@example.com"  // leads Acme website and opens everything
	priya  = "priya@example.com" // a viewer who opens what is shared with her
	nobody = "nobody@example.com"

	nightly  = "11111111-1111-1111-1111-111111111111"
	summaryP = "22222222-2222-2222-2222-222222222222"
	version  = "33333333-3333-3333-3333-333333333333"
)

// shared resolves items by a table of who opens what, as projectwire's kinds do
// by their rules.
type shared struct {
	names map[string]string           // "<kind>/<id>" to its name
	types map[string]string           // "<kind>/<id>" to its MIME type
	opens map[string]map[string]Reach // person to "<kind>/<id>"
}

func (s shared) Resolve(_ context.Context, actor project.Actor, kind string, ids []string) (map[string]project.Item, error) {
	out := map[string]project.Item{}
	for _, id := range ids {
		if _, ok := s.opens[actor.Email][ref(kind, id)]; ok {
			out[id] = project.Item{Kind: kind, ID: id, Name: s.names[ref(kind, id)], Path: "/portal/" + kind + "s/" + id, Facts: map[string]any{"type": s.types[ref(kind, id)]}}
		}
	}
	return out, nil
}

func (s shared) Histories(_ context.Context, actor project.Actor, kind string, ids []string) (map[string]Reach, error) {
	out := map[string]Reach{}
	for _, id := range ids {
		r := s.opens[actor.Email][ref(kind, id)]
		if r.Key == "" {
			r.Key = id
		}
		out[id] = r
	}
	return out, nil
}

// at is a minute of December 2026.
func at(day, hour, minute int) time.Time {
	return time.Date(2026, 12, day, hour, minute, 0, 0, time.UTC)
}

// acme is a project with one linked item of each kind that keeps a history,
// each with changes by a person and by an agent.
func acme(t *testing.T) (*Service, *sql.DB, shared) {
	t.Helper()
	db := testdb.New(t)
	run := func(q string, args ...any) {
		_, err := db.Exec(q, args...)
		require.NoError(t, err, q)
	}
	repo := projectstore.New(db)
	svc := &project.Service{Repo: repo}
	for _, p := range []project.Project{
		{ID: "prj_a", Name: "Acme website", Status: project.StatusActive, CreatedBy: dana},
		{ID: "prj_b", Name: "Acme booking app", Status: project.StatusActive, CreatedBy: dana, ParentID: "prj_a"},
	} {
		require.NoError(t, repo.Insert(context.Background(), &p, project.Member{ProjectID: p.ID, Email: dana, Role: project.RoleLead, AddedBy: dana}))
	}
	_, err := repo.SetMembers(context.Background(), []project.Member{{ProjectID: "prj_a", Email: priya, Role: project.RoleViewer, AddedBy: dana}})
	require.NoError(t, err)

	run(`INSERT INTO sites (id, name, owner_email, created_by) VALUES ('s1', 'acme-preview', $1, $1)`, dana)
	run(`INSERT INTO site_releases (id, site_id, number, file_count, total_bytes, manifest_sha256, created_by, note)
		SELECT 'r' || n, 's1', n, 1, 1, 'x', $1, CASE n WHEN 14 THEN '<b>Booking form</b>' ELSE '' END FROM generate_series(13, 14) n`, dana)
	run(`INSERT INTO site_deployments (site_id, environment, action, from_release, to_release, actor, by_agent, decided_by, detail, created_at) VALUES
		('s1', 'dev', 'publish', 0, 13, $1, TRUE, '', '', $2), ('s1', 'dev', 'publish', 13, 14, $1, TRUE, '', '', $3),
		('s1', 'prod', 'promote', 0, 14, $1, FALSE, '', '', $4), ('s1', 'prod', 'rollback', 14, 13, $1, FALSE, $1, '', $5),
		('s1', 'dev', 'branch', 14, 14, $1, FALSE, '', 'acme-secret-branch release 3', $5)`,
		dana, at(16, 11, 5), at(16, 15, 50), at(16, 16, 12), at(17, 9, 0))
	run(`INSERT INTO applications (id, name, owner_email, created_by) VALUES ('app1', 'booking', $1, $1)`, dana)
	run(`INSERT INTO application_releases (application_id, number, action, restored, created_by, note, created_at, by_agent) VALUES
		('app1', 21, 'release', 0, $1, '', $2, FALSE), ('app1', 22, 'release', 0, $1, '', $3, TRUE)`, dana, at(8, 9, 0), at(8, 10, 0))
	run(`INSERT INTO application_moves (application_id, environment, action, from_release, to_release, actor, created_at) VALUES
		('app1', 'prod', 'rollback', 22, 21, $1, $2)`, dana, at(9, 9, 40))
	run(`INSERT INTO scripts (id, name) VALUES ($1, 'nightly-import')`, nightly)
	run(`INSERT INTO script_versions (id, script_id, version, author, change_summary, created_at, by_agent) VALUES ($1, $2, 1, $3, 'First', $4, TRUE)`,
		version, nightly, dana, at(1, 9, 0))
	// 200 runs on ten days, three of them failed, and one that never started.
	run(`INSERT INTO script_runs (id, script_id, script_version_id, trigger_kind, status, requested_by, created_at)
		SELECT 'run' || n, $1, $2, 'schedule', CASE WHEN n IN (7, 8, 150) THEN 'failed' ELSE 'succeeded' END, 'private@example.com',
		       $3::timestamptz + (n % 20) * INTERVAL '1 hour' + (n / 20) * INTERVAL '1 day' FROM generate_series(0, 199) n`, nightly, version, at(2, 0, 30))
	run(`INSERT INTO script_runs (id, script_id, script_version_id, trigger_kind, status, created_at) VALUES ('skipped', $1, $2, 'schedule', 'skipped_overlap', $3)`,
		nightly, version, at(18, 9, 0))
	run(`INSERT INTO portal_assets (id, owner_id, name, content_type, s3_bucket, s3_key, current_version) VALUES ('logo', 'o', 'Logo options', 'text/html', 'b', 'k', 3)`)
	run(`INSERT INTO portal_asset_versions (id, asset_id, version, s3_key, s3_bucket, content_type, size_bytes, created_by, change_summary, created_at)
		SELECT 'av' || n, 'logo', n, 'k', 'b', 'text/html', 1, $1, 'Draft ' || n, $2::timestamptz + n * INTERVAL '1 hour' FROM generate_series(1, 3) n`, priya, at(3, 8, 0))
	run(`INSERT INTO portal_asset_mark_events (asset_id, kind, from_value, to_value, actor, at) VALUES ('logo', 'status', '', 'final', $1, $2)`, dana, at(4, 8, 0))
	run(`INSERT INTO portal_knowledge_pages (id, title) VALUES ('flow', 'Booking flow')`)
	run(`INSERT INTO portal_knowledge_page_versions (id, page_id, version, title, created_by, created_at) VALUES ('kv6', 'flow', 6, 'Booking flow', 'lee@example.com', $1)`, at(16, 13, 30))
	run(`INSERT INTO portal_knowledge_pages (id, title, project_id) VALUES ('brief', 'Brief', 'prj_a'), ('notes', 'Launch notes', 'prj_a')`)
	run(`UPDATE projects SET brief_page_id = 'brief' WHERE id = 'prj_a'`)
	run(`INSERT INTO portal_knowledge_page_versions (id, page_id, version, title, created_by, created_at) VALUES
		('b1', 'brief', 1, 'Brief', $1, $2), ('b2', 'brief', 2, 'Brief', $1, $3), ('n1', 'notes', 1, 'Launch notes', $1, $3)`, dana, at(5, 8, 0), at(6, 8, 0))
	run(`INSERT INTO resources (id, scope, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub)
		VALUES ('holidays', 'global', '', 'holidays.md', 'holidays.md', '', 'text/markdown', 1, 'k', 'mcp:resource:holidays', 'u')`)
	run(`INSERT INTO resource_versions (resource_id, version, mime_type, size_bytes, s3_key, uploader_sub, uploader_email, restored_from, created_at) VALUES
		('holidays', 2, 'text/markdown', 1, 'k', 'u', $1, NULL, $2), ('holidays', 3, 'text/markdown', 1, 'k', 'u', $1, 1, $3)`, dana, at(4, 9, 0), at(4, 10, 0))
	run(`INSERT INTO prompts (id, name) VALUES ($1, 'weekly-summary')`, summaryP)
	run(`INSERT INTO prompt_versions (prompt_id, version, author, status, approved_by, approved_at, created_at) VALUES
		($1, 1, $2, 'applied', $3, $4::timestamptz + INTERVAL '1 day', $4), ($1, 2, $2, 'draft', '', NULL, $5)`, summaryP, priya, dana, at(7, 8, 0), at(10, 8, 0))

	all := map[string]Reach{
		"site/acme-preview": {Whole: true}, "application/booking": {Whole: true}, "automation/" + nightly: {Whole: true},
		"asset/logo": {Whole: true, Versions: true}, "knowledge_page/flow": {Whole: true}, "resource/holidays": {Whole: true}, "prompt/" + summaryP: {Whole: true},
	}
	items := shared{
		names: map[string]string{
			"site/acme-preview": "acme-preview", "application/booking": "booking", "automation/" + nightly: "nightly-import",
			"asset/logo": "Logo options", "knowledge_page/flow": "Booking flow", "resource/holidays": "holidays.md", "prompt/" + summaryP: "weekly-summary",
		},
		opens: map[string]map[string]Reach{dana: all, priya: {}, nobody: {}},
	}
	for r := range all {
		kind, id, _ := strings.Cut(r, "/")
		require.NoError(t, repo.AddLink(context.Background(), project.Link{ProjectID: "prj_a", Kind: kind, ItemID: id, LinkedBy: dana}))
	}
	// The links are as old as the project: what came after is not before them.
	run(`UPDATE project_links SET linked_at = $1`, at(2, 0, 0))
	run(`UPDATE project_events SET created_at = $1 WHERE action = 'linked'`, at(2, 0, 0))
	run(`UPDATE projects SET created_at = $1`, at(1, 8, 0))
	run(`UPDATE project_events SET created_at = $1 WHERE action = 'created'`, at(1, 8, 0))
	svc.Items = items
	return &Service{Projects: svc, Histories: items, DB: db, RunsKeptDays: 365, Why: func(admin bool, trigger, _, text string) string {
		if trigger == "watch" && !admin {
			return "withheld"
		}
		return "It says: " + text
	}}, db, items
}

func list(t *testing.T, s *Service, who string, q Query) []Entry {
	t.Helper()
	q.Project = "prj_a"
	if q.Limit == 0 {
		q.Limit = MaxLimit
	}
	page, err := s.List(context.Background(), project.Actor{Email: who}, q)
	require.NoError(t, err)
	return page.Entries
}

// lines are entries as "<kind>: <summary> | <who>".
func lines(entries []Entry) []string {
	out := []string{}
	for _, e := range entries {
		out = append(out, e.Kind+": "+e.Summary+" | "+e.Who)
	}
	return out
}

// TestEveryKindRealDB: each kind's history is read where it is kept, with who
// made each change, an agent's as the agent's.
func TestEveryKindRealDB(t *testing.T) {
	s, _, _ := acme(t)
	got := lines(list(t, s, dana, Query{}))
	for _, want := range []string{
		"project: Created Acme website | " + dana,
		"project: priya@example.com added as a Viewer | " + dana,
		"project: Linked acme-preview | " + dana,
		"site: acme-preview published to dev, release 13 | agent for " + dana,
		"site: acme-preview promoted to prod, release 14 | " + dana,
		"site: acme-preview prod rolled back from release 14 to release 13 | agent for " + dana,
		"site: acme-preview published to dev from a branch, release 14 | " + dana,
		"application: booking released, release 22 | agent for " + dana,
		"application: booking prod rolled back from release 22 to release 21 | " + dana,
		"automation: nightly-import saved, version 1 | agent for " + dana,
		"automation: nightly-import: 20 runs, all succeeded | Schedule",
		"automation: nightly-import: 20 runs, 2 failed | Schedule",
		"asset: Logo options saved, version 3 | " + priya,
		"asset: Logo options marked final | " + dana,
		"knowledge_page: Booking flow saved, version 6 | lee@example.com",
		"knowledge_page: Brief saved, version 2 | " + dana,
		"knowledge_page: Launch notes saved, version 1 | " + dana,
		"resource: holidays.md saved, version 2 | " + dana,
		"resource: holidays.md restored from version 1, version 3 | " + dana,
		"prompt: weekly-summary saved, version 2 | " + priya,
		"prompt: weekly-summary approved, version 1 | " + dana,
	} {
		assert.Contains(t, got, want)
	}
	assert.NotContains(t, strings.Join(got, "\n"), "Brief saved, version 1", "the project's creation says it")
	assert.Len(t, got, 1+1+7+5+3+1+10+4+3+2+3)

	for _, e := range list(t, s, dana, Query{}) {
		switch e.Summary {
		case "acme-preview published to dev, release 14":
			assert.Equal(t, "<b>Booking form</b>", e.Note, "a note is text, as it was written")
			assert.Equal(t, "/portal/sites/acme-preview/releases/14", e.Path)
		case "nightly-import saved, version 1":
			assert.True(t, e.BeforeLink, "saved the day before it was linked")
		case "Logo options saved, version 1":
			assert.False(t, e.BeforeLink)
		case "Launch notes saved, version 1":
			assert.Equal(t, "/portal/projects/prj_a/knowledge/notes", e.Path)
		}
	}
}

// forms are how a word may be written where it must not be.
func forms(word string) []string {
	quoted, _ := json.Marshal(word)
	return []string{
		word, strings.Trim(string(quoted), `"`), url.QueryEscape(word), url.PathEscape(word),
		base64.StdEncoding.EncodeToString([]byte(word)), base64.RawURLEncoding.EncodeToString([]byte(word)), hex.EncodeToString([]byte(word)),
	}
}

// everything is all a person can read of a timeline: each page, the drawing,
// the filters and the runs.
func everything(t *testing.T, s *Service, who string, q Query) string {
	t.Helper()
	actor, out := project.Actor{Email: who}, []any{}
	q.Project = "prj_a"
	page, err := s.List(context.Background(), actor, Query{Project: "prj_a", Limit: MaxLimit, IncludeSubProjects: q.IncludeSubProjects})
	require.NoError(t, err)
	marks, err := s.Draw(context.Background(), actor, q)
	require.NoError(t, err)
	choices, err := s.Choices(context.Background(), actor, q)
	require.NoError(t, err)
	out = append(out, page, marks, choices)
	_, err = s.Runs(context.Background(), actor, Query{Project: "prj_a", From: at(1, 0, 0), To: at(30, 0, 0)}, nightly)
	out = append(out, fmt.Sprint(err))
	raw, err := json.Marshal(out)
	require.NoError(t, err)
	return string(raw)
}

// TestWhatAReaderCannotOpenRealDB: someone on the team who opens none of the
// linked work sees nothing of it, in any entry, count, mark, filter or error,
// and someone off the team sees no timeline.
func TestWhatAReaderCannotOpenRealDB(t *testing.T) {
	s, db, items := acme(t)
	ctx := context.Background()
	seen := everything(t, s, priya, Query{})
	for _, word := range []string{
		"acme-preview", "booking", "nightly-import", nightly, "Logo options", "logo", "Booking flow", "holidays", "weekly-summary", summaryP,
		"acme-secret-branch", "private@example.com", "lee@example.com", "Acme booking app",
	} {
		for _, f := range forms(word) {
			assert.NotContains(t, seen, f)
		}
	}
	assert.Equal(t, []string{
		"project: " + priya + " added as a Viewer | " + dana, "knowledge_page: Launch notes saved, version 1 | " + dana,
		"knowledge_page: Brief saved, version 2 | " + dana, "project: Created Acme website | " + dana,
	}, lines(list(t, s, priya, Query{})))
	marks, err := s.Draw(ctx, project.Actor{Email: priya}, Query{Project: "prj_a"})
	require.NoError(t, err)
	assert.Empty(t, marks.Days)
	assert.Empty(t, marks.Failures)
	assert.Equal(t, map[string]int{KindProject: 2, project.KindKnowledgePage: 2}, counts(marks))
	_, err = s.Runs(ctx, project.Actor{Email: priya}, Query{Project: "prj_a", From: at(1, 0, 0), To: at(30, 0, 0)}, nightly)
	require.ErrorIs(t, err, project.ErrNotFound)

	// A branch's release names the other site to nobody, and a run its requester.
	lead := everything(t, s, dana, Query{})
	assert.NotContains(t, lead, "acme-secret-branch")
	assert.NotContains(t, lead, "private@example.com")

	// What is shared with her is there, as far as its own history page shows it.
	items.opens[priya]["site/acme-preview"] = Reach{Environments: []string{"dev"}}
	items.opens[priya]["asset/logo"] = Reach{Versions: true, Newest: 2}
	items.opens[priya]["prompt/"+summaryP] = Reach{}
	got := strings.Join(lines(list(t, s, priya, Query{})), "\n")
	assert.Contains(t, got, "acme-preview published to dev, release 14")
	assert.NotContains(t, got, "prod")
	assert.Contains(t, got, "Logo options saved, version 2")
	assert.NotContains(t, got, "Logo options saved, version 3")
	assert.Contains(t, got, "weekly-summary saved, version 1")
	assert.NotContains(t, got, "weekly-summary saved, version 2")
	items.opens[priya]["asset/logo"] = Reach{}
	got = strings.Join(lines(list(t, s, priya, Query{})), "\n")
	assert.NotContains(t, got, "Logo options saved")
	assert.Contains(t, got, "Logo options marked final")

	for _, gone := range []string{nobody, ""} {
		_, err = s.List(ctx, project.Actor{Email: gone}, Query{Project: "prj_a"})
		require.ErrorIs(t, err, project.ErrNotFound)
	}
	_, err = db.Exec(`DELETE FROM project_members WHERE email = $1`, priya)
	require.NoError(t, err)
	_, err = s.List(ctx, project.Actor{Email: priya}, Query{Project: "prj_a"})
	require.ErrorIs(t, err, project.ErrNotFound, "a former member loses the timeline")
}

func counts(m *Marks) map[string]int {
	out := map[string]int{}
	for _, l := range m.Lanes {
		for _, k := range l.Marks {
			out[l.Kind] += k.Count
		}
	}
	return out
}

// TestUnlinkedRealDB: what was linked leaves with its link, and the entry that
// says so names it only to someone who opens it now.
func TestUnlinkedRealDB(t *testing.T) {
	s, db, items := acme(t)
	ctx := context.Background()
	repo := projectstore.New(db)
	for _, l := range []project.Link{{Kind: "site", ItemID: "acme-preview"}, {Kind: "automation", ItemID: nightly}, {Kind: "secret", ItemID: "registrar-login"}} {
		l.ProjectID, l.LinkedBy = "prj_a", dana
		require.NoError(t, repo.AddLink(ctx, l))
		_, err := repo.RemoveLink(ctx, l, dana)
		require.NoError(t, err)
	}
	got := lines(list(t, s, dana, Query{}))
	joined := strings.Join(got, "\n")
	assert.Contains(t, got, "project: Unlinked acme-preview | "+dana)
	assert.Contains(t, got, "project: Unlinked nightly-import | "+dana)
	assert.Contains(t, got, "project: Linked a secret | "+dana)
	assert.Contains(t, got, "project: Unlinked a secret | "+dana)
	assert.NotContains(t, joined, "\nsite:")
	assert.NotContains(t, joined, "\nautomation:")
	marks, err := s.Draw(ctx, project.Actor{Email: dana}, Query{Project: "prj_a"})
	require.NoError(t, err)
	assert.Empty(t, marks.Days)

	seen := everything(t, s, priya, Query{})
	for _, word := range []string{"acme-preview", "nightly-import", nightly, "registrar-login"} {
		for _, f := range forms(word) {
			assert.NotContains(t, seen, f)
		}
	}
	assert.Contains(t, seen, "Unlinked a site")
	assert.Contains(t, seen, "Unlinked an automation")
	// A deleted site opens for nobody, its former manager included.
	delete(items.opens[dana], "site/acme-preview")
	assert.NotContains(t, everything(t, s, dana, Query{}), "acme-preview")
}

// TestAttributesRealDB: a managers-only attribute's change is read by the
// project's managers alone, by what it was when changed and by what it is now.
func TestAttributesRealDB(t *testing.T) {
	s, db, _ := acme(t)
	ctx := context.Background()
	_, err := db.Exec(`INSERT INTO attribute_groups (id, key, label, kinds) VALUES ('g1', 'client', 'Client project', '{project}'), ('g2', 'rates', 'Rates card', '{project}')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO attributes (id, group_id, key, label, type, visibility) VALUES
		('a1', 'g1', 'billing', 'Billing code', 'text', 'readers'), ('a2', 'g1', 'rate', 'Hourly rate', 'text', 'managers'),
		('a3', 'g1', 'was', 'Once private', 'text', 'readers'), ('a4', 'g2', 'day', 'Day rate', 'text', 'managers')`)
	require.NoError(t, err)
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	event := func(action, subject, id string, managers bool) projectevent.Event {
		return projectevent.Event{Project: "prj_a", Action: action, Actor: dana, SubjectKind: subject, SubjectID: id, ManagersOnly: managers}
	}
	require.NoError(t, projectevent.Write(ctx, tx,
		event(projectevent.GroupAdded, projectevent.SubjectGroup, "g1", false), event(projectevent.GroupAdded, projectevent.SubjectGroup, "g2", false),
		event(projectevent.AttributeSet, projectevent.SubjectAttribute, "a1", false), event(projectevent.AttributeSet, projectevent.SubjectAttribute, "a2", true),
		event(projectevent.AttributeSet, projectevent.SubjectAttribute, "a3", true), event(projectevent.AttributeSet, projectevent.SubjectAttribute, "a4", false)))
	require.NoError(t, tx.Commit())

	all := strings.Join(lines(list(t, s, dana, Query{})), "\n")
	for _, want := range []string{"Added Client project", "Added Rates card", "Changed Billing code", "Changed Hourly rate", "Changed Once private", "Changed Day rate"} {
		assert.Contains(t, all, want)
	}
	seen := everything(t, s, priya, Query{})
	assert.Contains(t, seen, "Changed Billing code")
	assert.Contains(t, seen, "Added Client project")
	for _, never := range []string{"Hourly rate", "Once private", "Day rate", "Rates card"} {
		for _, f := range forms(never) {
			assert.NotContains(t, seen, f)
		}
	}
	assert.Len(t, list(t, s, priya, Query{Actions: []string{projectevent.AttributeSet}}), 1)
}

// TestWorkAttributesRealDB (#3711): a change to an attribute of a work item
// names the attribute and the item it is on, and a group turned on for the work
// of the project says so.
func TestWorkAttributesRealDB(t *testing.T) {
	s, db, _ := acme(t)
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO attribute_groups (id, key, label, kinds) VALUES ('g1', 'planning', 'Planning', '{work_item,epic}')`,
		`INSERT INTO attributes (id, group_id, key, label, type, visibility) VALUES ('a1', 'g1', 'effort', 'Effort', 'duration', 'readers'), ('a2', 'g1', 'margin', 'Margin', 'text', 'managers')`,
		`INSERT INTO portal_knowledge_pages (id, title, project_id, work_kind) VALUES ('kp_x', 'Order the tills', 'prj_a', 'work_item')`,
		`INSERT INTO project_work (page_id, project_id, kind, number, epic_id) SELECT 'kp_x', 'prj_a', 'work_item', 77, (SELECT page_id FROM project_work WHERE project_id = 'prj_a' AND kind = 'epic' LIMIT 1)`,
	} {
		_, err := db.Exec(q)
		require.NoError(t, err, q)
	}
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	event := func(action, subject, id, from, to string) projectevent.Event {
		return projectevent.Event{Project: "prj_a", Action: action, Actor: dana, SubjectKind: subject, SubjectID: id, From: from, To: to, ManagersOnly: id == "a2"}
	}
	require.NoError(t, projectevent.Write(ctx, tx,
		event(projectevent.GroupAdded, projectevent.SubjectGroup, "g1", "", "work_item"), event(projectevent.GroupRemoved, projectevent.SubjectGroup, "g1", "", "epic"),
		event(projectevent.AttributeSet, projectevent.SubjectAttribute, "a1", "kp_x", ""), event(projectevent.AttributeSet, projectevent.SubjectAttribute, "a2", "kp_x", ""),
		event(projectevent.AttributeSet, projectevent.SubjectAttribute, "a1", "kp_gone", "")))
	require.NoError(t, tx.Commit())
	all := strings.Join(lines(list(t, s, dana, Query{})), "\n")
	for _, want := range []string{"Added Planning to the work items", "Removed Planning from the epics", "Changed Effort of Order the tills", "Changed Margin of Order the tills", "Changed Effort of an item that no longer exists"} {
		assert.Contains(t, all, want)
	}
	assert.NotContains(t, everything(t, s, priya, Query{}), "Margin")

	r := func(action, subject, note, from, to string, n int) *row {
		return &row{kind: KindProject, action: action, subject: subject, project: "prj_a", note: note, from: from, to: to, ref: "ACME-77", n: n}
	}
	say := func(r *row) string {
		var out strings.Builder
		for _, p := range (&view{}).sentence(r) {
			out.WriteString(p.Text + p.Name)
		}
		return out.String()
	}
	assert.Equal(t, "edited the attribute Effort of ACME-77 Order the tills", say(r(projectevent.AttributeSet, projectevent.SubjectAttribute, "Effort", "Order the tills", "", 1)))
	assert.Equal(t, "added the attribute group Planning to the work items", say(r(projectevent.GroupAdded, projectevent.SubjectGroup, "Planning", "", "work_item", 0)))
	assert.Equal(t, "removed the attribute group Planning from the epics", say(r(projectevent.GroupRemoved, projectevent.SubjectGroup, "Planning", "", "epic", 0)))
	assert.Equal(t, "removed the attribute group Planning", say(r(projectevent.GroupRemoved, projectevent.SubjectGroup, "Planning", "", "", 0)))
}

// TestPagingRealDB: pages go to the end with nothing repeated and nothing left
// out, where many entries share one time and others arrive while paging.
func TestPagingRealDB(t *testing.T) {
	s, db, _ := acme(t)
	ctx := context.Background()
	_, err := db.Exec(`INSERT INTO project_events (project_id, action, actor, created_at) SELECT 'prj_a', 'described', $1, $2 FROM generate_series(1, 23)`, dana, at(12, 12, 0))
	require.NoError(t, err)
	want := []string{}
	for _, e := range list(t, s, dana, Query{}) {
		want = append(want, e.ID)
	}
	for _, size := range []int{1, 7, 50} {
		got, cursor, last := []string{}, "", at(31, 23, 59).AddDate(1, 0, 0)
		for n := 0; ; n++ {
			page, err := s.List(ctx, project.Actor{Email: dana}, Query{Project: "prj_a", Limit: size, Cursor: cursor})
			require.NoError(t, err)
			for _, e := range page.Entries {
				got = append(got, e.ID)
				assert.False(t, e.At.After(last), "newest first")
				last = e.At
			}
			if n == 2 { // a change made while paging is above every page left
				_, err = db.Exec(`INSERT INTO project_events (project_id, action, actor, created_at) VALUES ('prj_a', 'described', $1, now())`, dana)
				require.NoError(t, err)
			}
			if cursor = page.NextCursor; cursor == "" {
				break
			}
			require.Less(t, n, 500)
		}
		assert.Equal(t, want, slices.DeleteFunc(got, func(id string) bool { return !slices.Contains(want, id) }), "pages of %d", size)
		want = []string{}
		for _, e := range list(t, s, dana, Query{}) {
			want = append(want, e.ID)
		}
	}
}

// TestFiltersRealDB: the range, kind, action and person narrow the entries and
// the drawing alike, and days are cut in the reader's zone.
func TestFiltersRealDB(t *testing.T) {
	s, db, _ := acme(t)
	day := Query{From: at(16, 0, 0), To: at(17, 0, 0)}
	assert.Equal(t, []string{
		"site: acme-preview promoted to prod, release 14 | " + dana, "site: acme-preview published to dev, release 14 | agent for " + dana,
		"knowledge_page: Booking flow saved, version 6 | lee@example.com", "site: acme-preview published to dev, release 13 | agent for " + dana,
	}, lines(list(t, s, dana, day)))
	assert.Len(t, list(t, s, dana, Query{Kinds: []string{project.KindApplication}, Actions: []string{change.RolledBack}}), 1)
	assert.Equal(t, []string{"knowledge_page: Booking flow saved, version 6 | lee@example.com"}, lines(list(t, s, dana, Query{Actor: "Lee@Example.com"})))
	assert.Empty(t, list(t, s, dana, Query{Actor: dana, Actions: []string{change.Ran}}))

	runs := list(t, s, dana, Query{Actions: []string{change.Ran}})
	require.Len(t, runs, 10)
	assert.Equal(t, "2026-12-11", runs[0].Runs.Day)
	assert.Equal(t, at(11, 0, 0), runs[0].Runs.From.UTC())
	assert.Equal(t, at(12, 0, 0), runs[0].Runs.To.UTC())
	tokyo, err := Zone("Asia/Tokyo")
	require.NoError(t, err)
	assert.Equal(t, "2026-12-12", list(t, s, dana, Query{Actions: []string{change.Ran}, Zone: tokyo})[0].Runs.Day)

	got, err := s.Runs(context.Background(), project.Actor{Email: dana}, Query{Project: "prj_a", From: at(2, 0, 0), To: at(3, 0, 0)}, nightly)
	require.NoError(t, err)
	assert.Equal(t, 20, got.Total)
	require.Len(t, got.Runs, 20)
	assert.Equal(t, "failed", got.Runs[11].Status)
	assert.Equal(t, "/portal/automations/"+nightly+"/runs/run8", got.Runs[11].Path)
	assert.Equal(t, "It says: ", got.Runs[11].Why)

	// Who reads why a watch's run failed is decided by who asks.
	_, err = db.Exec(`UPDATE script_runs SET trigger_kind = 'watch', error = 'guest 4711' WHERE id = 'run8'`)
	require.NoError(t, err)
	for admin, want := range map[bool]string{false: "withheld", true: "It says: guest 4711"} {
		got, err = s.Runs(context.Background(), project.Actor{Email: dana, Admin: admin}, Query{Project: "prj_a", From: at(2, 0, 0), To: at(3, 0, 0)}, nightly)
		require.NoError(t, err)
		assert.Equal(t, want, got.Runs[11].Why)
	}
}

// TestDrawRealDB: the drawing counts what the pages list, with a mark for each
// failed run, and a range left open starts at the first change.
func TestDrawRealDB(t *testing.T) {
	s, _, _ := acme(t)
	m, err := s.Draw(context.Background(), project.Actor{Email: dana}, Query{Project: "prj_a", To: at(20, 0, 0)})
	require.NoError(t, err)
	assert.Equal(t, at(1, 8, 0), m.From)
	assert.Equal(t, at(1, 8, 0), m.Created.UTC())
	assert.Equal(t, dana, m.CreatedBy)
	assert.Equal(t, []time.Time{at(9, 10, 30), at(2, 8, 30), at(2, 7, 30)}, m.Failures)
	require.Len(t, m.Days, 10)
	assert.Equal(t, DayRuns{From: at(2, 0, 0), To: at(3, 0, 0), Runs: 20, Failed: 2}, m.Days[0])
	entries := map[string]int{}
	for _, e := range list(t, s, dana, Query{To: at(20, 0, 0)}) {
		if e.Runs == nil {
			entries[e.Kind]++
		}
	}
	assert.Equal(t, entries, counts(m))
	back := 0
	for _, l := range m.Lanes {
		for _, k := range l.Marks {
			back += k.RolledBack
		}
	}
	assert.Equal(t, 2, back)

	choices, err := s.Choices(context.Background(), project.Actor{Email: priya}, Query{Project: "prj_a"})
	require.NoError(t, err)
	assert.Equal(t, &Choices{Kinds: []string{KindProject, project.KindKnowledgePage}, Actions: []string{"created", "member_added", "saved"}, People: []string{dana}}, choices)
}

// TestSubProjectsRealDB: a sub-project's entries join where asked for, labeled
// with it, and an item linked in both is read once.
func TestSubProjectsRealDB(t *testing.T) {
	s, db, _ := acme(t)
	repo := projectstore.New(db)
	for _, kind := range []string{"application/booking", "automation/" + nightly} {
		k, id, _ := strings.Cut(kind, "/")
		require.NoError(t, repo.AddLink(context.Background(), project.Link{ProjectID: "prj_b", Kind: k, ItemID: id, LinkedBy: dana}))
	}
	alone := list(t, s, dana, Query{})
	both := list(t, s, dana, Query{IncludeSubProjects: true})
	assert.Len(t, both, len(alone)+3, "the sub-project's creation and its two links")
	sub := 0
	for _, e := range both {
		if e.Project == "prj_b" {
			assert.Equal(t, "Acme booking app", e.ProjectName)
			sub++
		}
	}
	assert.Equal(t, 3, sub)
}
