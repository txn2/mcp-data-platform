package timeline

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/project/timeline/change"
	"github.com/txn2/mcp-data-platform/internal/project/timeline/discussed"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
)

// A comment is a line of the timeline and is kept in its discussion alone
// (#3735). The statements that count, draw and offer hold that somebody
// commented and where; what they wrote is read by the id of the comment for the
// lines that are shown, as it is then. The view says whether the reader reads
// discussions: for one who does not, no statement reads a comment, and there is
// no line, count, choice or search result to take out.

// commentID is the comment r is.
func (r *row) commentID() string { return strings.TrimPrefix(r.key, change.CommentKey) }

// commentIDs is the comments among rows.
func commentIDs(rows []row) []string {
	out := []string{}
	for i := range rows {
		if rows[i].action == change.Commented {
			out = append(out, rows[i].commentID())
		}
	}
	return out
}

// comments gives the comments among rows how they begin, and their files.
func (s *Service) comments(ctx context.Context, v *view, rows []row) error {
	ids := commentIDs(rows)
	if len(ids) == 0 {
		return nil
	}
	onPage := map[string]bool{}
	for i := range rows {
		onPage[rows[i].commentID()] = rows[i].subject == change.SubjectOwn
	}
	read := s.discussed()
	texts, err := read.Texts(ctx, ids, func(id string) bool { return onPage[id] })
	if err != nil {
		return fmt.Errorf("read how comments begin: %w", err)
	}
	files, err := read.Files(ctx, v.reader, ids)
	if err != nil {
		return fmt.Errorf("read the files of comments: %w", err)
	}
	for i := range rows {
		if r := &rows[i]; r.action == change.Commented {
			id := r.commentID()
			r.comment = &discussed.Comment{ID: id, By: r.actor, Text: texts[id], Reply: r.n > 0, Files: files[id]}
		}
	}
	return nil
}

func (s *Service) discussed() *discussed.Reader {
	return &discussed.Reader{Each: s.each, Items: s.Projects.Items}
}

// holding gives the comments among rows which of words they hold, for a search.
func (s *Service) holding(ctx context.Context, rows []row, words []string) error {
	ids := commentIDs(rows)
	if len(ids) == 0 {
		return nil
	}
	held, err := s.discussed().Holding(ctx, ids, words)
	if err != nil {
		return fmt.Errorf("search the comments: %w", err)
	}
	for i := range rows {
		if r := &rows[i]; r.action == change.Commented {
			r.comment = &discussed.Comment{Text: held[r.commentID()]}
		}
	}
	return nil
}

// recorded gives the entries of logbooks among rows what they hold now, as the
// logbook shows it to the reader (#3735): a field for Leads only is there for
// whoever leads the entry's own project. One that was deleted holds nothing, and
// neither does a line about an item that the entry is no longer on.
func (s *Service) recorded(ctx context.Context, v *view, rows []row) error {
	ids := []string{}
	for i := range rows {
		if r := &rows[i]; r.saysWhatIsHeld() {
			ids = append(ids, r.item)
		}
	}
	if len(ids) == 0 || s.Logs == nil {
		return nil
	}
	reader, err := s.Logs.Read(ctx, v.reader)
	if err != nil {
		return fmt.Errorf("read who reads the entries: %w", err)
	}
	held, err := s.heldBy(ctx, reader, ids)
	if err != nil {
		return fmt.Errorf("read what the entries hold: %w", err)
	}
	for i := range rows {
		if r := &rows[i]; r.saysWhatIsHeld() && r.isOn(held[r.item]) {
			r.entry = held[r.item]
		}
	}
	return nil
}

// entriesAtOnce is how many entries one statement reads. A page has fewer, and
// a search over all it reads has four of them at the same time.
const entriesAtOnce = maxSearched / 4

// heldBy is the entries of ids that reader reads, by id.
func (s *Service) heldBy(ctx context.Context, reader *worklog.Reader, ids []string) (map[string]*worklog.Entry, error) {
	parts := slices.Collect(slices.Chunk(ids, entriesAtOnce))
	read := make([][]worklog.Entry, len(parts))
	g, gctx := errgroup.WithContext(ctx)
	for n, part := range parts {
		g.Go(func() (err error) {
			kept := reader.Keep(worklog.Filter{})
			kept.Keep("e.id = ANY(" + kept.Arg(pq.Array(part)) + ")")
			read[n], err = s.Logs.Entries(gctx, reader, kept, "")
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("read entries at the same time: %w", err)
	}
	held := make(map[string]*worklog.Entry, len(ids))
	for _, list := range read {
		for i := range list {
			held[list[i].ID] = &list[i]
		}
	}
	return held, nil
}

// saysWhatIsHeld reports whether r is an entry recorded or changed, whose line
// says what it holds.
func (r *row) saysWhatIsHeld() bool {
	return r.action == projectevent.LogEntryAdded || r.action == projectevent.LogEntryChanged
}

// isOn reports whether e is still on what r says it was recorded on.
func (r *row) isOn(e *worklog.Entry) bool {
	switch {
	case e == nil || e.On.Project.ID != r.project:
		return false
	case r.n > 0:
		return e.On.Reference == r.ref
	}
	return e.On.Kind == attribute.KindProject
}

// sentenceOfEntry is an entry recorded, changed or deleted: "recorded Sign-off
// on WEB-12 Booking form: Approved Yes".
func sentenceOfEntry(r *row) []Part {
	on := Part{Name: theProject, Path: projectPath(r.project, "")}
	if r.n > 0 {
		on = itemOf(r)
	}
	return append([]Part{text("%s%s on ", entryVerb(r), cmp.Or(r.note, aLog)), on}, valuesOf(r.entry)...)
}

// valuesOf says what an entry holds, each value after the name of its field. A
// field that is called what its logbook is called is not named again (#3736).
func valuesOf(e *worklog.Entry) []Part {
	if e == nil {
		return nil
	}
	out, before := []Part{}, ": "
	for _, v := range e.Values {
		if !strings.EqualFold(v.Label, e.LogLabel) {
			before += v.Label + space
		}
		switch v.Type {
		case attribute.TypePerson:
			out = append(out, Part{Text: before}, Part{Person: fmt.Sprint(v.Value)})
		case attribute.TypeDate:
			out = append(out, Part{Text: before}, Part{Day: v.Text})
		default:
			out = append(out, text("%s%s", before, discussed.OneLine(v.Text)))
		}
		before = ", "
	}
	return out
}

// plain is a sentence as an agent reads it: a person by address and a day by
// date.
func plain(parts []Part) string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		out = append(out, p.Text+p.Name+p.Person+p.Day)
	}
	return strings.Join(out, "")
}

// An automation saves a report every hour, and somebody's assistant one page
// eight times in an afternoon. On the Timeline page the versions of one thing
// that one automation, or one person's assistant, saved in one day are one line,
// which stands where the newest of them does and opens to all of them (#3735).
// What a person saves themselves is a line each. The lines are made in the
// statement, before it is cut into pages, so a page is full, a line is on one
// page only, and every count counts lines.

// anAutomation is what one the reader cannot open is called.
const anAutomation = "An automation"

// Version is one of the versions a line stands for.
type Version struct {
	At   time.Time `json:"at"`
	Name string    `json:"name" example:"Version 212"`
	// Path is where that version opens, for the kinds of thing that show an
	// earlier one.
	Path string `json:"path,omitempty" example:"/portal/assets/ast_1?version=212"`
}

// By is the automation that did something, by its own name.
type By struct {
	Name string `json:"name" example:"Hourly stock report"`
	// Path is where it opens, for a reader who may open it.
	Path string `json:"path,omitempty" example:"/portal/automations/scr_1"`
}

// automations gives the versions among rows that an automation saved its name,
// and the way to it for a reader who may open it.
func (s *Service) automations(ctx context.Context, v *view, rows []row) error {
	ids := []string{}
	for i := range rows {
		if r := &rows[i]; r.byAutomation() && !strings.HasPrefix(r.ref, change.Unnamed) && !slices.Contains(ids, r.ref) {
			ids = append(ids, r.ref)
		}
	}
	opens := map[string]project.Item{}
	if len(ids) > 0 && s.Projects.Items != nil {
		var err error
		if opens, err = s.Projects.Items.Resolve(ctx, v.reader, project.KindAutomation, ids); err != nil {
			return fmt.Errorf("read the automations that saved something: %w", err)
		}
	}
	for i := range rows {
		if r := &rows[i]; r.byAutomation() {
			it := opens[r.ref]
			r.by = &By{Name: cmp.Or(it.Name, anAutomation), Path: it.Path}
		}
	}
	return nil
}

// byAutomation reports whether r is a version an automation saved.
func (r *row) byAutomation() bool {
	return (r.kind == project.KindAsset || r.kind == project.KindResource) && r.ref != ""
}

// several reports whether r stands for more than one version.
func (r *row) several() bool { return r.action == change.Saved && r.m > 1 }

// sentenceOfVersions is what r, which stands for several versions, says.
func sentenceOfVersions(r *row, it Part) []Part {
	if r.to != change.WithFirst {
		return []Part{text("saved %d versions of ", r.m), it}
	}
	verb, more := "created ", fmt.Sprintf(" and saved %d more versions", r.m-1)
	if r.kind == project.KindResource {
		verb = "uploaded "
	}
	if r.m == 2 {
		more = " and saved 1 more version"
	}
	return []Part{{Text: verb}, it, {Text: more}}
}

// saves is what the versions r stands for are listed as.
func (v *view) saves(r *row) ([]Version, error) {
	if len(r.versions) == 0 {
		return nil, nil
	}
	var held []struct {
		N  int       `json:"n"`
		At time.Time `json:"at"`
	}
	if err := json.Unmarshal(r.versions, &held); err != nil {
		return nil, fmt.Errorf("read the versions of a line: %w", err)
	}
	out, path := make([]Version, 0, len(held)), v.itemOf(r).Path
	for _, h := range held {
		out = append(out, Version{At: h.At.UTC(), Name: fmt.Sprintf("Version %d", h.N), Path: versionPath(r.kind, path, h.N)})
	}
	return out, nil
}

// versionPath is where version n of what is at path opens, "" for a kind whose
// page shows what it says now and no earlier version.
func versionPath(kind, path string, n int) string {
	switch {
	case path == "":
		return ""
	case kind == project.KindAsset || kind == project.KindResource:
		return fmt.Sprintf("%s?version=%d", path, n)
	case kind == project.KindAutomation:
		return fmt.Sprintf("%s/versions?version=%d", path, n)
	}
	return ""
}
