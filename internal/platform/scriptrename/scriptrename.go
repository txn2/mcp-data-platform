// Package scriptrename renames a managed script (#2875). A rename keeps the
// script's id, versions, handlers (an endpoint's name and address are its
// handler's, not the script's), run history, state, grants, application
// membership and release pins, and changes which version runs not at all.
//
// What the name is used for moves with it. manage_script and run_script take
// the new name. A run acts as script:<name>, and the files a script's runs
// write are owned by that principal and found again by it, so the rename moves
// the files this script created to the new principal in the same transaction,
// and the next run adds versions to them rather than making new ones. A name
// another script holds, whoever owns it, is refused: two scripts with one name
// would act as one principal. A library is loaded by name, and a saved version
// never changes, so a library any version that can still run loads is not
// renamed, and the refusal names those versions.
//
// The owner and administrators rename. An agent's rename of a script that is a
// part of a released application waits on a person (internal/persondecide).
package scriptrename

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Errors a caller reads by identity.
var (
	// ErrNotAllowed is an actor who neither owns the script nor administers.
	ErrNotAllowed = errors.New("an automation is renamed by its owner and administrators")
	// ErrNotFound is no such script.
	ErrNotFound = errors.New("no such automation")
)

// RefusedError is a rename refused for a reason the caller can act on.
type RefusedError struct {
	Msg string
	// Loaders are the versions that load a library a rename was refused
	// for.
	Loaders []Loader
}

func (e *RefusedError) Error() string { return e.Msg }

// Actor is who renames.
type Actor struct {
	Email string
	Admin bool
	// Agent is true for a call an agent made: every manage_script call, and
	// a request a tool call made to the platform's own API.
	Agent bool
	Roles []string
	// Persona is the persona the actor's roles resolve to, which an
	// approval request names; "" asks Renamer.PersonaOf.
	Persona string
}

// Store reads and renames scripts.
type Store interface {
	GetByID(ctx context.Context, id string) (*script.Script, error)
	// NameHeld reports whether a script other than exceptID holds name.
	NameHeld(ctx context.Context, name, exceptID string) (bool, error)
	// Loaders is every version of a script other than exceptID that can
	// still run and loads the library named library.
	Loaders(ctx context.Context, library, exceptID string) ([]Loader, error)
	// Outputs counts the files the script created that its principal owns.
	Outputs(ctx context.Context, scriptID, principal string) (int, error)
	// ReleasedIn is the application whose release pins the script, "" for
	// none.
	ReleasedIn(ctx context.Context, scriptID string) (string, error)
	// Running reports whether a run of the script is running.
	Running(ctx context.Context, scriptID string) (bool, error)
	// Rename renames the script from sc.Name to to and moves the files it
	// created from its old principal to its new one, in one transaction,
	// refusing a script renamed meanwhile.
	Rename(ctx context.Context, sc *script.Script, to string) error
	// WithSave is ctx whose save of a script also renames it to to: both are
	// done, or neither.
	WithSave(ctx context.Context, to string) context.Context
}

// Approvals is the queue an agent's rename waits on.
type Approvals interface {
	RenameApproved(ctx context.Context, purpose, subjectID, stamp string) bool
	SubmitRename(ctx context.Context, actor approval.Actor, in approval.SubmitRename) (*approval.Request, error)
}

// Renamer renames scripts.
type Renamer struct {
	Store Store
	// Approvals is the queue an agent's rename waits on; nil refuses an
	// agent's rename that would wait.
	Approvals Approvals
	// Audit records each rename; nil records none.
	Audit middleware.AuditLogger
	// PersonaOf is the persona roles resolve to, which an approval request
	// names; nil is none.
	PersonaOf func(roles []string) string
	// PortalURL is the portal's public address, which a filed approval
	// request's address is under (#3174); "" leaves it out.
	PortalURL string
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

// Preview is what a rename changes, said before it is made.
type Preview struct {
	Script string `json:"script" example:"sync-invoices-dev"`
	To     string `json:"to" example:"sync-invoices"`
	// Problem is why the rename is refused, "" when it is not.
	Problem string `json:"problem,omitempty"`
	// Loaders are the versions that load the library when the rename is
	// refused for them.
	Loaders []Loader `json:"loaders"`
	// Outputs is how many files the script created that move with it.
	Outputs int `json:"outputs" example:"4"`
	// Stays, Changes and Unchanged are what the rename keeps, what it
	// changes, and what it leaves as it is that a reader may expect it to
	// change, one sentence each.
	Stays     []string `json:"stays"`
	Changes   []string `json:"changes"`
	Unchanged []string `json:"unchanged"`
	// WaitsOnPerson is true when the caller is an agent and the rename waits
	// on a person's decision.
	WaitsOnPerson bool `json:"waits_on_person"`
}

// Script reads a script by id for actor, refusing one actor does not edit.
func (r *Renamer) Script(ctx context.Context, actor Actor, id string) (*script.Script, error) {
	sc, err := r.Store.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("reading the automation: %w", err)
	}
	if sc == nil {
		return nil, ErrNotFound
	}
	if !actor.Admin && !sc.OwnedBy(actor.Email) {
		return nil, ErrNotAllowed
	}
	return sc, nil
}

// Preview says what renaming sc to to changes. A rename that would be
// refused is answered with its Problem, not an error.
func (r *Renamer) Preview(ctx context.Context, actor Actor, sc *script.Script, to string) (*Preview, error) {
	to = strings.TrimSpace(to)
	p := &Preview{Script: sc.Name, To: to, Loaders: []Loader{}, Stays: []string{}, Changes: []string{}, Unchanged: unchanged(sc.Name)}
	app, err := r.Store.ReleasedIn(ctx, sc.ID)
	if err != nil {
		return nil, fmt.Errorf("reading the automation's application: %w", err)
	}
	p.WaitsOnPerson = actor.Agent && app != ""
	if err := r.check(ctx, sc, to); err != nil {
		var refused *RefusedError
		if !errors.As(err, &refused) {
			return nil, err
		}
		p.Problem, p.Loaders = refused.Msg, nonNil(refused.Loaders)
		return p, nil
	}
	if p.Outputs, err = r.Store.Outputs(ctx, sc.ID, sc.Principal()); err != nil {
		return nil, fmt.Errorf("counting the automation's files: %w", err)
	}
	p.Stays = stays(app, p.Outputs)
	p.Changes = changes(sc, to)
	return p, nil
}

// check refuses a name sc cannot be given.
func (r *Renamer) check(ctx context.Context, sc *script.Script, to string) error {
	if to == sc.Name {
		return &RefusedError{Msg: fmt.Sprintf("the automation is already named %s", to)}
	}
	if err := script.ValidateName(to); err != nil {
		return &RefusedError{Msg: "A name uses lowercase letters, digits, hyphens and underscores, starts with a letter or digit, and is at most 128 characters."}
	}
	held, err := r.Store.NameHeld(ctx, to, sc.ID)
	if err != nil {
		return fmt.Errorf("reading the names in use: %w", err)
	}
	if held {
		return &RefusedError{Msg: fmt.Sprintf("Another automation is named %s. Choose a name no other automation uses: runs are recorded under their automation's name.", to)}
	}
	running, err := r.Store.Running(ctx, sc.ID)
	if err != nil {
		return fmt.Errorf("reading the automation's runs: %w", err)
	}
	if running {
		return &RefusedError{Msg: fmt.Sprintf("A run of %s is running, and it writes its files under the name it started with. Rename it once the run ends.", sc.Name)}
	}
	if !sc.Library {
		return nil
	}
	loaders, err := r.Store.Loaders(ctx, sc.Name, sc.ID)
	if err != nil {
		return fmt.Errorf("reading what loads the library: %w", err)
	}
	if len(loaders) > 0 {
		return &RefusedError{Loaders: loaders, Msg: fmt.Sprintf("%s isn't renamed. These automations can run a version that loads it as lib:%s, "+
			"and a rename would stop them loading it. Save a version of each that no longer loads it, then rename.", sc.Name, sc.Name)}
	}
	return nil
}

func stays(app string, outputs int) []string {
	out := []string{"Its versions, run history, state and grants, and which version runs."}
	if app != "" {
		out[0] = fmt.Sprintf("Its versions, run history, state and grants, and the version %s's release pins.", app)
	}
	out = append(out, "Its schedules, webhook sources and endpoints, at the same addresses.")
	switch {
	case outputs == 1:
		out = append(out, "Its output file. The next run adds versions to it rather than making a new one.")
	case outputs > 1:
		out = append(out, fmt.Sprintf("Its %d output files. The next run adds versions to them rather than making new ones.", outputs))
	}
	return out
}

func changes(sc *script.Script, to string) []string {
	out := []string{
		fmt.Sprintf("manage_script and run_script take the new name; calls using %s stop finding it.", sc.Name),
		fmt.Sprintf("Its runs are recorded as %s%s from now on. Past runs keep the old name.", script.PrincipalPrefix, to),
	}
	if sc.Library {
		out = append(out, fmt.Sprintf("Scripts load it as lib:%s@<version> from now on.", to))
	}
	return out
}

func unchanged(name string) []string {
	return []string{
		fmt.Sprintf("A bundle exported before the rename imports %s as a new automation.", name),
		fmt.Sprintf("Descriptions, knowledge pages, prompts and code that mention %s aren't changed.", name),
	}
}

// Rename renames sc to to for actor. decided is the key of the rename the
// person accepted in their client, "" for none. An agent's rename that waits
// on a person answers a *WaitingError until the person accepts it or a
// request for it is approved.
func (r *Renamer) Rename(ctx context.Context, actor Actor, sc *script.Script, to, decided string) (*Result, error) {
	p, err := r.allowed(ctx, actor, sc, to, decided)
	if err != nil {
		return nil, err
	}
	if err := r.Store.Rename(ctx, sc, p.To); err != nil {
		return nil, err
	}
	return r.renamed(ctx, actor, sc, p), nil
}

// RenameWith renames sc to to together with save, which saves another change of
// it with the context it is handed: both are done, or neither.
func (r *Renamer) RenameWith(ctx context.Context, actor Actor, sc *script.Script, to string, save func(ctx context.Context) error) (*Result, error) {
	p, err := r.allowed(ctx, actor, sc, to, "")
	if err != nil {
		return nil, err
	}
	if err := save(r.Store.WithSave(ctx, p.To)); err != nil {
		return nil, err
	}
	return r.renamed(ctx, actor, sc, p), nil
}

// allowed is what renaming sc to to changes, or why it is not done.
func (r *Renamer) allowed(ctx context.Context, actor Actor, sc *script.Script, to, decided string) (*Preview, error) {
	p, err := r.Preview(ctx, actor, sc, to)
	if err != nil {
		return nil, err
	}
	if p.Problem != "" {
		return nil, &RefusedError{Msg: p.Problem, Loaders: p.Loaders}
	}
	if err := r.decided(ctx, sc, p, decided); err != nil {
		return nil, err
	}
	return p, nil
}

// renamed records a rename that was made.
func (r *Renamer) renamed(ctx context.Context, actor Actor, sc *script.Script, p *Preview) *Result {
	r.record(ctx, actor, sc, p.To)
	return &Result{ID: sc.ID, Name: p.To, RenamedFrom: sc.Name, Outputs: p.Outputs, Changes: p.Changes}
}

// decided answers whether a rename that waits on a person may go ahead: the
// person accepted it in their client, or a request for exactly it is
// approved; otherwise the *WaitingError the person is asked with.
func (r *Renamer) decided(ctx context.Context, sc *script.Script, p *Preview, decided string) error {
	if !p.WaitsOnPerson {
		return nil
	}
	m := Move{ScriptID: sc.ID, From: sc.Name, To: p.To, Stamp: approval.RenameStamp(sc.ID, sc.Name, p.To, sc.UpdatedAt), Changes: p.Changes}
	if decided == m.Key() || (r.Approvals != nil && r.Approvals.RenameApproved(ctx, approval.PurposeScriptRename, sc.ID, m.Stamp)) {
		return nil
	}
	return &WaitingError{Move: m}
}

// RequestRename files the request a person decides an agent's rename by, in
// the portal's Approvals, when the agent's client cannot ask them, with the
// agent's reason.
func (r *Renamer) RequestRename(ctx context.Context, actor Actor, m Move, reason string) (*approval.Request, error) {
	if r.Approvals == nil {
		return nil, &RefusedError{Msg: "this deployment keeps no approvals, so an agent's rename of this automation is made by a person in the portal"}
	}
	persona := actor.Persona
	if persona == "" && r.PersonaOf != nil {
		persona = r.PersonaOf(actor.Roles)
	}
	req, err := r.Approvals.SubmitRename(ctx, approval.Actor{Email: actor.Email, Admin: actor.Admin, Persona: persona, Agent: actor.Agent, Roles: actor.Roles},
		approval.SubmitRename{Purpose: approval.PurposeScriptRename, SubjectID: m.ScriptID, From: m.From, To: m.To, Stamp: m.Stamp, Reason: reason})
	if err != nil {
		return nil, err
	}
	return req, nil
}

// record audits a rename carried out: who made it, the old name and the new
// (#2875). Best-effort: a failed write leaves the rename made.
func (r *Renamer) record(ctx context.Context, actor Actor, sc *script.Script, to string) {
	if r.Audit == nil {
		return
	}
	source := "portal"
	if actor.Agent {
		source = middleware.SourceMCP
	}
	now := time.Now
	if r.Now != nil {
		now = r.Now
	}
	_ = r.Audit.Log(context.WithoutCancel(ctx), middleware.AuditEvent{
		ID: audit.NewEventID(), Timestamp: now().UTC(), ToolName: "manage_script", Source: source, Transport: "http",
		Authorized: true, Success: true, UserID: actor.Email, UserEmail: actor.Email,
		Parameters: map[string]any{"command": "update", "name": sc.Name, "script_id": sc.ID, "renamed_from": sc.Name, "rename_to": to},
	})
}

func nonNil(l []Loader) []Loader {
	if l == nil {
		return []Loader{}
	}
	return l
}
