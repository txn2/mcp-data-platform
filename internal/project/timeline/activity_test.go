package timeline

import (
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/project/timeline/change"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
)

// TestCuts (#3322): a table has the shortest pieces that fit, days begin at
// midnight where the reader is, months on the 1st, and the last ends the time.
func TestCuts(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	require.NoError(t, err)
	day := func(y, m, d int) time.Time { return time.Date(y, time.Month(m), d, 0, 0, 0, 0, berlin) }
	for _, tc := range []struct {
		from, to    time.Time
		room        int
		step        string
		n           int
		first, next time.Time
	}{
		{day(2026, 12, 1), day(2026, 12, 31), 30, "1d", 30, day(2026, 12, 1), day(2026, 12, 2)},
		{day(2026, 12, 1), day(2026, 12, 31), 10, "3d", 10, day(2026, 12, 1), day(2026, 12, 4)},
		// A week on a phone, which has room for four columns.
		{day(2026, 12, 3), day(2026, 12, 10), 4, "3d", 3, day(2026, 12, 3), day(2026, 12, 6)},
		{day(2026, 10, 20), day(2026, 10, 31), 30, "1d", 11, day(2026, 10, 20), day(2026, 10, 21)},
		{day(2026, 10, 22), day(2026, 10, 29), 35, "6h", 28, day(2026, 10, 22), day(2026, 10, 22).Add(6 * time.Hour)},
		{day(2026, 10, 25), day(2026, 11, 1), 35, "6h", 28, day(2026, 10, 25), day(2026, 10, 25).Add(7 * time.Hour)},
		{day(2026, 3, 29), day(2026, 4, 5), 35, "6h", 28, day(2026, 3, 29), day(2026, 3, 29).Add(5 * time.Hour)},
		{day(2026, 10, 22), day(2026, 10, 30), 60, "1d", 8, day(2026, 10, 22), day(2026, 10, 23)},
		{day(2026, 12, 24), day(2026, 12, 25), 30, "1h", 24, day(2026, 12, 24), day(2026, 12, 24).Add(time.Hour)},
		{day(2025, 1, 15), day(2026, 12, 25), 24, "1mo", 24, day(2025, 1, 15), day(2025, 2, 1)},
		{day(1990, 5, 2), day(2026, 12, 25), 5, "1y", 6, day(1990, 5, 2), day(1991, 1, 1)},
	} {
		step, got := cuts(tc.from, tc.to, tc.room)
		assert.Equal(t, tc.step, step)
		if tc.step != "1y" {
			assert.Len(t, got, tc.n+1, tc.step)
		}
		assert.Equal(t, []time.Time{tc.first, tc.next}, got[:2])
		assert.Equal(t, tc.to, got[len(got)-1])
	}
}

// TestSentences: what each kind of change is said as, and what is gone or not
// the reader's to know is said without its name.
func TestSentences(t *testing.T) {
	v := &view{Reading: &project.Reading{Opens: map[string]string{"prj_o": "Store openings"}}, names: map[string]project.Item{
		"site/shop": {Name: "Harbor Street opening", Path: "/portal/sites/shop"}, "application/a": {Name: "Shift planner"},
		"asset/c": {Name: "Opening checklist"}, "prompt/p": {Name: "Write the notice"}, "automation/s": {Name: "Stock alerts"}, "resource/f": {Name: "Drawings"},
	}}
	const p, w, e, s = KindProject, projectevent.SubjectWorkItem, projectevent.SubjectEpic, project.KindSite
	for _, tc := range []struct {
		r    row
		want string
	}{
		{row{kind: p, action: projectevent.Renamed, from: "Harbor", to: "Harbor Street"}, "renamed the project from “Harbor” to Harbor Street"},
		{row{kind: p, action: projectevent.Archived}, "archived the project"},
		{row{kind: p, action: projectevent.Reopened}, "restored the project"},
		{row{kind: p, action: projectevent.Moved, item: "prj_o"}, "changed the parent project to Store openings"},
		{row{kind: p, action: projectevent.Moved, item: "prj_hidden"}, "changed the parent project to another project"},
		{row{kind: p, action: projectevent.Moved}, "removed the parent project"},
		{row{kind: p, action: projectevent.Related, item: "prj_o"}, "added the related project Store openings"},
		{row{kind: p, action: projectevent.Unrelated, item: "x"}, "removed the related project another project"},
		{row{kind: p, action: projectevent.KeyChanged, from: "HAR", to: "OPS"}, "changed the work item prefix from HAR to OPS"},
		{row{kind: p, action: projectevent.GroupAdded, note: "Opening"}, "added the attribute group Opening"},
		{row{kind: p, action: projectevent.GroupRemoved}, "removed the attribute group that no longer exists"},
		{row{kind: p, action: projectevent.AttributeSet, note: "Phase"}, "edited the attribute Phase"},
		{row{kind: p, action: projectevent.MemberGone, item: "analysts", subject: projectevent.SubjectPersona}, "removed everyone in analysts from the team"},
		{row{kind: p, action: projectevent.RoleChanged, item: "analysts", subject: projectevent.SubjectPersona, to: project.RoleLead}, "changed the role of everyone in analysts to Lead"},
		{row{kind: p, action: projectevent.Unlinked, subject: "site", item: "shop"}, "removed Harbor Street opening from the project"},
		{row{kind: p, action: projectevent.Linked, subject: "asset", item: "hidden"}, "added an asset to the project"},
		{row{kind: p, action: projectevent.WorkCreated, subject: w, ref: "OPS-1", note: "Order"}, "created OPS-1 Order"},
		{row{kind: p, action: projectevent.WorkCreated, subject: w}, "created an item that no longer exists"},
		{row{kind: p, action: projectevent.EpicCreated, subject: e, ref: "OPS-1", note: "Open"}, "created the epic Open"},
		{row{kind: p, action: projectevent.EpicStatus, subject: e, note: "Open", to: "closed"}, "closed the epic Open"},
		{row{kind: p, action: projectevent.WorkState, subject: w, ref: "OPS-1", note: "Van", to: "closed", outcome: "ato_work_dropped"}, "closed OPS-1 Van as dropped"},
		{row{kind: p, action: projectevent.WorkState, subject: w, ref: "OPS-1", note: "Van", from: "todo", to: "blocked"}, "moved OPS-1 Van from To Do to Blocked"},
		{row{kind: p, action: projectevent.WorkState, subject: w, ref: "OPS-1", note: "Van", to: "todo"}, "moved OPS-1 Van to To Do"},
		{row{kind: p, action: projectevent.WorkDue, subject: w, ref: "OPS-1", note: "Van", from: "2026-12-11"}, "removed the due date December 11 2026-12-11 from OPS-1 Van"},
		{row{kind: p, action: projectevent.EpicDue, subject: e, note: "Open", to: "2027-01-18"}, "set the due date of the epic Open to January 18 2027-01-18"},
		{row{kind: p, action: projectevent.WorkMoved, subject: w, ref: "OPS-1", note: "Van", from: "Open"}, "removed OPS-1 Van from the epic Open"},
		{row{kind: p, action: projectevent.WorkArchived, subject: w, ref: "OPS-1", note: "Van"}, "archived OPS-1 Van"},
		{row{kind: p, action: projectevent.WorkRestored, subject: w, ref: "OPS-1", note: "Van"}, "restored OPS-1 Van"},
		{row{kind: p, action: projectevent.EpicRenamed, subject: e, note: "Open"}, "renamed the epic Open"},
		{row{kind: p, action: projectevent.EpicRenamed, subject: e}, "renamed an epic that no longer exists"},
		{row{kind: p, action: projectevent.WorkDescribed, subject: w, ref: "OPS-1", note: "Van"}, "edited the description of OPS-1 Van"},
		{row{kind: s, item: "shop", subject: "promote", n: 14, to: "live"}, "released Harbor Street opening, release 14 to live"},
		{row{kind: s, item: "shop", subject: "branch", n: 14, to: "dev"}, "released Harbor Street opening, release 14 to dev from a branch"},
		{row{kind: s, item: "shop", subject: "application", n: 14, to: "dev"}, "released Harbor Street opening, release 14 to dev with its application"},
		{row{kind: s, item: "shop", subject: "rename", from: "dev", to: "preview"}, "renamed the environment dev of Harbor Street opening to preview"},
		{row{kind: s, item: "shop", subject: "redirect", from: "https://example.com", to: "old"}, "redirected old of Harbor Street opening to https://example.com"},
		{row{kind: s, item: "shop", subject: "offline", to: "live"}, "took Harbor Street opening offline on live"},
		{row{kind: s, item: "shop", subject: "online", to: "live"}, "brought Harbor Street opening back online on live"},
		{row{kind: "application", item: "a", action: change.Promoted, n: 3, to: "production"}, "released version 3 of Shift planner to production"},
		{row{kind: "application", item: "a", action: change.RolledBack, n: 5, m: 3}, "rolled Shift planner back to version 3"},
		{row{kind: "application", item: "a", action: change.Imported, n: 1}, "imported Shift planner from a file"},
		{row{kind: "automation", item: "s", action: change.Approved, n: 3}, "approved version 3 of Stock alerts"},
		{row{kind: "automation", item: "s", action: change.Saved, n: 1}, "created Stock alerts"},
		{row{kind: "prompt", item: "p", action: change.Approved, n: 2}, "approved version 2 of Write the notice"},
		{row{kind: "resource", item: "f", action: change.Saved, n: 2}, "uploaded version 2 of Drawings"},
		{row{kind: "asset", item: "c", action: change.Marked, from: "draft"}, "removed the status “draft” from Opening checklist"},
		{row{kind: "asset", item: "c", action: change.Verified, to: "yes"}, "verified Opening checklist"},
		{row{kind: "asset", item: "c", action: change.Verified}, "removed the verification of Opening checklist"},
		{row{kind: "asset", item: "c", action: change.Published, to: "4"}, "published version 4 of Opening checklist"},
		{row{kind: "asset", item: "c", action: change.Unpublished, from: "4"}, "unpublished version 4 of Opening checklist"},
	} {
		assert.Equal(t, tc.want, spoken(v.sentence(&tc.r), nil))
	}
	who := &row{kind: p, action: projectevent.MemberAdded, item: "zoe@example.com", to: project.RoleMember}
	assert.Equal(t, "added Zoë zoe@example.com to the team as Member", spoken(v.sentence(who), map[string]string{"zoe@example.com": "Zoë"}))
}
