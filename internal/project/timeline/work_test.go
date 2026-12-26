package timeline

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
)

// TestWorkEntries (#3259): a change to an epic or a work item is named by its
// title as the page reads now, says the state, person or date it moved between,
// and opens on the project's Work tab.
func TestWorkEntries(t *testing.T) {
	v := &view{}
	for _, tc := range []struct {
		action, subject, from, to, note, want string
	}{
		{projectevent.WorkCreated, projectevent.SubjectWorkItem, "", "todo", "Send the survey", "Created Send the survey"},
		{projectevent.WorkCreated, projectevent.SubjectWorkItem, "", "todo", "", "Created an item that no longer exists"},
		{projectevent.WorkState, projectevent.SubjectWorkItem, "todo", "blocked", "Send the survey", "Send the survey moved from To Do to Blocked"},
		{projectevent.WorkState, projectevent.SubjectWorkItem, "todo", "doing", "Send the survey", "Send the survey moved from To Do to Doing"},
		{projectevent.WorkArchived, projectevent.SubjectWorkItem, "", "", "Send the survey", "Send the survey archived"},
		{projectevent.WorkRestored, projectevent.SubjectWorkItem, "", "", "Send the survey", "Send the survey restored from the archive"},
		{projectevent.EpicStatus, projectevent.SubjectEpic, "open", "", "Survey", "Survey moved from Open to none"},
		{projectevent.WorkAssigned, projectevent.SubjectWorkItem, "", "sam@example.com", "A", "A assigned to sam@example.com"},
		{projectevent.WorkAssigned, projectevent.SubjectWorkItem, "sam@example.com", "", "A", "A no longer assigned to sam@example.com"},
		{projectevent.EpicOwner, projectevent.SubjectEpic, "dana@example.com", "sam@example.com", "S", "S owned by sam@example.com instead of dana@example.com"},
		{projectevent.WorkDue, projectevent.SubjectWorkItem, "", "2026-12-19", "A", "A due 2026-12-19"},
		{projectevent.EpicDue, projectevent.SubjectEpic, "2026-12-19", "", "S", "S no longer due 2026-12-19"},
		{projectevent.WorkDue, projectevent.SubjectWorkItem, "2026-12-19", "2026-12-24", "A", "A due 2026-12-24 instead of 2026-12-19"},
		{projectevent.WorkMoved, projectevent.SubjectWorkItem, "kp_a", "kp_b", "", "An item that no longer exists moved to another epic"},
	} {
		r := &row{kind: KindProject, action: tc.action, subject: tc.subject, from: tc.from, to: tc.to, note: tc.note, project: "prj_1", item: "kp_1"}
		s := v.ofProject(r)
		assert.Equal(t, tc.want, s.summary, tc.action)
		assert.Equal(t, "/portal/projects/prj_1/work/kp_1", s.path)
		assert.Equal(t, linkWork, s.link)
	}
	s := v.ofProject(&row{kind: KindProject, action: projectevent.KeyChanged, subject: projectevent.SubjectProject, from: "AW", to: "WEB", project: "prj_1"})
	assert.Equal(t, "Changed the work item prefix from AW to WEB", s.summary)
}
