// Package apprename renames an application (#2875). A rename keeps the
// application's id, parts, releases, environments, variables, schema and data,
// and makes and promotes no release. What the name is used for moves with it:
// the application's own address on the pages domain (the old one stops
// answering at once), the endpoint its front page serves, the site releases
// whose _application file names it, and the redirect address its own sign-in
// gives a provider. Preview says each of those before the rename, in the
// sentences the portal's dialog, the tool's result and the question an agent's
// rename puts to the person all show.
//
// The owner and administrators rename. An agent's rename of an application
// with an environment only people release into waits on a person
// (internal/persondecide): the address it moves is one people use.
package apprename

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/persondecide"
	"github.com/txn2/mcp-data-platform/internal/releasepolicy"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// Applications finds an application by name or id.
type Applications interface {
	Find(ctx context.Context, ref string) (*application.Application, error)
}

// Store renames an application and says what holds a name.
type Store interface {
	// Rename gives the application named from the name to, refusing a name
	// an application or a site holds (application.ErrNameTaken) and an
	// application renamed meanwhile (application.ErrStale).
	Rename(ctx context.Context, id, from, to string) error
	// Holder is "application" or "site" for a name one of them holds, ""
	// for a free name.
	Holder(ctx context.Context, name string) (string, error)
}

// Approvals is the queue an agent's rename waits on.
type Approvals interface {
	RenameApproved(ctx context.Context, purpose, subjectID, stamp string) bool
	SubmitRename(ctx context.Context, actor approval.Actor, in approval.SubmitRename) (*approval.Request, error)
}

// Renamer renames applications.
type Renamer struct {
	Apps  Applications
	Store Store
	// Approvals is the queue an agent's rename waits on; nil refuses an
	// agent's rename that would wait.
	Approvals Approvals
	// PageOrigin is the address an application's pages answer at, "" with
	// no pages domain; nil is no pages domain.
	PageOrigin func(name string) string
	// EndpointScript is the script an endpoint of that name runs, false for
	// no endpoint; nil reads none.
	EndpointScript func(ctx context.Context, name string) (string, bool)
	// Contracts reads what the application's site parts serve; nil reads
	// none.
	Contracts appsvc.ContractSites
	// SignsIn reports whether an application environment signs people in
	// through its own provider (#2878); nil is none.
	SignsIn func(ctx context.Context, appID, env string) bool
	// Audit records each rename; nil records none.
	Audit middleware.AuditLogger
	// PersonaOf is the persona roles resolve to, which an approval request
	// names; nil is none.
	PersonaOf func(roles []string) string
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

// Preview is what a rename changes, said before it is made.
type Preview struct {
	Application string `json:"application" example:"orders-portal-dev"`
	To          string `json:"to" example:"orders-portal"`
	// Problem is why the rename is refused, "" when it is not.
	Problem string `json:"problem,omitempty"`
	// AddressNow and AddressAfter are the application's own address before
	// and after, "" with no pages domain.
	AddressNow   string `json:"address_now,omitempty" example:"https://orders-portal-dev.pages.example.net"`
	AddressAfter string `json:"address_after,omitempty" example:"https://orders-portal.pages.example.net"`
	// Changes are what the rename changes for the people and systems that
	// use the application, one sentence each.
	Changes []string `json:"changes"`
	// Unchanged are what it leaves as it is that a reader may expect it to
	// change.
	Unchanged []string `json:"unchanged"`
	// WaitsOnPerson is true when the caller is an agent and the rename waits
	// on a person's decision.
	WaitsOnPerson bool `json:"waits_on_person"`
}

// Result is a rename carried out.
type Result struct {
	Application *application.Application `json:"application"`
	RenamedFrom string                   `json:"renamed_from" example:"orders-portal-dev"`
	Changes     []string                 `json:"changes"`
}

// PathCallback is where an application's own sign-in returns to on its page
// origin (appidentity.PathCallback); it is written here so this package needs
// nothing of the sign-in's.
const PathCallback = "/_auth/app/callback"

// Preview says what renaming ref to to changes for actor, refusing an actor
// who does not edit the application. A rename that would be refused is
// answered with its Problem, not an error.
func (r *Renamer) Preview(ctx context.Context, actor application.Actor, ref, to string) (*Preview, error) {
	a, err := r.editable(ctx, actor, ref)
	if err != nil {
		return nil, err
	}
	return r.describe(ctx, actor, a, strings.TrimSpace(to)), nil
}

func (r *Renamer) editable(ctx context.Context, actor application.Actor, ref string) (*application.Application, error) {
	a, err := r.Apps.Find(ctx, ref)
	if err != nil {
		return nil, err //nolint:wrapcheck // the store's errors are read by identity
	}
	if !a.MayEdit(actor) {
		return nil, fmt.Errorf("application %q is renamed by its owner and administrators: %w", a.Name, application.ErrNotAllowed)
	}
	return a, nil
}

// describe is the preview of renaming a to to.
func (r *Renamer) describe(ctx context.Context, actor application.Actor, a *application.Application, to string) *Preview {
	p := &Preview{Application: a.Name, To: to, Changes: []string{}, Unchanged: unchanged(a.Name), WaitsOnPerson: waits(actor, a)}
	if err := r.check(ctx, a, to); err != nil {
		p.Problem = err.Error()
		return p
	}
	if r.PageOrigin != nil {
		p.AddressNow, p.AddressAfter = r.PageOrigin(a.Name), r.PageOrigin(to)
	}
	if p.AddressNow != "" {
		p.Changes = append(p.Changes, fmt.Sprintf("The old address stops working at once. Anyone can then create an application or site named %s "+
			"and take that address, so update links people have saved.", a.Name))
		p.Changes = append(p.Changes, r.frontPage(ctx, a, to)...)
	}
	if parts := r.namedBy(ctx, a); len(parts) > 0 {
		p.Changes = append(p.Changes, fmt.Sprintf("%s serve%s releases whose _application file names %s. The contract check skips them until a release names %s.",
			joinAnd(parts), plural(len(parts)), a.Name, to))
	}
	if last := a.Last(); last != nil && p.AddressAfter != "" && r.SignsIn != nil && r.SignsIn(ctx, a.ID, last.Name) {
		p.Changes = append(p.Changes, fmt.Sprintf("%s signs people in through its own provider. Add %s%s to that provider's redirect addresses.",
			last.Name, p.AddressAfter, PathCallback))
	}
	if p.AddressNow != "" {
		p.Changes = append(p.Changes, "People signed in on the old address sign in again on the new one.")
	}
	return p
}

// check refuses a name the application cannot be given.
func (r *Renamer) check(ctx context.Context, a *application.Application, to string) error {
	if to == a.Name {
		return &appsvc.RefusedError{Msg: fmt.Sprintf("the application is already named %s", to)}
	}
	if err := application.CheckNewName(to); err != nil {
		return &appsvc.RefusedError{Msg: err.Error()}
	}
	holder, err := r.Store.Holder(ctx, to)
	if err != nil {
		return err //nolint:wrapcheck // the store names it
	}
	return taken(holder, to, r.origin(to))
}

func (r *Renamer) origin(name string) string {
	if r.PageOrigin == nil {
		return ""
	}
	return r.PageOrigin(name)
}

// taken is the refusal of a name an application or a site holds, nil for a
// free one.
func taken(holder, name, origin string) error {
	switch holder {
	case "application":
		return fmt.Errorf("an application named %s exists: %w", name, application.ErrNameTaken)
	case "site":
		at := ""
		if origin != "" {
			at = ": both answer at " + strings.TrimPrefix(strings.TrimPrefix(origin, "https://"), "http://")
		}
		return fmt.Errorf("a site named %s exists, and a site and an application can't share a name%s: %w", name, at, application.ErrNameTaken)
	}
	return nil
}

// frontPage is what the address's front page serves after the rename: the
// endpoint named for the application, which is the new name's.
func (r *Renamer) frontPage(ctx context.Context, a *application.Application, to string) []string {
	oldHere, newHere := r.ownEndpoint(ctx, a, a.Name), r.ownEndpoint(ctx, a, to)
	switch {
	case oldHere && newHere:
		return []string{fmt.Sprintf("The new address's front page serves the endpoint named %s instead of %s. The endpoint %s keeps answering at /endpoints/%s/.",
			to, a.Name, a.Name, a.Name)}
	case oldHere:
		return []string{fmt.Sprintf("The new address's front page serves the endpoint named %s, and there is none. The endpoint %s keeps answering at /endpoints/%s/.",
			to, a.Name, a.Name)}
	case newHere:
		return []string{fmt.Sprintf("The new address's front page serves the endpoint named %s.", to)}
	}
	return nil
}

// ownEndpoint reports whether an endpoint of that name is one of the
// application's own: its script is a part of it.
func (r *Renamer) ownEndpoint(ctx context.Context, a *application.Application, name string) bool {
	if r.EndpointScript == nil {
		return false
	}
	scriptID, ok := r.EndpointScript(ctx, name)
	return ok && slices.ContainsFunc(a.Parts, func(p application.Part) bool { return p.Kind == application.KindScript && p.ID == scriptID })
}

// namedBy is the site parts whose served release's _application file names
// the application.
func (r *Renamer) namedBy(ctx context.Context, a *application.Application) []string {
	if r.Contracts == nil {
		return nil
	}
	var out []string
	for _, p := range a.Parts {
		name, env, ok := application.ParseSitePartID(p.ID)
		if p.Kind != application.KindSite || !ok {
			continue
		}
		if _, c, err := r.Contracts.ServedContract(ctx, name, env); err == nil && c.For(a.Name) {
			out = append(out, p.ID)
		}
	}
	return out
}

// unchanged is what a rename leaves as it is that a reader may expect it to
// change.
func unchanged(name string) []string {
	return []string{
		fmt.Sprintf("A bundle exported before the rename imports as a new application named %s.", name),
		fmt.Sprintf("Descriptions, knowledge pages, prompts and code that mention %s aren't changed.", name),
	}
}

// waits reports whether actor's rename of a waits on a person: an agent's,
// of an application with an environment only people release into.
func waits(actor application.Actor, a *application.Application) bool {
	return actor.Agent && slices.ContainsFunc(a.Environments, func(e application.Environment) bool { return e.WhoMayRelease == releasepolicy.People })
}

// Rename renames ref to to for actor. decided is the key of the rename the
// person accepted in their client, "" for none. An agent's rename that waits
// on a person answers a *WaitingError until the person accepts it or a
// request for it is approved.
func (r *Renamer) Rename(ctx context.Context, actor application.Actor, ref, to, decided string) (*Result, error) {
	a, err := r.editable(ctx, actor, ref)
	if err != nil {
		return nil, err
	}
	to = strings.TrimSpace(to)
	p := r.describe(ctx, actor, a, to)
	if err := r.check(ctx, a, to); err != nil {
		return nil, err
	}
	if err := r.decided(ctx, a, p, decided); err != nil {
		return nil, err
	}
	if err := r.Store.Rename(ctx, a.ID, a.Name, to); err != nil {
		if errors.Is(err, application.ErrNameTaken) {
			holder, _ := r.Store.Holder(ctx, to)
			if refusal := taken(holder, to, r.origin(to)); refusal != nil {
				return nil, refusal
			}
		}
		return nil, err //nolint:wrapcheck // the store's errors are read by identity
	}
	r.record(ctx, actor, a, to)
	renamed, err := r.Apps.Find(ctx, a.ID)
	if err != nil {
		return nil, err //nolint:wrapcheck // the store's errors are read by identity
	}
	return &Result{Application: renamed, RenamedFrom: a.Name, Changes: p.Changes}, nil
}

// decided answers whether a rename that waits on a person may go ahead: the
// person accepted it in their client, or a request for exactly it is
// approved; otherwise the *WaitingError the person is asked with.
func (r *Renamer) decided(ctx context.Context, a *application.Application, p *Preview, decided string) error {
	if !p.WaitsOnPerson {
		return nil
	}
	m := Move{AppID: a.ID, From: a.Name, To: p.To, Stamp: approval.RenameStamp(a.ID, a.Name, p.To, a.UpdatedAt), Changes: p.Changes}
	if decided == m.Key() || (r.Approvals != nil && r.Approvals.RenameApproved(ctx, approval.PurposeApplicationRename, a.ID, m.Stamp)) {
		return nil
	}
	return &WaitingError{Move: m}
}

// RequestRename files the request a person decides an agent's rename by, in
// the portal's Approvals, when the agent's client cannot ask them, with the
// agent's reason.
func (r *Renamer) RequestRename(ctx context.Context, actor application.Actor, m Move, reason string) (*approval.Request, error) {
	if r.Approvals == nil {
		return nil, &appsvc.RefusedError{Msg: "this deployment keeps no approvals, so an agent's rename of this application is made by a person in the portal"}
	}
	persona := ""
	if r.PersonaOf != nil {
		persona = r.PersonaOf(actor.Roles)
	}
	req, err := r.Approvals.SubmitRename(ctx, approval.Actor{Email: actor.Email, Admin: actor.Admin, Persona: persona, Agent: actor.Agent, Roles: actor.Roles},
		approval.SubmitRename{Purpose: approval.PurposeApplicationRename, SubjectID: m.AppID, From: m.From, To: m.To, Stamp: m.Stamp, Reason: reason})
	if err != nil {
		return nil, err //nolint:wrapcheck // the queue's refusal
	}
	return req, nil
}

// record audits a rename carried out: who made it, the old name and the new
// (#2875). Best-effort: a failed write leaves the rename made.
func (r *Renamer) record(ctx context.Context, actor application.Actor, a *application.Application, to string) {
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
		ID: audit.NewEventID(), Timestamp: now().UTC(), ToolName: "manage_application", Source: source, Transport: "http",
		Authorized: true, Success: true, UserID: actor.Email, UserEmail: actor.Email,
		Parameters: map[string]any{"command": "update", "application": a.Name, "application_id": a.ID, "renamed_from": a.Name, "rename_to": to},
	})
}

// Move is an agent's rename as the person is asked about it.
type Move struct {
	AppID, From, To string
	// Stamp is approval.RenameStamp of the rename.
	Stamp   string
	Changes []string
}

// KeyPrefix is what every application rename's key starts with.
const KeyPrefix = "app_rename:"

// Key names the rename exactly.
func (m Move) Key() string { return KeyPrefix + m.Stamp }

// Question is what the person is asked.
func (m Move) Question() string {
	parts := append([]string{fmt.Sprintf("An agent asks to rename application %s to %s.", m.From, m.To)}, m.Changes...)
	return strings.Join(append(parts, "Accept to rename it now."), " ")
}

// WaitingError is an agent's rename that waits on the person.
type WaitingError struct{ Move Move }

func (e *WaitingError) Error() string { return "APPROVAL_REQUIRED: " + e.Move.Question() }

// Waiting is the move, which is how internal/persondecide asks the person.
func (e *WaitingError) Waiting() persondecide.Move { return e.Move }

func joinAnd(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}

func plural(n int) string {
	if n == 1 {
		return "s"
	}
	return ""
}
