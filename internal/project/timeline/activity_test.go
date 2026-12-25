package timeline

import (
	"testing"
	"time"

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
		{day(2026, 10, 20), day(2026, 10, 31), 30, "1d", 11, day(2026, 10, 20), day(2026, 10, 21)},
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
		{row{kind: p, action: projectevent.Renamed, from: "Harbor", to: "Harbor Street"}, "changed the name from “Harbor” to Harbor Street"},
		{row{kind: p, action: projectevent.Archived}, "archived the project"},
		{row{kind: p, action: projectevent.Reopened}, "made the project active again"},
		{row{kind: p, action: projectevent.Moved, item: "prj_o"}, "moved the project under Store openings"},
		{row{kind: p, action: projectevent.Moved, item: "prj_hidden"}, "moved the project under another project"},
		{row{kind: p, action: projectevent.Moved}, "moved the project to the top level"},
		{row{kind: p, action: projectevent.Related, item: "prj_o"}, "said that the project goes with Store openings"},
		{row{kind: p, action: projectevent.Unrelated, item: "x"}, "said that the project no longer goes with another project"},
		{row{kind: p, action: projectevent.KeyChanged, from: "HAR", to: "OPS"}, "changed the letters before the numbers of work from HAR to OPS"},
		{row{kind: p, action: projectevent.GroupAdded, note: "Opening"}, "added the attribute group Opening"},
		{row{kind: p, action: projectevent.GroupRemoved}, "removed the attribute group since deleted"},
		{row{kind: p, action: projectevent.AttributeSet, note: "Phase"}, "changed the attribute Phase"},
		{row{kind: p, action: projectevent.MemberGone, item: "analysts", subject: projectevent.SubjectPersona}, "took everyone in analysts off the team"},
		{row{kind: p, action: projectevent.RoleChanged, item: "analysts", subject: projectevent.SubjectPersona, to: project.RoleLead}, "made everyone in analysts a Lead"},
		{row{kind: p, action: projectevent.Unlinked, subject: "site", item: "shop"}, "took Harbor Street opening out of the project"},
		{row{kind: p, action: projectevent.Linked, subject: "asset", item: "hidden"}, "added an asset to the project"},
		{row{kind: p, action: projectevent.WorkCreated, subject: w, ref: "OPS-1", note: "Order"}, "created OPS-1 Order"},
		{row{kind: p, action: projectevent.WorkCreated, subject: w}, "created an item since deleted"},
		{row{kind: p, action: projectevent.EpicCreated, subject: e, ref: "OPS-1", note: "Open"}, "created the epic Open"},
		{row{kind: p, action: projectevent.EpicStatus, subject: e, note: "Open", to: "closed"}, "closed the epic Open"},
		{row{kind: p, action: projectevent.WorkState, subject: w, ref: "OPS-1", note: "Van", to: "closed", outcome: "ato_work_dropped"}, "closed OPS-1 Van without doing it"},
		{row{kind: p, action: projectevent.WorkDue, subject: w, ref: "OPS-1", note: "Van", from: "2026-12-11"}, "took the day December 11 2026-12-11 off OPS-1 Van"},
		{row{kind: p, action: projectevent.EpicDue, subject: e, note: "Open", to: "2027-01-18"}, "set the day of the epic Open to January 18 2027-01-18"},
		{row{kind: p, action: projectevent.WorkMoved, subject: w, ref: "OPS-1", note: "Van", from: "Open"}, "said that OPS-1 Van no longer belongs with Open"},
		{row{kind: p, action: projectevent.WorkArchived, subject: w, ref: "OPS-1", note: "Van"}, "moved OPS-1 Van to the archive"},
		{row{kind: p, action: projectevent.WorkRestored, subject: w, ref: "OPS-1", note: "Van"}, "brought OPS-1 Van back from the archive"},
		{row{kind: p, action: projectevent.EpicRenamed, subject: e, note: "Open"}, "changed the name of the epic Open"},
		{row{kind: p, action: projectevent.WorkDescribed, subject: w, ref: "OPS-1", note: "Van"}, "changed the description of OPS-1 Van"},
		{row{kind: s, item: "shop", subject: "promote", n: 14, to: "live"}, "released Harbor Street opening, release 14 to live"},
		{row{kind: s, item: "shop", subject: "branch", n: 14, to: "dev"}, "released Harbor Street opening, release 14 to dev from a branch"},
		{row{kind: s, item: "shop", subject: "application", n: 14, to: "dev"}, "released Harbor Street opening, release 14 to dev with its application"},
		{row{kind: s, item: "shop", subject: "rename", from: "dev", to: "preview"}, "changed the name of the environment dev of Harbor Street opening to preview"},
		{row{kind: s, item: "shop", subject: "redirect", from: "https://example.com", to: "old"}, "sent old of Harbor Street opening to https://example.com"},
		{row{kind: s, item: "shop", subject: "offline", to: "live"}, "took Harbor Street opening offline on live"},
		{row{kind: s, item: "shop", subject: "online", to: "live"}, "brought Harbor Street opening back online on live"},
		{row{kind: "application", item: "a", action: ActionPromoted, n: 3, to: "production"}, "put version 3 of Shift planner on production"},
		{row{kind: "application", item: "a", action: ActionRolledBack, n: 5, m: 3}, "rolled Shift planner back to version 3"},
		{row{kind: "application", item: "a", action: ActionImported, n: 1}, "brought in Shift planner from a file"},
		{row{kind: "automation", item: "s", action: ActionApproved, n: 3}, "approved version 3 of Stock alerts"},
		{row{kind: "automation", item: "s", action: ActionSaved, n: 1}, "created Stock alerts"},
		{row{kind: "prompt", item: "p", action: ActionApproved, n: 2}, "made version 2 of Write the notice the one in use"},
		{row{kind: "resource", item: "f", action: ActionSaved, n: 2}, "uploaded version 2 of Drawings"},
		{row{kind: "asset", item: "c", action: ActionMarked, from: "draft"}, "took the mark “draft” off Opening checklist"},
		{row{kind: "asset", item: "c", action: ActionVerified, to: "yes"}, "said that Opening checklist is still right"},
		{row{kind: "asset", item: "c", action: ActionVerified}, "said that Opening checklist is no longer sure to be right"},
		{row{kind: "asset", item: "c", action: ActionPublished, to: "4"}, "made version 4 of Opening checklist the one everyone reads"},
		{row{kind: "asset", item: "c", action: ActionUnpublished, from: "4"}, "took back that everyone reads version 4 of Opening checklist"},
	} {
		assert.Equal(t, tc.want, spoken(v.sentence(&tc.r), nil))
	}
	who := &row{kind: p, action: projectevent.MemberAdded, item: "zoe@example.com", to: project.RoleMember}
	assert.Equal(t, "added Zoë zoe@example.com to the team as a Member", spoken(v.sentence(who), map[string]string{"zoe@example.com": "Zoë"}))
}
