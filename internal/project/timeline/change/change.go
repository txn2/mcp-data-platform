// Package change is the changes a project's timeline is made of (#3159): what a
// change can be, and for each kind of thing the statement that reads its history
// where that kind keeps it. A statement reads only what its Reader opens, and
// everything a caller sent is an argument of it.
package change

import (
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
)

// KindProject is the project's own changes, beside the kinds of work that keep
// a history.
const KindProject = "project"

// KindWork is a project's epics and work items, which the Timeline page shows
// as a kind of their own (#3322).
const KindWork = "work"

// The actions of linked work. A project's own are projectevent's.
const (
	Published   = "published"
	Unpublished = "unpublished"
	Promoted    = "promoted"
	RolledBack  = "rolled_back"
	Released    = "released"
	Imported    = "imported"
	Saved       = "saved"
	Restored    = "restored"
	Approved    = "approved"
	Marked      = "marked"
	Verified    = "verified"
	Environment = "environment_changed"
	Commented   = "commented"
	Ran         = "ran"
)

// Actions is every action an entry has, a project's own first.
var Actions = slices.Concat([]string{
	projectevent.Created, projectevent.Renamed, projectevent.Described, projectevent.Archived, projectevent.Reopened, projectevent.Moved,
	projectevent.Related, projectevent.Unrelated, projectevent.MemberAdded, projectevent.RoleChanged, projectevent.MemberGone,
	projectevent.Linked, projectevent.Unlinked, projectevent.GroupAdded, projectevent.GroupRemoved, projectevent.AttributeSet,
	projectevent.KeyChanged, projectevent.EpicCreated, projectevent.EpicStatus, projectevent.EpicOwner, projectevent.EpicStart,
	projectevent.EpicDue, projectevent.EpicDates, projectevent.WorkCreated, projectevent.WorkState, projectevent.WorkAssigned, projectevent.WorkStart, projectevent.WorkDue, projectevent.WorkDates,
	projectevent.WorkMoved, projectevent.WorkArchived, projectevent.WorkRestored, projectevent.WorkRenamed, projectevent.WorkDescribed,
	projectevent.EpicRenamed, projectevent.EpicDescribed, projectevent.PageMoved, projectevent.PageDeleted, projectevent.PageRestored,
	projectevent.LogEntryAdded, projectevent.LogEntryChanged, projectevent.LogEntryRemoved,
	projectevent.LogClosed, projectevent.LogOpened,
	projectevent.DateAdded, projectevent.DateChanged, projectevent.DateRemoved, projectevent.DateRestored,
}, firstOf(LogActions), []string{
	Published, Unpublished, Promoted, RolledBack, Released, Imported, Environment,
	Saved, Restored, Approved, Marked, Verified, Commented, Ran,
})

// firstOf is the names a list of names and words has.
func firstOf(list [][2]string) []string {
	out := make([]string, len(list))
	for i := range list {
		out[i] = list[i][0]
	}
	return out
}

// LogActions is what is done with a logbook in a project, each as both the page
// and the tool say it. Another one is a line here; the filters have it as part
// of WhatLog.
var LogActions = [][2]string{
	{projectevent.LogOn, "turned on"},
	{projectevent.LogOff, "turned off"},
}

const (
	// WhatRan is what a run is, beside the changes.
	WhatRan = "ran"
	// WhatLog is what is done with a logbook in a project.
	WhatLog = "log"
	// SubjectOwn marks a page or file that is the project's own.
	SubjectOwn = "own"
)

// WhatSQL is what a change c is, in the few words the page's filter offers: a
// project has forty actions, and a reader looks for "closed" or "released".
var WhatSQL = `CASE
	WHEN c.action = 'work_state' AND c.to_value = 'closed' THEN 'close'
	WHEN c.action IN ('created', 'work_created', 'epic_created', 'imported') THEN 'made'
	WHEN c.action = 'saved' AND c.n = 1 THEN CASE c.kind WHEN 'resource' THEN 'up' ELSE 'made' END
	WHEN c.action = 'saved' AND c.kind = 'knowledge_page' THEN 'edit'
	WHEN c.action IN ('described', 'work_described', 'epic_described') THEN 'desc'
	WHEN c.action IN ('attribute_changed', 'attribute_group_added', 'attribute_group_removed') THEN 'attr'
	WHEN c.action = 'member_added' THEN 'in'
	WHEN c.action = 'member_removed' THEN 'out'
	WHEN c.action = 'role_changed' THEN 'role'
	WHEN c.action = 'linked' THEN 'link'
	WHEN c.action = 'unlinked' THEN 'unlink'
	WHEN c.action IN ('work_state', 'work_assigned', 'work_archived', 'work_restored', 'page_moved') THEN 'state'
	WHEN c.action IN ('page_deleted', 'page_restored') THEN 'gone'
	WHEN c.action IN ('work_due', 'epic_due', 'work_dates', 'epic_dates') THEN 'due'
	WHEN c.action IN ('work_start', 'epic_start') THEN 'start'
	WHEN c.action IN ('work_moved', 'released', 'promoted', 'published') OR (c.action = 'approved' AND c.kind = 'prompt') THEN 'rel'
	WHEN c.action = 'log_entry_added' THEN 'log_add'
	WHEN c.action = 'log_entry_changed' THEN 'log_change'
	WHEN c.action = 'log_entry_removed' THEN 'log_remove'
	WHEN c.action IN ('` + strings.Join(firstOf(LogActions), "', '") + `') THEN '` + WhatLog + `'
	WHEN c.action IN ('log_closed', 'log_opened') THEN 'log_days'
	WHEN c.action IN ('date_added', 'date_changed', 'date_removed', 'date_restored') THEN 'date'
	WHEN c.action = 'commented' THEN 'comment'
	WHEN c.action = 'rolled_back' THEN 'back'
	WHEN c.action = 'environment_changed' THEN 'env'
	WHEN c.action IN ('saved', 'approved', 'verified') THEN 'ver'
	ELSE 'edit' END`

// WhatWords is the name of each what, in the order the filter lists them.
var WhatWords = [][2]string{
	{"made", "created"},
	{"desc", "description changed"},
	{"attr", "attribute changed"},
	{"in", "added to the team"},
	{"out", "removed from the team"},
	{"role", "role changed"},
	{"link", "linked"},
	{"unlink", "unlinked"},
	{"log_add", "entry recorded"},
	{"log_change", "entry changed"},
	{"log_remove", "entry deleted"},
	{WhatLog, "logbook turned on or off"},
	{"log_days", "logbook days closed or opened"},
	{"comment", "commented"},
	{"state", "status changed"},
	{"close", "closed"},
	{"due", "due date changed"},
	{"start", "start date changed"},
	{"date", "date added, changed or deleted"},
	{"rel", "released"},
	{"back", "rolled back"},
	{"env", "environment changed"},
	{"gone", "deleted or restored"},
	{WhatRan, "runs"},
	{"ver", "new version"},
	{"edit", "changed"},
	{"up", "uploaded"},
}

// WhatOfKind is the names that differ for one kind.
var WhatOfKind = map[string]string{
	KindWork + ":rel": "linked to another item", KindWork + ":edit": "epic changed", KindProject + ":edit": "name, location or status changed",
	project.KindPrompt + ":rel": "current version changed", project.KindAsset + ":rel": "version published",
}
