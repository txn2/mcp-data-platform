package timeline

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/project/timeline/change"
	"github.com/txn2/mcp-data-platform/internal/project/timeline/discussed"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/project/worksql"
)

// Part is one piece of a line's sentence, which follows the name of who did it:
// words, the thing it happened to, a person, or a day, which the page writes as
// the reader's language does (#3322).
type Part struct {
	Text string `json:"text,omitempty" example:"released "`
	// Name is the thing, Path where it opens and Detail what of it, such as
	// release 14.
	Name   string `json:"name,omitempty" example:"acme-preview"`
	Path   string `json:"path,omitempty" example:"/portal/sites/acme-preview/releases/14"`
	Detail string `json:"detail,omitempty" example:"release 14"`
	Person string `json:"person,omitempty" example:"sam@example.com"`
	Day    string `json:"day,omitempty" example:"2026-12-18"`
}

func text(format string, args ...any) Part { return Part{Text: fmt.Sprintf(format, args...)} }

// thing is what a change happened to, or other words where it is gone or not
// the reader's to know.
func thing(name, path, otherwise string) Part {
	if name == "" {
		return Part{Text: otherwise}
	}
	return Part{Name: name, Path: path}
}

// Words several sentences share.
const (
	// gone follows the kind of a thing whose name went with it.
	gone    = "that no longer exists"
	oneGone = "an item " + gone
	sentTo  = " to %s"
	removed = "removed "
	theEpic = "the epic "
)

// theProject is the project a line is of, in a sentence.
const theProject = "the project"

// sentence is what r says after the name of who did it.
func (v *view) sentence(r *row) []Part {
	switch {
	case r.action == change.Commented:
		return sentenceOfComment(r)
	case r.kind != KindProject:
		return v.sentenceOfItem(r)
	case r.subject == projectevent.SubjectWorkItem || r.subject == projectevent.SubjectEpic:
		return sentenceOfWork(r)
	case r.subject == projectevent.SubjectPage:
		return sentenceOfPage(r)
	case changesWorkAttribute(r):
		return []Part{text("edited the attribute "), thing(r.note, "", gone), text(" of "), itemOf(r)}
	case r.subject == projectevent.SubjectLogEntry:
		return sentenceOfEntry(r)
	case r.subject == projectevent.SubjectDate:
		return sentenceOfDate(r)
	}
	switch r.action {
	case projectevent.MemberAdded, projectevent.RoleChanged, projectevent.MemberGone:
		return sentenceOfTeam(r)
	case projectevent.Linked, projectevent.Unlinked, projectevent.Moved, projectevent.Related, projectevent.Unrelated:
		return v.sentenceOfPlace(r)
	}
	return sentenceOfRecord(r)
}

// itemOf is the epic or work item whose attribute or entry r is of.
func itemOf(r *row) Part {
	return thing(strings.TrimSpace(r.ref+space+r.from), workPath(r), oneGone)
}

// sentenceOfPage is a page of the project that was moved, deleted or brought
// back. One that is deleted opens nowhere.
func sentenceOfPage(r *row) []Part {
	switch r.action {
	case projectevent.PageDeleted:
		return []Part{text("deleted the page "), thing(r.note, "", gone)}
	case projectevent.PageRestored:
		return []Part{text("restored the page "), thing(r.note, pagePath(r), gone)}
	}
	return []Part{text("moved the page "), thing(r.note, pagePath(r), gone), text(" to another place in Knowledge")}
}

func sentenceOfTeam(r *row) []Part {
	who := Part{Person: r.item}
	if r.subject == projectevent.SubjectPersona {
		who = text("everyone in %s", r.item)
	}
	switch r.action {
	case projectevent.MemberAdded:
		return []Part{text("added "), who, text(" to the team as %s", roleWords(r.to))}
	case projectevent.RoleChanged:
		return []Part{text("changed the role of "), who, text(" to %s", roleWords(r.to))}
	}
	return []Part{text(removed), who, text(" from the team")}
}

// sentenceOfPlace is a change that names another project or an item, by name to
// a reader who opens it.
func (v *view) sentenceOfPlace(r *row) []Part {
	other := thing(v.Opens[r.item], projectPath(r.item, ""), "another project")
	switch r.action {
	case projectevent.Moved:
		if r.item == "" {
			return []Part{text("removed the parent project")}
		}
		return []Part{text("changed the parent project to "), other}
	case projectevent.Related:
		return []Part{text("added the related project "), other}
	case projectevent.Unrelated:
		return []Part{text("removed the related project "), other}
	}
	it := v.names[ref(r.subject, r.item)]
	item := thing(it.Name, it.Path, kindWords(r.subject))
	if r.action == projectevent.Linked {
		return []Part{text("added "), item, text(" to the project")}
	}
	return []Part{text(removed), item, text(" from the project")}
}

func sentenceOfRecord(r *row) []Part {
	details := projectPath(r.project, "/details")
	switch r.action {
	case projectevent.Created:
		return []Part{text("created "), {Name: theProject, Path: projectPath(r.project, "")}}
	case projectevent.Renamed:
		return []Part{text("renamed the project from “%s” to ", r.from), {Name: r.to, Path: details}}
	case projectevent.Described:
		return []Part{text("edited the "), {Name: "description", Path: details}}
	case projectevent.Archived:
		return []Part{text("archived "), {Name: theProject, Path: details}}
	case projectevent.Reopened:
		return []Part{text("restored "), {Name: theProject, Path: details}}
	case projectevent.KeyChanged:
		return []Part{text("changed the work item prefix from %s to ", r.from), {Name: r.to, Path: details}}
	case projectevent.GroupAdded, projectevent.GroupRemoved:
		return sentenceOfGroup(r, details)
	case projectevent.LogClosed:
		return []Part{text("closed "), thing(r.note, details, aLog), text(" up to "), {Day: r.to}}
	case projectevent.LogOpened:
		return []Part{text("opened all days of "), thing(r.note, details, aLog)}
	}
	if did := didToLog(r.action); did != "" {
		return []Part{text("%s ", did), thing(r.note, details, aLog)}
	}
	return []Part{text("edited the attribute "), thing(r.note, details, gone)}
}

// sentenceOfGroup is an attribute group added or removed, on the project or on
// its epics or work items.
func sentenceOfGroup(r *row, details string) []Part {
	verb := "added"
	if r.action == projectevent.GroupRemoved {
		verb = "removed"
	}
	out := []Part{text("%s the attribute group ", verb), thing(r.note, details, gone)}
	if r.to != "" {
		out = append(out, text("%s%s", onOff(r), theirKind(r.to)))
	}
	return out
}

// sentenceOfWork is a change to an epic or a work item. The two differ in what
// they are called, and a person on an epic is its owner.
func sentenceOfWork(r *row) []Part {
	name, epic := strings.TrimSpace(r.ref+space+r.note), r.subject == projectevent.SubjectEpic
	if epic {
		name = r.note
	}
	otherwise, the := oneGone, ""
	switch {
	case r.note == "" && epic:
		otherwise = "an epic " + gone
	case r.note == "":
		name = ""
	case epic:
		the = theEpic
	}
	it := thing(name, projectPath(r.project, "/work/"+r.item), otherwise)
	switch r.action {
	case projectevent.WorkCreated, projectevent.EpicCreated:
		return []Part{text("created %s", the), it}
	case projectevent.WorkState, projectevent.EpicStatus:
		return sentenceOfState(r, the, it)
	case projectevent.WorkAssigned, projectevent.EpicOwner:
		return sentenceOfPerson(r, it)
	case projectevent.WorkDue, projectevent.EpicDue:
		return sentenceOfDays("due date", the, it, oneDay(r.from), oneDay(r.to))
	case projectevent.WorkStart, projectevent.EpicStart:
		return sentenceOfDays("start date", the, it, oneDay(r.from), oneDay(r.to))
	case projectevent.WorkDates, projectevent.EpicDates:
		return sentenceOfDays("dates", the, it, bothDays(r.from), bothDays(r.to))
	case projectevent.WorkRenamed, projectevent.EpicRenamed:
		return []Part{text("renamed %s", the), it}
	case projectevent.WorkDescribed, projectevent.EpicDescribed:
		return []Part{text("edited the description of %s", the), it}
	}
	return sentenceOfFiling(r, it)
}

// sentenceOfFiling is a work item put in the archive, taken out of it, or put
// under another epic.
func sentenceOfFiling(r *row, it Part) []Part {
	switch {
	case r.action == projectevent.WorkArchived:
		return []Part{text("archived "), it}
	case r.action == projectevent.WorkRestored:
		return []Part{text("restored "), it}
	case r.to == "":
		return []Part{text(removed), it, text(" from the epic "), thing(r.from, "", gone)}
	}
	return []Part{text("moved "), it, text(" to the epic "), {Name: r.to}}
}

// sentenceOfPerson is who does a work item, or owns an epic.
func sentenceOfPerson(r *row, it Part) []Part {
	owner := r.action == projectevent.EpicOwner
	switch {
	case owner && r.to == "":
		return []Part{text(removed), {Person: r.from}, text(" as the owner of "), it}
	case owner:
		return []Part{text("set "), {Person: r.to}, text(" as the owner of "), it}
	case r.to == "":
		return []Part{text(removed), {Person: r.from}, text(" as the assignee of "), it}
	}
	return []Part{text("assigned "), it, text(" to "), {Person: r.to}}
}

// A closed work item or epic has ended, and a blocked item waits on something.
const (
	stateClosed  = "closed"
	stateBlocked = "blocked"
)

// outcomes is how a closed work item ended, as a sentence says it.
var outcomes = map[string]string{worksql.Done: " as done", worksql.Dropped: " as dropped"}

func sentenceOfState(r *row, the string, it Part) []Part {
	if r.to == stateClosed {
		return []Part{text("closed %s", the), it, {Text: outcomes[r.outcome]}}
	}
	if r.from == "" {
		return []Part{text("moved %s", the), it, text(sentTo, stateWords(r.to))}
	}
	return []Part{text("moved %s", the), it, text(" from %s to %s", stateWords(r.from), stateWords(r.to))}
}

// sentenceOfDays is a date set, changed or cleared, or both dates of an item in
// one change: which is what they are called.
func sentenceOfDays(which, the string, it Part, from, to []Part) []Part {
	switch {
	case len(to) == 0:
		return slices.Concat([]Part{text("removed the %s ", which)}, from, []Part{text(" from %s", the), it})
	case len(from) == 0:
		return slices.Concat([]Part{text("set the %s of %s", which, the), it, text(" to ")}, to)
	}
	return slices.Concat([]Part{text("changed the %s of %s", which, the), it, text(" from ")}, from, []Part{text(" to ")}, to)
}

func oneDay(day string) []Part {
	if day == "" {
		return nil
	}
	return []Part{{Day: day}}
}

// bothDays is the dates a change of both holds: a start, a due date or the two.
func bothDays(dates string) []Part {
	start, due := projectevent.SplitDates(dates)
	switch {
	case start != "" && due != "":
		return []Part{text("start "), {Day: start}, text(", due "), {Day: due}}
	case start != "":
		return []Part{text("start "), {Day: start}}
	case due != "":
		return []Part{text("due "), {Day: due}}
	}
	return nil
}

// sentenceOfDate is a date of the project added, changed, deleted or put back,
// with the days it had before where they are others now.
func sentenceOfDate(r *row) []Part {
	it := thing(r.note, projectPath(r.project, "/details"), "a date "+gone)
	switch {
	case r.action == projectevent.DateAdded:
		return slices.Concat([]Part{text("added the date "), it, text(", ")}, theDays(r.to))
	case r.action == projectevent.DateRemoved:
		return slices.Concat([]Part{text("deleted the date "), it, text(", ")}, theDays(r.to))
	case r.action == projectevent.DateRestored:
		return slices.Concat([]Part{text("restored the date "), it, text(", ")}, theDays(r.to))
	case r.from == r.to:
		return []Part{text("edited the date "), it}
	}
	return slices.Concat([]Part{text("moved the date "), it, text(" from ")}, theDays(r.from), []Part{text(" to ")}, theDays(r.to))
}

// theDays is a day, or the first and the last of several.
func theDays(days string) []Part {
	first, last := projectevent.SplitDates(days)
	if last == "" {
		return oneDay(first)
	}
	return []Part{{Day: first}, text("–"), {Day: last}}
}

// sentenceOfItem is a change to linked work, or to a page or file of the
// project.
func (v *view) sentenceOfItem(r *row) []Part {
	found := v.itemOf(r)
	it := Part{Name: found.Name, Path: found.Path}
	switch r.kind {
	case project.KindSite:
		return sentenceOfSite(r, it)
	case project.KindApplication:
		return sentenceOfApplication(r, it)
	}
	return sentenceOfVersion(r, it)
}

func sentenceOfSite(r *row, it Part) []Part {
	if r.n > 0 {
		it.Path = fmt.Sprintf("%s/releases/%d", it.Path, r.n)
	}
	released := it
	released.Detail = fmt.Sprintf("release %d", r.n)
	switch r.subject {
	case "publish", "promote":
		return []Part{text("released "), released, text(sentTo, r.to)}
	case "branch":
		return []Part{text("released "), released, text(" to %s from a branch", r.to)}
	case "application":
		return []Part{text("released "), released, text(" to %s with its application", r.to)}
	case "rollback":
		return []Part{text("rolled "), it, text(" on %s back to release %d", r.to, r.n)}
	case "rename":
		return []Part{text("renamed the environment %s of ", r.from), it, text(sentTo, r.to)}
	case "redirect":
		return []Part{text("redirected %s of ", r.to), it, text(sentTo, r.from)}
	case "offline":
		return []Part{text("took "), it, text(" offline on %s", r.to)}
	case "online":
		return []Part{text("brought "), it, text(" back online on %s", r.to)}
	}
	return []Part{text("changed %s of ", r.to), released}
}

func sentenceOfApplication(r *row, it Part) []Part {
	switch {
	case r.action == change.Promoted:
		return []Part{text("released version %d of ", r.n), it, text(sentTo, r.to)}
	case r.action == change.RolledBack && r.to != "":
		return []Part{text("rolled "), it, text(" on %s back to version %d", r.to, r.n)}
	case r.action == change.RolledBack:
		return []Part{text("rolled "), it, text(" back to version %d", r.m)}
	case r.action == change.Imported:
		return []Part{text("imported "), it, text(" from a file")}
	}
	return []Part{text("released version %d of ", r.n), it}
}

// sentenceOfVersion is a saved version, or a mark on an asset.
func sentenceOfVersion(r *row, it Part) []Part {
	switch r.action {
	case change.Restored:
		return []Part{text("restored version %d of ", r.m), it}
	case change.Approved:
		return []Part{text("approved version %d of ", r.n), it}
	case change.Marked, change.Verified, change.Published, change.Unpublished:
		return sentenceOfMark(r, it)
	}
	switch {
	case r.several():
		return sentenceOfVersions(r, it)
	case r.kind == project.KindResource && r.n == 1:
		return []Part{text("uploaded "), it}
	case r.n == 1:
		return []Part{text("created "), it}
	case r.kind == project.KindKnowledgePage:
		return []Part{text("edited "), it}
	case r.kind == project.KindResource:
		return []Part{text("uploaded version %d of ", r.n), it}
	}
	return []Part{text("saved version %d of ", r.n), it}
}

func sentenceOfMark(r *row, it Part) []Part {
	switch {
	case r.action == change.Published:
		return []Part{text("published version %s of ", r.to), it}
	case r.action == change.Unpublished:
		return []Part{text("unpublished version %s of ", r.from), it}
	case r.action == change.Marked && r.to == "":
		return []Part{text("removed the status “%s” from ", r.from), it}
	case r.action == change.Marked:
		return []Part{text("marked "), it, text(" as %s", r.to)}
	case r.to == "":
		return []Part{text("removed the verification of "), it}
	}
	return []Part{text("verified "), it}
}

// spoken is a sentence as the search reads it, with the names people are known
// by beside their addresses.
func spoken(parts []Part, names map[string]string) string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		out = append(out, p.Text, p.Name)
		if p.Detail != "" {
			out = append(out, ", ", p.Detail)
		}
		if p.Person != "" {
			out = append(out, names[p.Person], space, p.Person)
		}
		if day, err := time.Parse(time.DateOnly, p.Day); err == nil {
			out = append(out, day.Format("January 2"), space, p.Day)
		}
	}
	return strings.Join(out, "")
}

// Picture is a picture that came with a comment.
type Picture struct {
	ResourceID string `json:"resource_id" example:"res_91b2"`
	Name       string `json:"name" example:"booking.png"`
}

// sentenceOfComment is a comment on an epic or a work item, by its reference, or
// on a page, and the files that came with it.
func sentenceOfComment(r *row) []Part {
	verb, the, on := "commented on ", "", Part{Name: r.from, Path: commentPath(r)}
	if r.n > 0 {
		verb = "replied to a comment on "
	}
	switch r.subject {
	case projectevent.SubjectEpic:
		the = theEpic
	case projectevent.SubjectWorkItem:
		on.Name = r.ref + space + r.from
	}
	out, joined := []Part{text("%s%s", verb, the), on}, " with "
	if r.comment == nil {
		return out
	}
	for _, f := range r.comment.Files {
		if !f.Picture {
			out = append(out, Part{Text: joined}, Part{Name: f.Name, Path: f.Path})
			joined = ", "
		}
	}
	return out
}

// commentPath opens the discussion at the comment. The page of an epic or a
// work item has its discussion on it; a page of Knowledge opens one beside it,
// by the discussion.
func commentPath(r *row) string {
	if r.subject == change.SubjectOwn {
		return pagePath(r) + "#thread-" + r.to
	}
	return workPath(r) + "#comment-" + r.commentID()
}

// commentChange is a comment as an agent is answered it: where it is, and none
// of its words, which stand apart as the comment.
func commentChange(r *row) said {
	verb := "Commented on"
	if r.n > 0 {
		verb = "Replied to a comment on"
	}
	return ending(verb, strings.TrimSpace(r.ref+space+r.from), "").at(commentPath(r), linkComment)
}

// pictures is the pictures among files, which the page draws.
func pictures(files []discussed.File) []Picture {
	var out []Picture
	for _, f := range files {
		if f.Picture {
			out = append(out, Picture{ResourceID: f.ResourceID, Name: f.Name})
		}
	}
	return out
}
