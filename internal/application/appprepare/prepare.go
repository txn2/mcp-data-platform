package appprepare

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appschema"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptbehavior"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlib"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrec"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsave"
	"github.com/txn2/mcp-data-platform/internal/platform/scripttest"
	"github.com/txn2/mcp-data-platform/internal/schemaref"
	"github.com/txn2/mcp-data-platform/pkg/script"
	postgreskit "github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

// Scripts reads an application's scripts and saves their new versions.
type Scripts interface {
	GetByID(ctx context.Context, id string) (*script.Script, error)
	UpdateWithVersion(ctx context.Context, sc *script.Script, author script.Author) error
}

// Libraries reads a library's version and its record by name.
type Libraries interface {
	LibrarySource(ctx context.Context, name string, version int) (string, error)
	LibraryNamed(ctx context.Context, name string) (*script.Script, error)
}

// Migrations reads and replaces the application's migrations.
type Migrations interface {
	List(ctx context.Context, connection, schema string) ([]postgreskit.Migration, error)
	Put(ctx context.Context, m postgreskit.Migration) (bool, error)
}

// Pending reads which of the application's migrations its schema has not
// applied.
type Pending interface {
	StateIn(ctx context.Context, at appschema.Target) (*appschema.State, error)
}

// Gate is the save gate a script's new source crosses.
type Gate interface {
	Check(ctx context.Context, req scriptsave.Request) scriptsave.Result
}

// Preparer prepares applications.
type Preparer struct {
	Scripts    Scripts
	Libraries  Libraries
	Migrations Migrations
	Schema     Pending
	Gate       Gate
	// Recordings is where a script's recorded runs are kept: the ones its
	// tests and the save gate replay are stored again with the same
	// statements rewritten once its new version is saved, so the next save
	// still replays them (#2709). Nil rewrites none.
	Recordings scriptrec.Store
	// StillHeld is application.MoveLock's: it is asked before each migration
	// is replaced (#3584). Nil on a deployment that holds no application.
	StillHeld func(ctx context.Context) error
}

// The kinds of file a plan lists.
const (
	KindScript    = "script"
	KindLibrary   = "library"
	KindMigration = "migration"
)

// Counts is how many of an application's files name its schema or roles.
type Counts struct {
	Scripts    int `json:"scripts"`
	Libraries  int `json:"libraries"`
	Migrations int `json:"migrations"`
}

// Total is every file counted.
func (c Counts) Total() int { return c.Scripts + c.Libraries + c.Migrations }

// File is one file prepare changes: what it names, the text before and after,
// and for a script or library what the save gate made of the new text.
type File struct {
	Kind string `json:"kind" example:"script"`
	// ID is a script's or library's id, a migration's version.
	ID   string `json:"id" example:"5b0c..."`
	Name string `json:"name" example:"orders-api"`
	// Version is the version changed: a script's current version, a
	// migration's own.
	Version int `json:"version" example:"4"`
	// Names is how many names of the schema or its roles it holds, 0 for a
	// script that only loads a library's new version.
	Names int `json:"names" example:"3"`
	// Before and After are the text. A migration's holds its way back too,
	// under a line that starts with "-- Down".
	Before string `json:"before"`
	After  string `json:"after"`
	// Replayed is the recorded runs the save gate replayed against the new
	// text, and Differences what any of them answered differently.
	Replayed    []string                    `json:"replayed"`
	Differences []scriptbehavior.Difference `json:"differences"`
	// Refusal is why the save gate refuses the new text, empty when it does
	// not.
	Refusal string `json:"refusal,omitempty"`
	// Saved is the version saved, 0 until it is.
	Saved int `json:"saved,omitempty"`

	// up and down are what a migration is saved as.
	up, down string
	// tested is a script's new text with the libraries there are now: a
	// version that the save makes first cannot be loaded before. loads is what
	// the script loads now.
	tested string
	loads  []scriptlib.Ref
}

// Plan is what prepare does to one application.
type Plan struct {
	Application string `json:"application" example:"shop"`
	Schema      string `json:"schema" example:"orders"`
	Files       []File `json:"files"`
	// Values is each qualified name inside a quoted SQL value: data, such as
	// an outbox row's source table, that prepare leaves as written. Each
	// environment needs its own text there (current_schema() || '.invoices'),
	// so a person changes it; it does not block an environment.
	Values []Value `json:"values"`
	Counts Counts  `json:"counts"`
	// Ready is true when nothing names the schema or its roles, so an
	// environment can be added.
	Ready bool `json:"ready"`
	// Version goes with the save, in the If-Match header: a file that changed
	// since the plan was read refuses it, so what is saved is what was reviewed
	// (#3371).
	Version string `json:"version" example:"9d1f0c3a7be24651"`
	// Saved is true when the plan's changes were saved.
	Saved bool `json:"saved"`
}

// Value is one qualified name inside a quoted SQL value of a file.
type Value struct {
	Kind string `json:"kind" example:"script"`
	Name string `json:"name" example:"orders-api"`
	Line int    `json:"line" example:"86"`
	Text string `json:"text" example:"orders.invoices"`
}

// addValues records the quoted values of one file.
func (plan *Plan) addValues(kind, name string, vals []schemaref.Value) {
	for _, v := range vals {
		plan.Values = append(plan.Values, Value{Kind: kind, Name: name, Line: v.Line, Text: v.Text})
	}
}

// ErrNotReady refuses saving a plan the save gate refuses a file of.
var ErrNotReady = errors.New("prepare saves nothing while the save gate refuses a file; see each file's refusal and differences")

// schemas is every schema the application runs in.
func schemas(a *application.Application) []string {
	out := []string{a.Schema}
	for _, e := range a.Environments {
		if e.Schema != "" && !slices.Contains(out, e.Schema) {
			out = append(out, e.Schema)
		}
	}
	return out
}

// Named counts the files of a that name its schema or its roles: its
// scripts, the libraries they load and its pending migrations. An
// application holding no schema names none.
func (p *Preparer) Named(ctx context.Context, a *application.Application) (Counts, error) {
	plan, err := p.read(ctx, a)
	if err != nil {
		return Counts{}, err
	}
	return plan.Counts, nil
}

// Plan is what prepare would change in a, each changed script and library
// put through the save gate without saving.
func (p *Preparer) Plan(ctx context.Context, a *application.Application, caller scriptsave.Caller) (*Plan, error) {
	plan, err := p.read(ctx, a)
	if err != nil {
		return nil, err
	}
	for i := range plan.Files {
		f := &plan.Files[i]
		application.Enter(ctx, application.StepTesting, i, len(plan.Files))
		if f.Kind == KindMigration {
			continue
		}
		sc, err := p.script(ctx, f.ID)
		if err != nil {
			return nil, err
		}
		text := f.After
		if f.Kind == KindScript {
			text = f.tested
		}
		p.check(ctx, f, sc, proposal{text: text, caller: caller, names: schemas(a)})
		if f.Kind == KindLibrary && f.Version != sc.Version {
			f.Refusal = fmt.Sprintf("the application loads version %d of the library %s, and version %d is the newest; "+
				"load the newest version first, since a new version made from version %d would leave out what changed after it",
				f.Version, f.Name, sc.Version, f.Version)
		}
	}
	return plan, nil
}

// rewrite is the text change prepare makes, applied to one string.
func rewrite(names []string) func(string) string {
	return func(s string) string {
		out, _ := schemaref.Unqualified(s, names)
		return out
	}
}

// proposal is a new text of a file, who saves it, and the names prepare removes
// from its SQL.
type proposal struct {
	text   string
	caller scriptsave.Caller
	names  []string
}

// check puts the text of n, f's new one, through the save gate against sc, recording what
// it made of it. The recorded runs it replays see their statements rewritten
// as the source was.
func (p *Preparer) check(ctx context.Context, f *File, sc *script.Script, n proposal) scriptsave.Result {
	res := p.Gate.Check(ctx, scriptsave.Request{
		Existing: sc, Name: sc.Name, Source: n.text, Params: sc.Params, Caller: n.caller, RecordingText: rewrite(n.names),
		ChangeSummary: "prepared for environments of their own: the schema qualifier removed from its SQL (#2709)",
	})
	f.Replayed, f.Differences, f.Refusal = res.Replayed, res.Differences, res.Refusal
	return res
}

// read finds every file of a that names its schema or roles, with the text
// prepare proposes for it.
func (p *Preparer) read(ctx context.Context, a *application.Application) (*Plan, error) {
	plan := &Plan{Application: a.Name, Schema: a.Schema, Files: []File{}, Values: []Value{}}
	if a.Schema == "" {
		plan.Ready = true
		return plan, nil
	}
	names := schemas(a)
	libs := map[scriptlib.Ref]bool{}
	parts := []*loading{}
	for _, part := range a.Parts {
		if part.Kind != application.KindScript {
			continue
		}
		sc, err := p.script(ctx, part.ID)
		if err != nil {
			return nil, err
		}
		after, n, loads := schemaref.Script(sc.Source, names)
		plan.addValues(KindScript, sc.Name, schemaref.Values(sc.Source, names))
		for _, ref := range loads {
			libs[ref] = true
		}
		parts = append(parts, &loading{sc: sc, after: after, names: n, loads: loads})
	}
	found, err := p.readLibraries(ctx, plan, libs, names)
	if err != nil {
		return nil, err
	}
	plan.addScripts(parts, found)
	plan.Files = append(plan.Files, found.files...)
	if err := p.readMigrations(ctx, a, plan); err != nil {
		return nil, err
	}
	plan.Ready = plan.Counts.Total() == 0
	plan.Version = versionOf(plan.Files)
	return plan, nil
}

// script reads a script or a library, refusing one that is not there.
func (p *Preparer) script(ctx context.Context, id string) (*script.Script, error) {
	sc, err := p.Scripts.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("reading script %s: %w", id, err)
	}
	if sc == nil {
		return nil, &application.RefusedError{Msg: fmt.Sprintf("the script %s was deleted; remove it from the application first", id)}
	}
	return sc, nil
}

// versionOf is the version of a plan: which files it changes, from what and to
// what.
func versionOf(files []File) string {
	texts := make([][]any, 0, len(files))
	for _, f := range files {
		texts = append(texts, []any{f.Kind, f.ID, f.Version, f.Before, f.After})
	}
	return application.VersionOf(texts)
}

// Save saves what Plan proposes: each library a new version, each script a
// new version loading the libraries' new versions, each pending migration
// replaced. Nothing is saved while the save gate refuses a script or a
// library; a library saved before a script it is loaded by is refused stays
// a version nothing loads.
func (p *Preparer) Save(ctx context.Context, a *application.Application, caller scriptsave.Caller, author script.Author) (*Plan, error) {
	plan, err := p.Plan(ctx, a, caller)
	if err != nil {
		return nil, err
	}
	for _, f := range plan.Files {
		if f.Refusal != "" {
			return plan, ErrNotReady
		}
	}
	if err := basedon.Check(ctx, plan.Version, "", time.Time{}); err != nil {
		return nil, fmt.Errorf("saving prepare's changes: %w", err)
	}
	// The version was the plan's: each file is compared with the plan as it is saved.
	ctx = basedon.Without(ctx)
	application.Enter(ctx, application.StepSaving, 0, 0)
	sv := &saving{caller: caller, author: author, moved: map[scriptlib.Ref]int{}, names: schemas(a)}
	if err := p.saveKind(ctx, plan, KindLibrary, sv); err != nil {
		return plan, err
	}
	if err := p.saveKind(ctx, plan, KindScript, sv); err != nil {
		return plan, err
	}
	if err := p.saveMigrations(ctx, a, plan, author); err != nil {
		return plan, err
	}
	plan.Saved = true
	return plan, nil
}

// saving is one save of a plan: who saves it, the version saved so far for
// each library version that scripts load, and the schemas the application runs in.
type saving struct {
	caller scriptsave.Caller
	author script.Author
	moved  map[scriptlib.Ref]int
	names  []string
}

// saveKind saves each file of the plan of kind: a library records the
// version a script loading it moves to, and a script's recorded runs are
// rewritten once it is saved.
func (p *Preparer) saveKind(ctx context.Context, plan *Plan, kind string, sv *saving) error {
	for i := range plan.Files {
		f := &plan.Files[i]
		if f.Kind != kind {
			continue
		}
		if err := p.saveScript(ctx, f, sv); err != nil {
			return changedMeanwhile(err, f, plan)
		}
		if kind == KindLibrary {
			sv.moved[scriptlib.Ref{Name: f.Name, Version: f.Version}] = f.Saved
			continue
		}
		if err := p.rewriteRecordings(ctx, f, sv.names); err != nil {
			return err
		}
	}
	return nil
}

// saveScript gives f's script or library a new version holding its prepared
// text, its library loads moved to the versions just saved.
func (p *Preparer) saveScript(ctx context.Context, f *File, sv *saving) error {
	sc, err := p.script(ctx, f.ID)
	if err != nil {
		return err
	}
	if f.Kind == KindScript {
		f.After = schemaref.WithLoads(f.tested, sv.moved, f.loads)
	}
	res := p.check(ctx, f, sc, proposal{text: f.After, caller: sv.caller, names: sv.names})
	if res.Refused() {
		return fmt.Errorf("prepare saves nothing more: the save gate refuses %s %s: %s: %w", f.Kind, f.Name, res.Refusal, ErrNotReady)
	}
	next := *sc
	res.Apply(&next)
	// The check takes minutes. The store compares the version with the plan's
	// while it holds the row, so a version saved meanwhile stays (#3584).
	if err := p.Scripts.UpdateWithVersion(basedon.With(ctx, strconv.Itoa(f.Version)), &next, sv.author); err != nil {
		return fmt.Errorf("saving %s %s: %w", f.Kind, f.Name, err)
	}
	f.Saved = next.Version
	return nil
}

// savedSoFar says what of the plan was saved, empty for nothing.
func (plan *Plan) savedSoFar() string {
	saved := []string{}
	for _, f := range plan.Files {
		if f.Saved > 0 {
			saved = append(saved, fmt.Sprintf("%s %s version %d", f.Kind, f.Name, f.Saved))
		}
	}
	if len(saved) == 0 {
		return ""
	}
	return "Saved before that, and it stays: " + strings.Join(saved, ", ") + "."
}

// changedMeanwhile is err, and for a file that somebody saved since the plan
// was read, who that was and what of the plan was saved before it.
func changedMeanwhile(err error, f *File, plan *Plan) error {
	stale, ok := errors.AsType[*basedon.StaleError](err)
	if !ok {
		return err
	}
	who, stays := "", "No changes were saved."
	if stale.By != "" {
		who = " by " + stale.By
	}
	if saved := plan.savedSoFar(); saved != "" {
		stays = saved
	}
	now, _ := strconv.Atoi(stale.Current)
	return &basedon.NewerError{
		Of: f.Name, Asked: f.Version, Current: now, By: stale.By, At: stale.At,
		Says: fmt.Sprintf("The %s %s was changed%s while prepare worked, so that version stays and prepare stopped. %s Look at the changes again.", f.Kind, f.Name, who, stays),
	}
}

// rewriteRecordings stores again, with the statements rewritten as f's source
// was, each recording its saved version's tests name and its recent runs the
// save gate replays, so a later save replays them against the prepared
// source. A recording nothing in changes is left as it was.
func (p *Preparer) rewriteRecordings(ctx context.Context, f *File, names []string) error {
	if p.Recordings == nil {
		return nil
	}
	ids, err := p.replayed(ctx, f)
	if err != nil {
		return err
	}
	for id := range ids {
		stored, err := p.Recordings.Get(ctx, id)
		if errors.Is(err, scriptrec.ErrNotFound) {
			continue
		}
		if err != nil {
			return fmt.Errorf("reading recording %s: %w", id, err)
		}
		data, err := scriptrec.Renamed(stored.Data, rewrite(names))
		if err != nil || scriptrec.Same(data, stored.Data) {
			continue
		}
		stored.Data = data
		if err := p.Recordings.Save(ctx, *stored); err != nil {
			return fmt.Errorf("storing recording %s: %w", id, err)
		}
	}
	return nil
}

// replayed is the run ids a save of f replays: the ones its tests name and
// its recent runs.
func (p *Preparer) replayed(ctx context.Context, f *File) (map[string]bool, error) {
	ids := map[string]bool{}
	for _, id := range scripttest.RecordingsNamed(f.After) {
		ids[id] = true
	}
	recent, err := p.Recordings.Recent(ctx, f.ID, scriptsave.RecentRuns)
	if err != nil {
		return nil, fmt.Errorf("reading %s's recorded runs: %w", f.Name, err)
	}
	for _, r := range recent {
		ids[r.RunID] = true
	}
	return ids, nil
}
