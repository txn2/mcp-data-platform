package timeline

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/project/timeline/change"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
)

// What an entry links to, as the page says "Open <link>".
const (
	linkRelease = "release"
	linkVersion = "version"
	linkTeam    = "Team"
	linkDetails = "Details"
	linkWork    = "Work"

	linkKnowledge = "Knowledge"
	linkComment   = "comment"
)

// said is what an entry says: the line, the name in it, and where it happened.
type said struct{ summary, name, path, link string }

// entry is r as the reader is shown it.
func (v *view) entry(r *row) Entry {
	e := Entry{
		ID: r.key, At: r.at, Kind: r.kind, Action: r.action, Actor: r.actor, Agent: r.agent, Who: who(r.actor, r.agent), Note: r.note,
		Project: r.project, ProjectName: v.projects[r.project], Automation: r.by, Comment: r.comment,
	}
	if r.by != nil {
		e.Who = r.by.Name
	}
	var s said
	switch {
	case r.action == change.Commented:
		s = commentChange(r)
	case r.kind == KindProject:
		s, e.Note = v.ofProject(r), r.wrote()
	case r.action == change.Ran:
		s = v.ofRuns(r, &e)
	default:
		s = v.ofWork(r)
	}
	e.Summary, e.Name, e.Path, e.Link = s.summary, s.name, s.path, s.link
	e.BeforeLink = v.before(r)
	return e
}

// who is the person an entry names, "agent for" them when a tool call made the
// change.
func who(actor string, agent bool) string {
	if agent && actor != "" {
		return "agent for " + actor
	}
	return actor
}

// before reports whether r is work done before its item was linked.
func (v *view) before(r *row) bool {
	if r.kind == KindProject || r.action == change.Ran {
		return false
	}
	it, ok := v.held[ref(r.kind, r.item)]
	return ok && r.at.Before(it.linked)
}

const (
	space = " "
)

// about is a line that starts with the item's name.
func about(name, rest string) said { return said{summary: name + rest, name: name} }

// ending is a line that ends with a name, or with other words where the reader
// is not told it.
func ending(before, name, otherwise string) said {
	if name == "" {
		return said{summary: before + space + otherwise}
	}
	return said{summary: before + space + name, name: name}
}

// at is s with where it happened.
func (s said) at(path, link string) said {
	s.path, s.link = path, link
	return s
}

func projectPath(id, tab string) string { return "/portal/projects/" + url.PathEscape(id) + tab }

// roleWords is a role as a person is said to hold it.
func roleWords(role string) string {
	switch role {
	case project.RoleLead:
		return "Lead"
	case project.RoleMember:
		return "Member"
	case project.RoleViewer:
		return "Viewer"
	}
	return role
}

// ofProject is a change to the project itself.
func (v *view) ofProject(r *row) said {
	switch r.action {
	case projectevent.MemberAdded, projectevent.RoleChanged, projectevent.MemberGone:
		return teamChange(r).at(projectPath(r.project, "/team"), linkTeam)
	case projectevent.Linked, projectevent.Unlinked:
		return v.linkChange(r)
	case projectevent.Moved, projectevent.Related, projectevent.Unrelated:
		return v.besides(r)
	}
	if r.subject == projectevent.SubjectWorkItem || r.subject == projectevent.SubjectEpic {
		return workChange(r).at(projectPath(r.project, "/work/"+url.PathEscape(r.item)), linkWork)
	}
	if r.subject == projectevent.SubjectPage {
		return pageChange(r)
	}
	if changesWorkAttribute(r) {
		return attributeOfWork(r)
	}
	if r.subject == projectevent.SubjectLogEntry {
		return entryChange(r)
	}
	if r.subject == projectevent.SubjectDate {
		return said{summary: capital(plain(sentenceOfDate(r))), name: r.note}.at(projectPath(r.project, "/details"), linkDetails)
	}
	return v.recordChange(r).at(projectPath(r.project, "/details"), linkDetails)
}

func pagePath(r *row) string { return projectPath(r.project, "/knowledge/"+url.PathEscape(r.item)) }

// pageChange is a page of the project that was moved, deleted or brought back.
func pageChange(r *row) said {
	switch r.action {
	case projectevent.PageDeleted:
		return ending("Deleted the page", r.note, gone)
	case projectevent.PageRestored:
		return ending("Restored the page", r.note, gone).at(pagePath(r), linkKnowledge)
	}
	return ending("Moved the page", r.note, gone).at(pagePath(r), linkKnowledge)
}

func teamChange(r *row) said {
	name := r.item
	if r.subject == projectevent.SubjectPersona {
		name = "Everyone in " + r.item
	}
	switch r.action {
	case projectevent.MemberAdded:
		return about(name, " added as a "+roleWords(r.to))
	case projectevent.RoleChanged:
		return about(name, fmt.Sprintf(" changed from %s to %s", roleWords(r.from), roleWords(r.to)))
	}
	return about(name, " removed from the team")
}

// linkChange names the linked item to a reader who opens it, and its kind alone
// to anyone else.
func (v *view) linkChange(r *row) said {
	it, opens := v.names[ref(r.subject, r.item)]
	verb := "Linked"
	if r.action == projectevent.Unlinked {
		verb = "Unlinked"
	}
	s := ending(verb, it.Name, kindWords(r.subject))
	if opens && it.Path != "" {
		s = s.at(it.Path, strings.TrimPrefix(strings.TrimPrefix(kindWords(r.subject), "a "), "an "))
	}
	return s
}

// besides is a change that names another project, to a reader who opens it.
func (v *view) besides(r *row) said {
	name := v.Opens[r.item]
	var s said
	switch {
	case r.action == projectevent.Related:
		s = ending("Related to", name, "another project")
	case r.action == projectevent.Unrelated:
		s = ending("No longer related to", name, "another project")
	case r.item == "":
		return said{summary: "Removed the parent project"}
	default:
		s = ending("Parent project changed to", name, "another project")
	}
	if name != "" {
		s = s.at(projectPath(r.item, ""), "project")
	}
	return s
}

func (v *view) recordChange(r *row) said {
	switch r.action {
	case projectevent.Created:
		return ending("Created", v.projects[r.project], "the project")
	case projectevent.Renamed:
		return ending("Renamed from "+r.from+" to", r.to, "")
	case projectevent.Described:
		return said{summary: "Changed the description"}
	case projectevent.Archived:
		return said{summary: "Archived the project"}
	case projectevent.Reopened:
		return said{summary: "Restored the project"}
	case projectevent.KeyChanged:
		return said{summary: "Changed the work item prefix from " + r.from + " to " + r.to}
	case projectevent.GroupAdded, projectevent.GroupRemoved:
		return groupChange(r)
	case projectevent.LogClosed, projectevent.LogOpened:
		return daysChange(r)
	}
	if did := didToLog(r.action); did != "" {
		return ending(capital(did), r.note, aLog)
	}
	return ending("Changed", r.note, "an attribute "+gone)
}

// groupChange is an attribute group added to the project or taken off it, or
// turned on or off for its epics or its work items.
func groupChange(r *row) said {
	verb := "Added"
	if r.action == projectevent.GroupRemoved {
		verb = "Removed"
	}
	s := ending(verb, r.note, "an attribute group "+gone)
	if r.to != "" {
		s.summary += onOff(r) + theirKind(r.to)
	}
	return s
}

// onOff joins a group to the kind it was turned on or off for.
func onOff(r *row) string {
	if r.action == projectevent.GroupRemoved {
		return " from "
	}
	return " to "
}

// theirKind is the items of a project a group is turned on or off for.
func theirKind(kind string) string {
	if kind == projectevent.SubjectEpic {
		return "the epics"
	}
	return "the work items"
}

// attributeOfWork is a change to an attribute of an epic or a work item. The
// attribute is named and its value never is.
func attributeOfWork(r *row) said {
	it := r.from
	if it == "" {
		it = oneGone
	}
	s := ending("Changed", r.note, "an attribute "+gone)
	s.summary += " of " + it
	return s.at(workPath(r), linkWork)
}

// didToLog is what action did with a logbook, "" for another kind of action.
func didToLog(action string) string {
	for _, a := range change.LogActions {
		if a[0] == action {
			return a[1]
		}
	}
	return ""
}

// capital is s as a sentence starts with it.
func capital(s string) string { return strings.ToUpper(s[:1]) + s[1:] }

// aLog is a logbook whose name went with it.
const aLog = "a logbook " + gone

// daysChange is the days of a logbook closed on the project, or opened again.
func daysChange(r *row) said {
	if r.action == projectevent.LogOpened {
		return ending("Opened all days of", r.note, aLog)
	}
	s := ending("Closed", r.note, aLog)
	s.summary += " up to " + r.to
	return s
}

// entryVerb is what became of an entry of a logbook, before the name of it.
func entryVerb(r *row) string {
	switch {
	case r.action == projectevent.LogEntryRemoved:
		return "deleted an entry from "
	case r.note == "":
		return entryVerbs[r.action] + "an entry in "
	}
	return entryVerbs[r.action]
}

var entryVerbs = map[string]string{projectevent.LogEntryAdded: "recorded ", projectevent.LogEntryChanged: "changed "}

// entryChange is an entry of a logbook recorded, changed or deleted: the
// sentence the page has, with what the entry holds.
func entryChange(r *row) said {
	s := plain(sentenceOfEntry(r))
	path := projectPath(r.project, "")
	if r.n > 0 {
		path = workPath(r)
	}
	return said{summary: capital(s), name: r.note, path: path, link: linkWork}
}

// workPath is the page of the item r changed an attribute of, or an entry on.
func workPath(r *row) string { return projectPath(r.project, "/work/"+url.PathEscape(r.ref)) }

// changesWorkAttribute reports whether r is a change to an attribute of an epic
// or a work item.
func changesWorkAttribute(r *row) bool {
	return r.subject == projectevent.SubjectAttribute && r.n > 0
}

// workChange is a change to an epic or a work item, named by its title as the
// page reads now. The values beside it are a state, an address or a date.
func workChange(r *row) said {
	name := r.note
	if name == "" {
		name = "An item " + gone
	}
	switch r.action {
	case projectevent.WorkCreated, projectevent.EpicCreated:
		return ending("Created", r.note, oneGone)
	case projectevent.WorkState, projectevent.EpicStatus:
		return about(name, " moved from "+stateWords(r.from)+" to "+stateWords(r.to))
	case projectevent.WorkAssigned, projectevent.EpicOwner:
		return about(name, personChange(r.action == projectevent.EpicOwner, r.from, r.to))
	case projectevent.WorkDue, projectevent.EpicDue:
		return about(name, dayChange(" due ", r.from, r.to))
	case projectevent.WorkStart, projectevent.EpicStart:
		return about(name, dayChange(" starts ", r.from, r.to))
	case projectevent.WorkDates, projectevent.EpicDates:
		return about(name, dayChange(" planned for ", plain(bothDays(r.from)), plain(bothDays(r.to))))
	case projectevent.WorkArchived:
		return about(name, " archived")
	case projectevent.WorkRestored:
		return about(name, " restored from the archive")
	case projectevent.WorkRenamed, projectevent.EpicRenamed:
		return ending("Renamed", r.note, oneGone)
	case projectevent.WorkDescribed, projectevent.EpicDescribed:
		return ending("Edited the description of", r.note, oneGone)
	}
	return about(name, " moved to another epic")
}

// stateWords is a state or an epic's status as the board names it. An entry
// written before v1.197 may name Doing.
func stateWords(s string) string {
	switch s {
	case "":
		return "none"
	case "todo":
		return "To Do"
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func personChange(owner bool, from, to string) string {
	role := "assigned to "
	if owner {
		role = "owned by "
	}
	switch {
	case to == "":
		return " no longer " + role + from
	case from == "":
		return " " + role + to
	}
	return " " + role + to + " instead of " + from
}

// dayChange is a date set, changed or cleared, before the words that name it.
func dayChange(is, from, to string) string {
	switch {
	case to == "":
		return " no longer" + is + from
	case from == "":
		return is + to
	}
	return is + to + " instead of " + from
}

// kindWords is one item of a kind, as a sentence names it.
func kindWords(kind string) string {
	switch kind {
	case project.KindApplication, project.KindAutomation, project.KindAsset:
		return "an " + kind
	case project.KindDataset:
		return "a table"
	}
	return "a " + kindNoun(kind)
}

// ofWork is a change to linked work. The item is one the reader opens: no other
// was read.
func (v *view) ofWork(r *row) said {
	it := v.itemOf(r)
	switch r.kind {
	case project.KindSite:
		if r.n == 0 {
			return siteChange(it.Name, r).at(it.Path, project.KindSite)
		}
		return siteChange(it.Name, r).at(fmt.Sprintf("%s/releases/%d", it.Path, r.n), linkRelease)
	case project.KindApplication:
		return applicationChange(it.Name, r).at(it.Path, linkRelease)
	}
	s := versionChange(it.Name, r)
	if r.n == 0 {
		return s.at(it.Path, kindNoun(r.kind))
	}
	return s.at(it.Path, linkVersion)
}

// itemOf is the item r happened to: a linked one, or a page or file of the
// project itself.
func (v *view) itemOf(r *row) project.Item {
	switch {
	case r.subject != change.SubjectOwn:
		return v.names[ref(r.kind, r.item)]
	case r.kind == project.KindResource:
		return project.Item{Name: r.from, Path: "/portal/resources/" + url.PathEscape(r.item)}
	}
	return project.Item{Name: r.from, Path: pagePath(r)}
}

func kindNoun(kind string) string { return strings.ReplaceAll(kind, "_", space) }

// siteChange reads a deployment: its environment is r.to, and r.from the former
// name, the address or the message it carries.
func siteChange(name string, r *row) said {
	env := space + r.to
	release := fmt.Sprintf(", release %d", r.n)
	switch r.subject {
	case "publish":
		return about(name, " published to"+env+release)
	case "branch":
		return about(name, " published to"+env+" from a branch"+release)
	case "promote":
		return about(name, " promoted to"+env+release)
	case "rollback":
		return about(name, fmt.Sprintf("%s rolled back from release %d to release %d", env, r.m, r.n))
	case "application":
		return about(name, env+" moved with its application"+release)
	case "rename":
		return about(name, " environment "+r.from+" renamed"+env)
	case "redirect":
		return about(name, env+" redirected to "+r.from)
	case "offline":
		return about(name, env+" taken offline")
	case "online":
		return about(name, env+" back online")
	}
	return about(name, env+" changed"+release)
}

func applicationChange(name string, r *row) said {
	switch {
	case r.action == change.Promoted:
		return about(name, fmt.Sprintf(" promoted to %s, release %d", r.to, r.n))
	case r.action == change.RolledBack && r.to != "":
		return about(name, fmt.Sprintf(" %s rolled back from release %d to release %d", r.to, r.m, r.n))
	case r.action == change.RolledBack:
		return about(name, fmt.Sprintf(" rolled back to release %d, release %d", r.m, r.n))
	case r.action == change.Imported:
		return about(name, fmt.Sprintf(" imported, release %d", r.n))
	}
	return about(name, fmt.Sprintf(" released, release %d", r.n))
}

// versionChange is a saved version, or a mark on an asset.
func versionChange(name string, r *row) said {
	switch r.action {
	case change.Restored:
		return about(name, fmt.Sprintf(" restored from version %d, version %d", r.m, r.n))
	case change.Approved:
		return about(name, fmt.Sprintf(" approved, version %d", r.n))
	case change.Marked:
		if r.to == "" {
			return about(name, " no longer marked "+r.from)
		}
		return about(name, " marked "+r.to)
	case change.Verified:
		if r.to == "" {
			return about(name, " no longer verified")
		}
		return about(name, " verified")
	case change.Published:
		return about(name, " published, version "+r.to)
	case change.Unpublished:
		return about(name, " no longer publishes version "+r.from)
	}
	return about(name, fmt.Sprintf(" saved, version %d", r.n))
}

// ofRuns is one automation's runs of one day, named by what started them.
func (v *view) ofRuns(r *row, e *Entry) said {
	it := v.names[ref(r.kind, r.item)]
	day := RunDay{Automation: r.item, Day: r.from, Runs: r.n, Failed: r.m, To: r.at.Add(time.Microsecond)}
	day.From, _ = time.ParseInLocation(time.DateOnly, r.from, v.zone)
	_, _ = fmt.Sscan(r.to, &day.Succeeded)
	e.Runs, e.Who = &day, triggerWords(r.subject)
	runs := fmt.Sprintf(": %d runs", day.Runs)
	if day.Runs == 1 {
		runs = ": 1 run"
	}
	switch {
	case day.Failed > 0:
		runs += fmt.Sprintf(", %d failed", day.Failed)
	case day.Succeeded == day.Runs && day.Runs == 1:
		runs += ", succeeded"
	case day.Succeeded == day.Runs:
		runs += ", all succeeded"
	}
	return about(it.Name, runs).at(it.Path, project.KindAutomation)
}

// triggerWords is what started a day's runs, and nobody's name.
func triggerWords(kinds string) string {
	words := []string{}
	for k := range strings.SplitSeq(kinds, ",") {
		switch k {
		case "schedule":
			words = append(words, "Schedule")
		case "event":
			words = append(words, "Event")
		case "portal":
			words = append(words, "Run in the portal")
		case "tool":
			words = append(words, "Run by an agent")
		case "watch":
			words = append(words, "Watch")
		case "project":
			words = append(words, "Project event")
		}
	}
	return strings.Join(words, ", ")
}
