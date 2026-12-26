package timeline

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
)

// TestWhoHasTheWork (#3322): giving work to somebody and taking it from them
// name the person, and an epic has an owner where a work item has somebody who
// does it.
func TestWhoHasTheWork(t *testing.T) {
	const sam = "sam@example.com"
	v := &view{names: map[string]project.Item{"site/shop": {Name: "Harbor Street opening"}}}
	for _, tc := range []struct {
		r    row
		want string
	}{
		{row{action: projectevent.EpicOwner, subject: projectevent.SubjectEpic, note: "Open", to: sam}, "made Sam sam@example.com the owner of Open"},
		{row{action: projectevent.EpicOwner, subject: projectevent.SubjectEpic, note: "Open", from: sam}, "took the epic Open from Sam sam@example.com. Nobody owns it now"},
		{row{action: projectevent.WorkAssigned, subject: projectevent.SubjectWorkItem, ref: "OPS-1", note: "Van", from: sam}, "took OPS-1 Van from Sam sam@example.com. Nobody does it now"},
		{row{kind: project.KindSite, item: "shop", subject: "access", n: 3, to: "who may view"}, "changed who may view of Harbor Street opening, release 3"},
	} {
		if tc.r.kind == "" {
			tc.r.kind = KindProject
		}
		assert.Equal(t, tc.want, spoken(v.sentence(&tc.r), map[string]string{sam: "Sam"}))
	}
}

// TestEntriesOfPagesAndTexts: an entry about a page or an item names it by its
// title, says that it is gone where it is, and opens only what is there.
func TestEntriesOfPagesAndTexts(t *testing.T) {
	const page, item = projectevent.SubjectPage, projectevent.SubjectWorkItem
	for _, tc := range []struct{ action, subject, note, want, path string }{
		{projectevent.PageRestored, page, "Keys", "Brought back the page Keys", "/portal/projects/prj_1/knowledge/kp_1"},
		{projectevent.PageRestored, page, "", "Brought back the page that is gone now", "/portal/projects/prj_1/knowledge/kp_1"},
		{projectevent.PageDeleted, page, "Keys", "Deleted the page Keys", ""},
		{projectevent.WorkRenamed, item, "Order the tills", "Renamed Order the tills", "/portal/projects/prj_1/work/kp_1"},
		{projectevent.EpicRenamed, projectevent.SubjectEpic, "", "Renamed an item since deleted", "/portal/projects/prj_1/work/kp_1"},
		{projectevent.WorkDescribed, item, "Order the tills", "Changed the text of Order the tills", "/portal/projects/prj_1/work/kp_1"},
	} {
		s := (&view{}).ofProject(&row{kind: KindProject, action: tc.action, subject: tc.subject, note: tc.note, project: "prj_1", item: "kp_1"})
		assert.Equal(t, tc.want, s.summary)
		assert.Equal(t, tc.path, s.path, tc.want)
	}
}
