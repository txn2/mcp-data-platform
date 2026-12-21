// Package several is manage_script's locate and patch over more than one
// script (#3200). Each script is found, checked and followed up as a call of
// its own would, through the functions the script layer hands in; what is here
// is what holds over all of them: how many a call takes, that one refusal
// refuses the call, and that they are saved together or not at all.
package several

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/feedbackprompt"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptfind"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlayer/drafted"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsave"
	"github.com/txn2/mcp-data-platform/pkg/script"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

// The fields of an answer, and the arguments, said more than once.
const (
	fieldName    = "name"
	fieldScripts = "scripts"
	fieldCount   = "count"
)

// Layer is what one script's own locate or patch is made of.
type Layer struct {
	Store  script.Store
	Author script.Author
	// Find is the script name means to the caller: to read its source, or,
	// with change, to edit it. refusal is what a call naming it alone is told.
	Find func(ctx context.Context, name, owner string, change bool) (sc *script.Script, refusal string)
	// Parts is the ids of the scripts an application holds.
	Parts func(ctx context.Context, application string) ([]string, error)
	// Held is why the caller changes a script by itself first, "" for a script
	// they have no pending change to.
	Held func(ctx context.Context, sc *script.Script) string
	// Check puts source through the gate a save of it into sc crosses.
	Check func(ctx context.Context, sc *script.Script, source string) scriptsave.Result
	// Landed is what follows a saved edit, and what the answer says of it.
	Landed func(ctx context.Context, before, after *script.Script, out map[string]any)
}

// Store saves the edits of several scripts as one change: every one or none,
// and none with script.ErrVersionConflict when a script differs from its
// Before. A Layer's store that is not one saves scripts one at a time only.
type Store interface {
	UpdateTogether(ctx context.Context, edits []script.Edit) error
}

// Call is one locate or patch over several scripts.
type Call struct {
	Named
	// Name is the single-script argument, which a call over several sends none of.
	Name string
	// Application names the scripts of a locate in place of names.
	Application string
	// Owner is whose the scripts are where an entry of scripts does not say,
	// "" for the caller's own.
	Owner string
	// Edits are made to every script of names, whose BaseVersion is each
	// script's own to send.
	Edits       []textpatch.Edit
	BaseVersion int
	DryRun      bool
	Verbose     bool
}

// RefusedError is why a call was refused, in the caller's words.
type RefusedError string

// Error implements error.
func (r RefusedError) Error() string { return string(r) }

func refusef(format string, args ...any) error { return RefusedError(fmt.Sprintf(format, args...)) }

// entries is each script the call names, with the edits it makes to it.
func (c Call) entries() ([]Entry, error) {
	switch {
	case c.Name != "":
		return nil, RefusedError("send name for one script, or names or scripts for several, not both")
	case c.Names != nil && c.Scripts != nil:
		return nil, RefusedError("send names or scripts, not both: names makes the same edits to every script, and scripts gives each its own")
	case c.Scripts != nil && len(c.Edits) > 0:
		return nil, RefusedError("each script in scripts has its own edits; send edits beside names to make the same ones to all of them")
	case c.BaseVersion > 0:
		return nil, RefusedError("base_version is one script's: send it in that script's entry of scripts")
	}
	what, list := "names", make([]Entry, 0, len(c.Names))
	for _, name := range c.Names {
		list = append(list, Entry{Name: name, OwnerEmail: c.Owner, Edits: c.Edits})
	}
	for _, e := range c.Scripts {
		e.OwnerEmail = cmp.Or(e.OwnerEmail, c.Owner)
		what, list = fieldScripts, append(list, e)
	}
	if len(list) == 0 {
		return nil, RefusedError("names or scripts holds no script")
	}
	return list, bounded(len(list), what)
}

// bounded refuses a call over more scripts than one takes.
func bounded(n int, what string) error {
	if n <= MaxScripts {
		return nil
	}
	return refusef("%s holds %d scripts, and one call takes at most %d: send them in parts, by name", what, n, MaxScripts)
}

// target is one script of a call, found.
type target struct {
	Entry
	script *script.Script
}

// find is every script of list, or a refusal naming each one the caller could
// not name alone. A script named twice is refused: its two edits would be one
// change of it with no order.
func (l Layer) find(ctx context.Context, list []Entry, change bool) ([]target, error) {
	out := make([]target, 0, len(list))
	seen := make(map[string]bool, len(list))
	var refused []string
	for _, e := range list {
		sc, refusal := l.Find(ctx, e.Name, e.OwnerEmail, change)
		switch {
		case refusal != "":
			if !strings.Contains(refusal, e.Name) {
				refusal = fmt.Sprintf("script %q: %s", e.Name, refusal)
			}
			refused = append(refused, refusal)
		case seen[sc.ID]:
			refused = append(refused, fmt.Sprintf("the call names %s twice", sc.Name))
		default:
			seen[sc.ID] = true
			out = append(out, target{Entry: e, script: sc})
		}
	}
	if len(refused) > 0 {
		return nil, RefusedError(strings.Join(refused, "\n"))
	}
	return out, nil
}

// identity is the script half of one script's answer.
func identity(sc *script.Script) map[string]any {
	return map[string]any{fieldName: sc.Name, "owner_email": sc.OwnerEmail, "version": sc.Version}
}

// syntax is what scripts are searched and edited as (scriptlayer).
const syntax = textpatch.SyntaxNone

// Locate finds q's text in every script the call names or its application
// holds: the matches of each that has any, and their total. q's limit holds
// over the whole call.
func (l Layer) Locate(ctx context.Context, c Call, q textpatch.LocateQuery) (map[string]any, error) {
	list, err := l.searched(ctx, c)
	if err != nil {
		return nil, err
	}
	targets, err := l.find(ctx, list, false)
	if err != nil {
		return nil, err
	}
	if q.Limit <= 0 {
		q.Limit = textpatch.DefaultLocateLimit
	}
	left, total, truncated := q.Limit, 0, false
	rows := []map[string]any{}
	for _, t := range targets {
		q.Limit = max(left, 1)
		found, err := textpatch.Locate(t.script.Source, q, textpatch.Options{Syntax: syntax})
		if err != nil {
			return nil, RefusedError(err.Error())
		}
		if found.Count == 0 {
			continue
		}
		found.Matches = found.Matches[:min(left, len(found.Matches))]
		left, total = left-len(found.Matches), total+found.Count
		cut := len(found.Matches) < found.Count || found.Truncated
		truncated = truncated || cut
		row := identity(t.script)
		maps.Copy(row, map[string]any{fieldCount: found.Count, "matches": found.Matches, "truncated": cut})
		rows = append(rows, row)
	}
	return map[string]any{fieldScripts: rows, "total": total, "searched": len(targets), "truncated": truncated}, nil
}

// searched is the scripts a locate reads: the ones it names, or its
// application's.
func (l Layer) searched(ctx context.Context, c Call) ([]Entry, error) {
	if c.Application == "" {
		return c.entries()
	}
	if c.Given() || c.Name != "" {
		return nil, RefusedError("send application, or the scripts to search, not both")
	}
	if l.Parts == nil {
		return nil, RefusedError("applications are unavailable on this deployment")
	}
	ids, err := l.Parts(ctx, c.Application)
	if err != nil {
		return nil, RefusedError(err.Error())
	}
	list := make([]Entry, 0, len(ids))
	for _, id := range ids {
		list = append(list, Entry{Name: scriptfind.Reference(id)})
	}
	return list, bounded(len(list), "application "+c.Application)
}

// edited is one script of a patch: what the edits made of it, and what the
// gate said.
type edited struct {
	script.Edit
	ok bool
	// verdict is what a dry run or a refusal says of it, and saved what an
	// answer that saved it does.
	verdict, saved map[string]any
}

// Patch makes the call's edits to every script it names. Each is put through
// the gate of its own patch, one after another, so the call holds no more at a
// time than one save does. All are saved, as one change, or none is.
func (l Layer) Patch(ctx context.Context, c Call) (map[string]any, error) {
	list, err := c.entries()
	if err != nil {
		return nil, err
	}
	targets, err := l.find(ctx, list, true)
	if err != nil {
		return nil, err
	}
	results := make([]edited, 0, len(targets))
	var refused []string
	for _, t := range targets {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("checking the scripts: %w", err)
		}
		r := l.edit(ctx, c, t)
		if results = append(results, r); !r.ok {
			refused = append(refused, r.Before.Name)
		}
	}
	if c.DryRun || len(refused) > 0 {
		return report(ctx, c, results, refused), nil
	}
	return l.save(ctx, results)
}

// edit is t with its edits made and checked, not saved.
func (l Layer) edit(ctx context.Context, c Call, t target) edited {
	after := *t.script
	r := edited{Before: t.script, After: &after, Author: l.Author, verdict: identity(t.script)}
	res, why := l.apply(ctx, t)
	if why != nil {
		maps.Copy(r.verdict, refusal(why))
		return r
	}
	r.saved = textpatch.PatchFields(res, c.Verbose)
	maps.Copy(r.verdict, r.saved)
	after.Source = res.Body
	var gated scriptsave.Result
	if gated, r.ok = drafted.Verdict(r.verdict, &after, func() scriptsave.Result { return l.Check(ctx, t.script, res.Body) }); !r.ok {
		return r
	}
	gated.Apply(&after)
	// The canonical format the gate stores may be longer than what was sent.
	if err := after.Validate(); err != nil {
		r.ok = false
		maps.Copy(r.verdict, refusal(err))
		return r
	}
	drafted.GateNotes(r.saved, res.Body, gated)
	return r
}

// apply makes t's edits to its saved source.
func (l Layer) apply(ctx context.Context, t target) (textpatch.Result, error) {
	if held := l.Held(ctx, t.script); held != "" {
		return textpatch.Result{}, RefusedError(held)
	}
	if t.BaseVersion > 0 && t.BaseVersion != t.script.Version {
		return textpatch.Result{}, textpatch.StaleBaseError(t.BaseVersion, t.script.Version)
	}
	return textpatch.Apply(t.script.Source, t.Edits, textpatch.Options{Syntax: syntax})
}

// refusal is what one script's row says of why it was not saved.
func refusal(why error) map[string]any {
	out := map[string]any{"ok": false, "save_refusal": why.Error()}
	if pe, ok := errors.AsType[*textpatch.Error](why); ok {
		out["code"], out["hint"] = pe.Code, pe.Hint
	}
	return out
}

// report is the answer of a call that saved nothing: each script and whether
// it would be saved. A refused call's rows say no more of the ones that would
// be than that.
func report(ctx context.Context, c Call, results []edited, refused []string) map[string]any {
	rows := make([]map[string]any, 0, len(results))
	changes := len(refused) > 0
	for _, r := range results {
		row := r.verdict
		if r.ok && !c.DryRun {
			row = identity(r.Before)
			row["ok"] = true
		}
		asked, _ := row["change_needed"].(bool)
		changes = changes && (r.ok || asked)
		rows = append(rows, row)
	}
	out := map[string]any{"ok": len(refused) == 0, fieldCount: len(rows), fieldScripts: rows}
	if changes {
		out["change_needed"] = true
	}
	if c.DryRun {
		out["dry_run"], out["message"] = true, fmt.Sprintf("Dry run: a save of these %d scripts would go through. No version was created.", len(rows))
		if len(refused) > 0 {
			out["message"] = fmt.Sprintf("Dry run: a save of these %d scripts would be refused for %s, as its save_refusal says, and none would be saved. "+
				"No version was created.", len(rows), strings.Join(refused, ", "))
		}
		return out
	}
	out["status"] = "invalid"
	out["message"] = fmt.Sprintf("None of the %d scripts was saved: %s would be refused, as its save_refusal says. "+
		"Fix what it names and send the whole call again; nothing of it was kept.", len(rows), strings.Join(refused, ", "))
	if note := feedbackprompt.Gate(ctx); note != "" {
		out["platform_feedback"] = note
	}
	return out
}

// save lands every edit as one change.
func (l Layer) save(ctx context.Context, results []edited) (map[string]any, error) {
	edits := make([]script.Edit, 0, len(results))
	for _, r := range results {
		edits = append(edits, r.Edit)
	}
	store, ok := l.Store.(Store)
	if !ok {
		return nil, RefusedError("this deployment cannot save several scripts together: patch each by itself")
	}
	if err := store.UpdateTogether(ctx, edits); err != nil {
		return nil, fmt.Errorf("saving the scripts together: %w", err)
	}
	rows := make([]map[string]any, 0, len(results))
	for _, r := range results {
		l.Landed(ctx, r.Before, r.After, r.saved)
		maps.Copy(r.saved, identity(r.After))
		rows = append(rows, r.saved)
	}
	return map[string]any{"status": "updated", fieldCount: len(rows), fieldScripts: rows}, nil
}
