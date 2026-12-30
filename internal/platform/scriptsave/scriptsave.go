// Package scriptsave is the one gate a managed script's source crosses on
// every save (#1913), for the manage_script tool and the portal editor alike:
// the formatter and the lint (internal/platform/scriptlint), the script's
// tests and the statements they reach (#1939, #1940), and what the new
// version does differently from the saved one (#1942).
//
// A script is saved only with at least one test, every test passing, at least
// scripttest.MinCoverage percent of its statements reached, and its tests
// reading every output their executions produce (#1952). A script saved before these rules
// keeps running as it is; its next version is held to all of them (#1965).
//
// A new version of a saved script replays the script's recent recorded runs
// through both versions and compares what they produced, and compares what
// each reaches. A difference is a change in what the automation does, and the
// save then needs a plain-language summary of it and the agent's confirmation
// that the person the automation runs for agreed. A person approves behavior,
// never code: there is no second approver.
package scriptsave

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptbehavior"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlib"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlint"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrec"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptres"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptshare"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsrc"
	"github.com/txn2/mcp-data-platform/internal/platform/scripttest"
	"github.com/txn2/mcp-data-platform/internal/schemaref"
	"github.com/txn2/mcp-data-platform/internal/testreport"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// RecentRuns is how many of a script's latest recorded runs a save replays.
const RecentRuns = 5

// Gate holds what a save is checked against. The zero value checks the lint
// and the tests, with no recording a test names readable.
type Gate struct {
	// Recordings is where recordings are read from; nil reads none.
	Recordings scriptrec.Store
	// Destinations is the deployment's bucket destinations, which an export
	// a test or a replay reaches resolves against.
	Destinations []script.Destination
	// MaxMemoryBytes is the memory one test or replay may hold.
	MaxMemoryBytes int64
	// Contracts is what an answer a test declares is held to (#1953); nil
	// checks none.
	Contracts scripttest.Contracts
	// Libraries is where the libraries a source loads are read from
	// (#1941); nil refuses a source that loads any.
	Libraries scriptlib.Source
	// Resources reads the managed-resource files a source loads as text,
	// which a save pins (#2113); nil refuses a source that loads any.
	Resources *scriptsrc.Reader
	// CannotServe reports whether a saved script's run cannot call a
	// connection, which the source is warned of for each one it names
	// (#2086); nil warns of none.
	CannotServe func(connection string) bool
	// Handlers is why a saved script's handlers could not serve the new
	// source, "" when they could (#2441): an endpoint's needs handle(req), a
	// form's form_spec(req) and form_submit(req, values). Nil checks nothing.
	Handlers func(ctx context.Context, sc *script.Script, source string) string
	// HandlersSaved is told of every landed save, with who saved it and the
	// base Saved takes: a tool-call handler's version is approved or waits
	// for approval there. It answers which, nil for a script holding none.
	HandlersSaved func(ctx context.Context, sc *script.Script, caller Caller, base int) *HandlerSave
	// Shared reads the sources a save is compared with for functions a
	// library or another script already defines (#2273); nil compares none.
	Shared scriptshare.Sources
	// AppSchemas is the schemas the application holding a saved script runs
	// in (#2709), none for a script no application holds; nil checks none.
	AppSchemas func(ctx context.Context, scriptID string) []string
}

// Caller is who is saving. A run of the version they save presents their
// roles, so the persona and roles they hold now are what a library the source
// writes to is checked against (#2080).
type Caller struct {
	Email   string
	Admin   bool
	Persona string
	Roles   []string
	// Agent is true when an agent saves for the person.
	Agent bool
	// Resources is the saver as the managed-resource rules read them, the
	// same claims a draft run of theirs reads its res: loads under (#3103):
	// their user id, folder grants and acting-for. Nil builds them from the
	// fields above, keyed by the address, for a saver with no session.
	Resources *resource.Claims
}

// Request is one save.
type Request struct {
	// Existing is the script saved into, nil for a new one.
	Existing *script.Script
	// Name labels the script in tracebacks.
	Name   string
	Source string
	// Params is what the version being saved declares, which its tests'
	// testing.set_run values bind against (#3067): the script's own for a
	// save that changes none.
	Params []script.Param
	Caller Caller
	// ChangeSummary is what the new version does differently, in plain
	// language, and Agreed the confirmation that the person the automation
	// runs for agreed to it.
	ChangeSummary string
	Agreed        bool
	// Carried is recordings the save brings that this deployment does not
	// hold yet, by run id: an application import's bundle (#2476). A test
	// naming one replays it.
	Carried map[string][]byte
	// RecordingText rewrites every string of a recording the new source
	// replays, tests and comparison alike, as its source was rewritten: a
	// prepare removing an application's schema qualifier replays its
	// recorded runs with the same statements rewritten (#2709). The saved
	// version replays the recordings as stored. Nil rewrites nothing.
	RecordingText func(string) string
	// AllShared lists every function the source shares, not only the ones
	// this edit adds (#3198).
	AllShared bool
}

// MaxSummary is the most characters of a save's ChangeSummary (#3418).
const MaxSummary = 500

// Result is what the gate made of a save.
type Result struct {
	// Lint is the formatter's and the lint's result; Lint.Source is what a
	// save stores.
	Lint scriptlint.Result `json:"-"`
	// Tests is the tests' report, nil when the save was refused before they
	// ran.
	Tests *scripttest.Report `json:"tests,omitempty"`
	// Differences is what the new version does differently. Replayed is the
	// recorded runs both versions replayed, and NotCompared the ones the
	// saved version itself could not replay.
	Differences []scriptbehavior.Difference `json:"differences"`
	Replayed    []string                    `json:"replayed"`
	NotCompared []string                    `json:"not_compared,omitempty"`
	// Refusal is why the save is refused, empty when it goes through.
	Refusal string `json:"refusal,omitempty"`
	// Others is the refusals that neither the lint nor the tests give, each a
	// sentence of Refusal.
	Others []string `json:"-"`
	// ChangeNeeded is true when the refusal is only that a behavior change
	// needs a summary and the person's agreement.
	ChangeNeeded bool `json:"change_needed,omitempty"`
	// ChangeSummary and ChangeAgreedBy are what the saved version carries,
	// empty when there is nothing.
	ChangeSummary  string `json:"-"`
	ChangeAgreedBy string `json:"-"`
	// ResourcePins is the version of each file the source loads (#2113).
	ResourcePins map[string]script.ResourcePin `json:"-"`
	// SharedCode is each function the save adds that a library or another
	// script already defines (#2273), [] for none; reported, never refused.
	// SharedKept counts the ones it leaves out, which the saved version
	// already had (#3198).
	SharedCode []scriptshare.Match `json:"shared_code"`
	SharedKept int                 `json:"shared_code_count"`
}

// Apply sets the formatted source, the change the save carries and its test
// report on sc, all of which the version the save creates keeps.
func (r Result) Apply(sc *script.Script) {
	sc.Source, sc.ChangeSummary, sc.ChangeAgreedBy = r.Lint.Source, r.ChangeSummary, r.ChangeAgreedBy
	sc.Tests = TestReport(r.Tests)
	sc.ResourcePins = r.ResourcePins
}

// TestReport is the part of the tests' report a saved version keeps (#1972):
// each test's outcome and the statements they reach. Nil in, nil out.
func TestReport(r *scripttest.Report) *testreport.Report {
	if r == nil {
		return nil
	}
	out := &testreport.Report{
		Tests: make([]testreport.Outcome, 0, len(r.Tests)), Passed: r.Passed, Failed: r.Failed,
		Coverage: testreport.Coverage{
			Statements: r.Coverage.Statements, Covered: r.Coverage.Covered, Percent: r.Coverage.Percent,
			MissedLines: append([]int{}, r.Coverage.MissedLines...),
		},
	}
	for _, t := range r.Tests {
		out.Tests = append(out.Tests, testreport.Outcome{Name: t.Name, Passed: t.Passed, Line: t.Line, Failure: t.Failure, NotRun: t.NotRun})
	}
	return out
}

// Refused reports whether the save is refused.
func (r Result) Refused() bool { return r.Refusal != "" }

// Check puts one save through every gate. A refusal lists each one that could
// be evaluated and refused (#2919), so an author fixes them in one edit.
func (g *Gate) Check(ctx context.Context, req Request) Result {
	if n := utf8.RuneCountInString(strings.TrimSpace(req.ChangeSummary)); n > MaxSummary {
		return Result{
			Differences: []scriptbehavior.Difference{}, Replayed: []string{}, SharedCode: []scriptshare.Match{},
			Refusal: fmt.Sprintf("“What is different” (change_summary) can have at most %d characters, and this has %d.", MaxSummary, n),
		}
	}
	res := Result{Differences: []scriptbehavior.Difference{}, Replayed: []string{}, SharedCode: []scriptshare.Match{}}
	res.Lint = scriptlint.CheckEdit(req.Source, savedSource(req))
	source := res.Lint.Source
	var refused []string
	refuse := func(why string) bool {
		if why != "" {
			refused = append(refused, why)
		}
		return why != ""
	}
	other := func(why string) bool {
		if why != "" {
			res.Others = append(res.Others, why)
		}
		return refuse(why)
	}
	if len(res.Lint.Refused) > 0 {
		refuse(scriptlint.Detail(res.Lint.Refused))
	}
	if warn := passthroughFindings(source, g.CannotServe); len(warn) > 0 {
		res.Lint.Findings = append(res.Lint.Findings, warn...)
		res.Lint.Warnings = append(res.Lint.Warnings, warn...)
	}
	other(g.checkSchemas(ctx, req, source))
	other(g.checkHandlers(ctx, req, source))
	other(checkLibraryReach(ctx, req, source))
	unloadable := other(g.checkLibraries(ctx, req, source))
	unloadable = other(g.pinResources(ctx, req, source, &res)) || unloadable
	// A source whose loads are refused cannot be executed, so neither its
	// tests nor what it does differently can be evaluated.
	if !unloadable {
		refuse(g.checkTests(ctx, req, source, &res))
		g.compare(ctx, req, source, &res)
		if len(res.Differences) > 0 && (strings.TrimSpace(req.ChangeSummary) == "" || !req.Agreed) {
			res.ChangeNeeded = len(refused) == 0
			refuse(changeRefusal(res.Differences))
		}
	}
	if len(refused) > 0 {
		res.Refusal = strings.Join(refused, "\n\n")
		return res
	}
	if s := strings.TrimSpace(req.ChangeSummary); s != "" && req.Agreed {
		res.ChangeSummary, res.ChangeAgreedBy = s, req.Caller.Email
	}
	res.SharedCode, res.SharedKept = g.sharedCode(ctx, req, source)
	return res
}

// checkSchemas refuses an edit to an application's script that adds SQL
// naming one of the application's schemas (#2709): each environment's runs
// read their own schema, so a name written with one reaches it from every
// environment. What the script already said is left alone, so a script
// saved before #2709 still runs and saves an edit that adds none.
func (g *Gate) checkSchemas(ctx context.Context, req Request, source string) string {
	if g.AppSchemas == nil || req.Existing == nil {
		return ""
	}
	schemas := g.AppSchemas(ctx, req.Existing.ID)
	if len(schemas) == 0 {
		return ""
	}
	return schemaRefusal(schemaref.Added(req.Existing.Source, source, schemas))
}

// schemaRefusal names every schema-qualified name an edit added, each with
// its line, so one refusal is the whole fix (#3117); "" when none was added.
func schemaRefusal(added []schemaref.Name) string {
	const tail = ": each environment's runs read their own schema"
	switch len(added) {
	case 0:
		return ""
	case 1:
		return fmt.Sprintf("line %d names the schema %s. Inside an application write %s", added[0].Line, added[0].Schema, added[0].Name) + tail
	}
	named := make([]string, len(added))
	for i, a := range added {
		named[i] = fmt.Sprintf("line %d names %s.%s (write %s)", a.Line, a.Schema, a.Name, a.Name)
	}
	return fmt.Sprintf("%d names carry the application's schema: %s. Inside an application write each name without its schema",
		len(added), strings.Join(named, "; ")) + tail
}

// checkHandlers refuses a source the script's handlers could not serve.
func (g *Gate) checkHandlers(ctx context.Context, req Request, source string) string {
	if g.Handlers == nil || req.Existing == nil {
		return ""
	}
	return g.Handlers(ctx, req.Existing, source)
}

// Tests runs the tests of the request's source, whether or not a save of it
// would go through (#3406).
func (g *Gate) Tests(ctx context.Context, req Request) (*scripttest.Report, error) {
	report, err := scripttest.Run(ctx, g.testRequest(req, req.Source))
	if err != nil {
		return nil, fmt.Errorf("running the tests: %w", err)
	}
	return report, nil
}

// checkTests runs the new source's tests and returns why they refuse the
// save, or "".
func (g *Gate) checkTests(ctx context.Context, req Request, source string, res *Result) string {
	report, err := scripttest.Run(ctx, g.testRequest(req, source))
	if err != nil {
		return "the tests could not be run, so the source was not saved: " + err.Error()
	}
	res.Tests = report
	return report.SaveRefusal()
}

func (g *Gate) testRequest(req Request, source string) scripttest.Request {
	return scripttest.Request{
		Source: source, Name: req.Name, Params: req.Params, Destinations: g.Destinations,
		Load:           rewritten(carriedFirst(req.Carried, g.Loader(req.Existing, req.Caller)), req.RecordingText),
		MaxMemoryBytes: g.MaxMemoryBytes, Contracts: g.Contracts, RunRefused: scriptlint.RunRefused(savedSource(req)), Libraries: g.libraries(req.Caller),
	}
}

// rewritten reads a recording through load with text applied to its
// strings; load itself when text is nil.
func rewritten(load scripttest.Loader, text func(string) string) scripttest.Loader {
	if text == nil {
		return load
	}
	return func(ctx context.Context, runID string) (*scriptrec.Recording, error) {
		rec, err := load(ctx, runID)
		if err != nil {
			return nil, err
		}
		return rewriteRecording(rec, text)
	}
}

// rewriteRecording is rec with text applied to its strings.
func rewriteRecording(rec *scriptrec.Recording, text func(string) string) (*scriptrec.Recording, error) {
	data, err := scriptrec.Encode(rec)
	if err != nil {
		return nil, err
	}
	if data, err = scriptrec.Renamed(data, text); err != nil {
		return nil, err
	}
	return scriptrec.Decode(data)
}

// carriedFirst reads a recording the save carries, and any other through
// stored.
func carriedFirst(carried map[string][]byte, stored scripttest.Loader) scripttest.Loader {
	if len(carried) == 0 {
		return stored
	}
	return func(ctx context.Context, runID string) (*scriptrec.Recording, error) {
		if data, ok := carried[runID]; ok {
			return scriptrec.Decode(data)
		}
		return stored(ctx, runID)
	}
}

// checkLibraries returns why the source's libraries refuse the save, or "":
// a script does not turn into a library, a new library's name is
// not another library's, and every load names a library version that exists,
// with no cycle among them (#1941).
func (g *Gate) checkLibraries(ctx context.Context, req Request, source string) string {
	library := scriptlib.SourceIsLibrary(source)
	if refusal := kindChange(req.Existing, library); refusal != "" {
		return refusal
	}
	self := ""
	if library {
		self = req.Name
		if refusal := g.nameTaken(ctx, req); refusal != "" {
			return refusal
		}
	}
	problems := scriptlib.CheckEdit(ctx, g.Libraries, source, savedSource(req), self)
	if len(problems) == 0 {
		return ""
	}
	parts := make([]string, 0, len(problems))
	for _, p := range problems {
		parts = append(parts, fmt.Sprintf("line %d: %s", p.Line, p.Message))
	}
	return "a load names a library that cannot be loaded, so the source was not saved: " + strings.Join(parts, " | ")
}

// savedSource is the source the save edits, "" for a new script.
func savedSource(req Request) string {
	if req.Existing == nil {
		return ""
	}
	return req.Existing.Source
}

// kindChange refuses a save that would turn a script into a library: the
// handlers and schedule running a script depend on it staying one. A library
// whose new source defines a function the platform calls (main(), handle(),
// decide(), transform(), ...) may become a script (#2852); the store keeps it
// a library while another script's current source loads it.
func kindChange(existing *script.Script, library bool) string {
	if existing == nil || existing.Library || !library {
		return ""
	}
	return "this script defines no main() or other function the platform calls, which would make it a library, " +
		"so it was not saved; keep the script's work in `def main():`, or create a new script for the library"
}

// nameTaken refuses creating a library under a name another library has: a
// load names a library by name alone, so the name is unique across the
// platform.
func (g *Gate) nameTaken(ctx context.Context, req Request) string {
	if req.Existing != nil || g.Libraries == nil {
		return ""
	}
	if _, err := g.Libraries.LibrarySource(ctx, req.Name, 1); err != nil {
		return ""
	}
	return fmt.Sprintf("a library named %q already exists, and a library's name is unique across the platform, "+
		"so it was not saved; choose another name", req.Name)
}

// compare fills the differences between the saved version and source. The
// same source is compared too when it loads a file, since the file may have
// changed since the saved version pinned it.
func (g *Gate) compare(ctx context.Context, req Request, source string, res *Result) {
	if req.Existing == nil || (req.Existing.Source == source && len(scriptlib.ResourceModules(source)) == 0) {
		return
	}
	res.Differences = append(res.Differences,
		scriptbehavior.Reach(scriptrun.Validate(req.Existing.Source), scriptrun.Validate(source))...)
	if g.Recordings == nil || req.Existing.ID == "" {
		return
	}
	recent, err := g.Recordings.Recent(ctx, req.Existing.ID, RecentRuns)
	if err != nil {
		res.Differences = append(res.Differences, scriptbehavior.Difference{
			Kind: scriptbehavior.KindFails, Detail: "the recorded runs could not be read to compare the versions: " + err.Error(),
		})
		return
	}
	for _, stored := range recent {
		rec, err := scriptrec.Decode(stored.Data)
		if err != nil {
			res.NotCompared = append(res.NotCompared, stored.RunID)
			continue
		}
		// The saved version replays reading the files the run read, so a file
		// edited since is a difference the new version makes (#2113).
		saved := g.testRequest(req, req.Existing.Source)
		saved.Libraries = scriptres.Replaying(saved.Libraries, rec.Files)
		before := scripttest.Replay(ctx, saved, rec)
		afterRec := rec
		if req.RecordingText != nil {
			if afterRec, err = rewriteRecording(rec, req.RecordingText); err != nil {
				res.NotCompared = append(res.NotCompared, stored.RunID)
				continue
			}
		}
		after := scripttest.Replay(ctx, g.testRequest(req, source), afterRec)
		diffs, compared := scriptbehavior.Compare(stored.RunID, before, after)
		if !compared {
			res.NotCompared = append(res.NotCompared, stored.RunID)
			continue
		}
		res.Replayed = append(res.Replayed, stored.RunID)
		res.Differences = append(res.Differences, diffs...)
	}
}

// Loader reads a recording a test names for caller: a recording is readable
// by an administrator, by the owner of the script it recorded, and a draft's
// by the person who ran it.
func (g *Gate) Loader(existing *script.Script, caller Caller) scripttest.Loader {
	return func(ctx context.Context, runID string) (*scriptrec.Recording, error) {
		if g.Recordings == nil {
			return nil, scriptrec.ErrNotFound
		}
		stored, err := g.Recordings.Get(ctx, runID)
		if err != nil {
			return nil, err
		}
		if !Readable(stored.Meta, existing, caller) {
			return nil, scriptrec.ErrNotFound
		}
		if !stored.Replayable() {
			return nil, fmt.Errorf("the run kept no recording: %s", stored.Reason)
		}
		return scriptrec.Decode(stored.Data)
	}
}

// Readable reports whether caller may read a recording, under the rules run
// history is read by: an administrator, and the current owner of existing
// when it recorded existing. A draft is also its author's, who ran it with
// their own access; a run is not its former owner's once the script moved.
func Readable(m scriptrec.Meta, existing *script.Script, caller Caller) bool {
	switch {
	case caller.Admin:
		return true
	case m.Kind == scriptrec.KindDraft && caller.Email != "" && strings.EqualFold(m.RecordedBy, caller.Email):
		return true
	default:
		return existing != nil && m.ScriptID != "" && m.ScriptID == existing.ID && existing.OwnedBy(caller.Email)
	}
}

// Saved is what a landed save does after the version is written, on every
// surface that saves: the recordings its tests name are kept, and the
// version's handlers are told (a tool-call handler's script saved by someone
// who is not an administrator waits for one's approval, #2436), which it
// answers. base is the version a save of whole new code named as the one it
// replaces, 0 for any other save. A failure is logged: the save landed.
func (g *Gate) Saved(ctx context.Context, sc *script.Script, caller Caller, base int) *HandlerSave {
	if err := g.Keep(ctx, sc, caller.Email); err != nil {
		slog.WarnContext(ctx, "failed to keep the recordings a script's tests name", "script", logsan.SanitizeForLog(sc.Name), "error", logsan.SanitizeForLog(err.Error()))
	}
	if g.HandlersSaved == nil || sc == nil {
		return nil
	}
	return g.HandlersSaved(ctx, sc, caller, base)
}

// HandlerSave is what a save did to the version a script's tool-call handlers
// run.
type HandlerSave struct {
	// Approved is whether the save approved the version it made.
	Approved bool `json:"approved" example:"false"`
	Version  int  `json:"version" example:"6"`
	// RunningVersion is the version the handlers run now, left out when they
	// run nothing.
	RunningVersion int `json:"running_version,omitempty" example:"4"`
	// Request is the approval request the version waits on.
	Request string `json:"request,omitempty" example:"apr_a1b2c3d4"`
	// Unapproved is the code by other people that kept an administrator's save
	// from approving the version.
	Unapproved []UnapprovedCode `json:"unapproved,omitempty"`
	Message    string           `json:"message" example:"Version 6 waits for an administrator's approval for the script's tool-call handlers; they run version 4 until then."`
}

// UnapprovedCode is code nobody approved: the version that first had it and
// that version's author.
type UnapprovedCode struct {
	Version int    `json:"version" example:"5"`
	By      string `json:"by" example:"jane@example.com"`
}

// Keep marks the recordings the saved source's tests name, so the retention
// sweep keeps them while this is the script's latest version.
func (g *Gate) Keep(ctx context.Context, sc *script.Script, author string) error {
	if g.Recordings == nil || sc == nil || sc.ID == "" {
		return nil
	}
	return g.Recordings.Keep(ctx, sc.ID, author, scripttest.RecordingsNamed(sc.Source))
}

// changeRefusal is what a save that changes behavior without a summary and
// the person's agreement is told.
func changeRefusal(diffs []scriptbehavior.Difference) string {
	parts := make([]string, 0, len(diffs))
	for _, d := range diffs {
		parts = append(parts, d.String())
	}
	return "this version changes what the automation does, so it was not saved: " + strings.Join(parts, "; ") +
		". Tell the person it runs for what will now be different, in plain words, and once they agree, " +
		"save again with change_summary (what it will now do differently) and user_agreed=true."
}
