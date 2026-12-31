//go:build integration

package timeline

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/project/timeline/change"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/project"
)

// busy is opening with what is saved over and over: a report the automation
// saves every hour of December 15, the last three times in the hands of a run
// that wrote as its owner; four versions of it by dana's assistant and two by
// dana on the 16th; and a file that an automation of a name nobody knows saved.
func busy(t *testing.T) *Service {
	t.Helper()
	s := opening(t)
	run(t, s,
		`INSERT INTO portal_assets (id, owner_id, name, content_type, s3_bucket, s3_key, current_version) VALUES ('report', 'o', 'Stock report', 'text/html', 'b', 'k', 30)`,
		`INSERT INTO script_runs (id, script_id, script_version_id, trigger_kind, status, created_at) SELECT 'job' || n, '`+nightly+`', '`+version+`', 'schedule', 'succeeded', '2026-12-01T00:00:00Z' FROM generate_series(1, 24) n`,
		`INSERT INTO portal_asset_versions (id, asset_id, version, s3_key, s3_bucket, content_type, size_bytes, created_by, by_agent, written_by_run, change_summary, created_at)
			SELECT 'rep' || n, 'report', n, 'k', 'b', 'text/html', 1, CASE WHEN n > 21 THEN 'dana@example.com' ELSE 'script:nightly-import' END, TRUE, 'job' || n, 'data refresh: nightly-import v1, run job' || n, '2026-12-14T23:30:00Z'::timestamptz + n * INTERVAL '1 hour' FROM generate_series(1, 24) n`,
		`INSERT INTO portal_asset_versions (id, asset_id, version, s3_key, s3_bucket, content_type, size_bytes, created_by, by_agent, change_summary, created_at)
			SELECT 'rep' || n, 'report', n, 'k', 'b', 'text/html', 1, 'dana@example.com', n < 29, 'Wording ' || n, '2026-12-16T09:00:00Z'::timestamptz + n * INTERVAL '1 minute' FROM generate_series(25, 30) n`,
		`INSERT INTO resource_versions (resource_id, version, mime_type, size_bytes, s3_key, uploader_sub, uploader_email, by_agent, change_summary, created_at)
			SELECT 'plan', n, 'application/pdf', 1, 'k', 'script:gone-one', '', TRUE, 'gone-one draft, run 7f', '2026-12-16T11:00:00Z'::timestamptz + n * INTERVAL '1 minute' FROM generate_series(2, 4) n`)
	items := s.Projects.Items.(shared)
	items.names["asset/report"] = "Stock report"
	items.opens[dana]["asset/report"] = Reach{Whole: true, Versions: true}
	run(t, s, `INSERT INTO project_links (project_id, kind, item_id, linked_by, linked_at) VALUES ('prj_a', 'asset', 'report', 'dana@example.com', '2026-12-02T00:00:00Z')`)
	return s
}

// TestVersionsOfOneDayAreOneLineRealDB (#3735): what one automation, or one
// person's assistant, saved of one thing in a day is one line with their number
// and all of them behind it. What a person saved themselves is a line each.
func TestVersionsOfOneDayAreOneLineRealDB(t *testing.T) {
	s := busy(t)
	got := asked(t, s, dana, Ask{From: at(15, 0, 0), Kinds: []string{project.KindAsset}})
	assert.Equal(t, []string{
		"saved version 30 of Stock report | " + dana + " | Wording 30", "saved version 29 of Stock report | " + dana + " | Wording 29",
		"saved 4 versions of Stock report | " + dana + " | ", "created Stock report and saved 23 more versions |  | ",
	}, allSaid(got))
	assert.Equal(t, []any{4, Sum{Changes: 4}}, []any{got.Total, got.Sum})
	report := got.Lines[3]
	assert.Equal(t, &By{Name: "nightly-import", Path: "/portal/automations/" + nightly}, report.Automation)
	assert.False(t, report.Agent, "an automation is nobody's assistant")
	assert.True(t, got.Lines[2].Agent)
	assert.Equal(t, at(15, 23, 30), report.At, "it stands where the newest of them does")
	require.Len(t, report.Versions, 24)
	assert.Zero(t, report.VersionCount, "all of them are listed")
	assert.Equal(t, Version{At: at(15, 23, 30), Name: "Version 24", Path: "/portal/assets/report?version=24"}, report.Versions[0])
	assert.Equal(t, "Version 1", report.Versions[23].Name)
	assert.Empty(t, got.Lines[0].Versions, "a line of one version opens to nothing")

	files := asked(t, s, dana, Ask{From: at(15, 0, 0), Kinds: []string{project.KindResource}})
	assert.Equal(t, []string{"saved 3 versions of Drawings |  | "}, allSaid(files))
	assert.Equal(t, &By{Name: anAutomation}, files.Lines[0].Automation, "nothing says which it was")
}

// TestNoRunAndNoPrincipalRealDB: the id of a run and the name a run signs with
// are in no answer, and no search finds a line by them.
func TestNoRunAndNoPrincipalRealDB(t *testing.T) {
	s := busy(t)
	for _, who := range []string{dana, priya} {
		got := readAll(t, s, project.Actor{Email: who}, "script:", "job24", "refresh:", "gone-one")
		for _, never := range []string{"script:", "run job", "data refresh", "gone-one"} {
			assert.NotContains(t, got, never, who)
		}
	}
	page, err := s.List(context.Background(), project.Actor{Email: dana}, Query{Project: "prj_a", From: at(15, 0, 0), To: at(16, 0, 0), Kinds: []string{project.KindAsset}})
	require.NoError(t, err)
	require.Len(t, page.Entries, 24, "an agent is answered each version")
	assert.Equal(t, []any{"Stock report saved, version 24", "nightly-import", "", false, ""}, []any{page.Entries[0].Summary, page.Entries[0].Who, page.Entries[0].Actor, page.Entries[0].Agent, page.Entries[0].Note})
	assert.Equal(t, &By{Name: "nightly-import", Path: "/portal/automations/" + nightly}, page.Entries[0].Automation)

	items := s.Projects.Items.(shared)
	delete(items.opens[dana], "automation/"+nightly)
	hiddenOne := asked(t, s, dana, Ask{From: at(15, 0, 0), To: at(16, 0, 0), Kinds: []string{project.KindAsset}})
	assert.Equal(t, &By{Name: anAutomation}, hiddenOne.Lines[0].Automation, "one the reader cannot open is not named")
}

// TestAnAutomationIsNamedAfterItsRunIsGoneRealDB: when the run is no longer
// kept, the record of what has written the file names the automation, and two
// that may be meant name none.
func TestAnAutomationIsNamedAfterItsRunIsGoneRealDB(t *testing.T) {
	s := busy(t)
	day := Ask{From: at(15, 0, 0), To: at(16, 0, 0), Kinds: []string{project.KindAsset}}
	run(t, s, `DELETE FROM script_runs WHERE id LIKE 'job%'`)
	produced := func(id, label string) string {
		return fmt.Sprintf(`INSERT INTO content_producers (target_kind, target_id, producer_kind, producer_id, producer_label) VALUES ('%s', 'report', '%s', '%s', '%s')`, producedby.TargetAsset, producedby.KindScript, id, label)
	}
	run(t, s, produced(nightly, "nightly-import"))
	got := asked(t, s, dana, day)
	require.Len(t, got.Lines, 1)
	assert.Equal(t, "nightly-import", got.Lines[0].Automation.Name)
	run(t, s, produced("99999999-9999-9999-9999-999999999999", "another"))
	got = asked(t, s, dana, day)
	assert.Equal(t, []string{"saved 3 versions of Stock report", "created Stock report and saved 20 more versions"}, sentences(got), "the three that name their owner alone may be of either")
	assert.Equal(t, []string{anAutomation, "nightly-import"}, []string{got.Lines[0].Automation.Name, got.Lines[1].Automation.Name})
}

// TestADayIsTheReadersRealDB: the versions of a day are those between two
// midnights where the reader is.
func TestADayIsTheReadersRealDB(t *testing.T) {
	s := busy(t)
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	require.NoError(t, err)
	got := asked(t, s, dana, Ask{From: at(14, 15, 0), To: at(16, 0, 0), Kinds: []string{project.KindAsset}, Zone: tokyo})
	assert.Equal(t, []string{"saved 9 versions of Stock report", "created Stock report and saved 14 more versions"}, sentences(got))
	assert.Equal(t, []int{9, 15}, []int{len(got.Lines[0].Versions), len(got.Lines[1].Versions)})
}

// TestPagesHoldWholeLinesOfVersionsRealDB: a line of versions is on one page,
// each page is full, and the list, the table and the filters count the same.
func TestPagesHoldWholeLinesOfVersionsRealDB(t *testing.T) {
	s, ctx, who := busy(t), context.Background(), project.Actor{Email: dana}
	for _, limit := range []int{1, 2, 3} {
		a, seen := Ask{Limit: limit, From: at(14, 0, 0)}, []string{}
		for {
			page := asked(t, s, dana, a)
			for _, l := range page.Lines {
				seen = append(seen, l.ID)
			}
			if a.Cursor = page.NextCursor; a.Cursor == "" {
				assert.Equal(t, page.Total, len(seen), "pages of %d", limit)
				break
			}
			assert.Len(t, page.Lines, limit)
		}
		assert.Len(t, asked(t, s, dana, Ask{Limit: 500, From: at(14, 0, 0)}).Lines, len(seen))
	}
	table, err := s.Table(ctx, who, Ask{From: at(1, 0, 0)}.of("prj_a"))
	require.NoError(t, err)
	listed := asked(t, s, dana, Ask{From: at(1, 0, 0)})
	assert.Equal(t, listed.Sum, table.Sum)
	word := Ask{From: at(1, 0, 0), Text: "stock report"}
	found, err := s.Table(ctx, who, word.of("prj_a"))
	require.NoError(t, err)
	assert.Equal(t, asked(t, s, dana, word).Sum, found.Sum)
	named := slices.DeleteFunc(sentences(asked(t, s, dana, Ask{Limit: 500, From: at(1, 0, 0)})), func(said string) bool { return !strings.Contains(said, "Stock report") })
	assert.Len(t, named, 4)
	assert.Equal(t, len(named), found.Sum.Changes, "a search counts the lines that name it: %v", named)
	offered, err := s.Offer(ctx, who, Ask{From: at(1, 0, 0)}.of("prj_a"))
	require.NoError(t, err)
	kinds, people := 0, 0
	for _, k := range offered.Kinds {
		kinds += k.Count
	}
	for _, p := range offered.People {
		people += p.Count
	}
	assert.Equal(t, []int{listed.Sum.Changes + listed.Sum.Runs, kinds}, []int{kinds, people}, "a line is counted once")
}

// TestAFilterFindsALineOfVersionsByAllItIsRealDB: a line with the first version
// is found as created and as a new version, and the filters say so.
func TestAFilterFindsALineOfVersionsByAllItIsRealDB(t *testing.T) {
	s, day := busy(t), Ask{From: at(15, 0, 0), To: at(16, 0, 0)}
	offered, err := s.Offer(context.Background(), project.Actor{Email: dana}, day.of("prj_a"))
	require.NoError(t, err)
	assert.Contains(t, offered.What, Count{Value: "asset:made", Label: "created", Count: 1})
	assert.Contains(t, offered.What, Count{Value: "asset:ver", Label: "new version", Count: 1})
	for _, what := range []string{"asset:made", "asset:ver"} {
		day.What = []string{what}
		assert.Equal(t, []string{"created Stock report and saved 23 more versions"}, sentences(asked(t, s, dana, day)), what)
	}
	day.What = []string{"asset:"}
	assert.Empty(t, asked(t, s, dana, day).Lines)
	assert.Len(t, asked(t, s, dana, Ask{Text: "nightly-import stock report"}).Lines, 1, "a line is found by its automation")
	assert.Len(t, asked(t, s, dana, Ask{Text: "wording 26"}).Lines, 1, "and by a note of one of its versions")
	assert.Len(t, asked(t, s, dana, Ask{Kinds: []string{project.KindAsset}, People: []string{Automations}, From: at(15, 0, 0)}).Lines, 1, "it is what no person did")
}

// TestALongListOfVersionsSaysHowManyRealDB: a line lists the newest of a great
// many versions, and says how many there are.
func TestALongListOfVersionsSaysHowManyRealDB(t *testing.T) {
	s := busy(t)
	run(t, s, `INSERT INTO portal_asset_versions (id, asset_id, version, s3_key, s3_bucket, content_type, size_bytes, created_by, by_agent, created_at)
		SELECT 'min' || n, 'report', n, 'k', 'b', 'text/html', 1, 'script:nightly-import', TRUE, '2026-12-17T00:00:00Z'::timestamptz + n * INTERVAL '1 minute' FROM generate_series(100, 599) n`)
	got := asked(t, s, dana, Ask{From: at(17, 0, 0), Kinds: []string{project.KindAsset}})
	require.Len(t, got.Lines, 1)
	assert.Equal(t, []any{change.MaxVersions, 500, "Version 599"}, []any{len(got.Lines[0].Versions), got.Lines[0].VersionCount, got.Lines[0].Versions[0].Name})
	assert.True(t, strings.HasPrefix(spoken(got.Lines[0].Said, nil), "saved 500 versions"))
}
