// Package threadreach decides who can open a feedback thread's target (#2512):
// the caller of a thread route, and a person a message names or a thread
// involves. Both questions are answered by the one decision here, made with
// the portal's authorization core (internal/portal/access), so the people a
// mention reaches and a reply notifies are exactly the people the target's
// read admits -- by ownership, an email share, a persona share or a collection
// share, or by reading the project a knowledge page belongs to -- and not a
// second, hand-kept list. Administration admits no one to an
// asset or a collection (#3100): the portal's asset and collection pages refuse
// an administrator who holds no grant, so a notify publish gives that person a
// share as it gives anyone else, and a mention or a reply never tells them about
// an item they could not open.
//
// A person named by address is judged as they would be if they signed in now:
// the roles the known-users directory last recorded for them decide their
// persona and whether they administer the platform. An address the directory
// does not hold is judged with no roles, so only a grant addressed to that
// address admits it; a target open to every signed-in person (a knowledge
// page, the general channel, a prompt that is not personal) admits only the
// people the directory holds, so a message can never mail an arbitrary
// address.
package threadreach

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/portal/mention"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// Outcome is what a decision found.
type Outcome int

// Outcomes of a decision.
const (
	// Open admits the person.
	Open Outcome = iota
	// Missing is a target that does not exist or was deleted.
	Missing
	// Denied is a target the person may not open.
	Denied
	// Failed is a check that could not complete.
	Failed
	// Unavailable is a target kind this deployment has no store for.
	Unavailable
	// BadTarget is a target type the decision does not know.
	BadTarget
)

// Directory is the known-users directory a named person's roles are read
// from.
type Directory interface {
	Get(ctx context.Context, email string) (*user.User, error)
}

// PromptReader reads one prompt.
type PromptReader interface {
	GetByID(ctx context.Context, id string) (*prompt.Prompt, error)
}

// Config is what a decision reads.
type Config struct {
	Access         *access.Checker
	Assets         portaldomain.AssetStore
	Collections    portaldomain.CollectionStore
	Prompts        PromptReader
	KnowledgePages knowledgepage.Store
	// Directory holds the roles a named person last signed in with. nil
	// judges every named person with no roles.
	Directory Directory
	// PersonaName resolves roles to the persona a share may be addressed
	// to (#2089). nil resolves none.
	PersonaName func(roles []string) string
}

// Reach answers who can open a thread target.
type Reach struct {
	cfg Config
}

// New returns a Reach over cfg.
func New(cfg Config) *Reach { return &Reach{cfg: cfg} }

// Target type discriminators, as the thread substrate stores them.
const (
	targetAsset         = "asset"
	targetCollection    = "collection"
	targetPrompt        = "prompt"
	targetKnowledgePage = "knowledge_page"
	targetProject       = "project"
	targetStandalone    = "standalone"
)

// Decide reports whether u, who asks for themselves, may open the target: as
// its page does, which an administrator opens without a share (#3626). The
// caller's persona is the one on ctx (portaldomain.WithCallerPersona), as on
// every portal request. known says whether the person is one the platform
// knows: a signed-in caller always is; a named address only when the directory
// holds it.
func (r *Reach) Decide(ctx context.Context, u *access.User, known bool, targetType, targetID string) Outcome {
	if outcome := r.given(ctx, u, known, targetType, targetID); outcome != Denied {
		return outcome
	}
	onAPage := targetType == targetAsset || targetType == targetCollection
	return openIf(onAPage && r.cfg.Access.IsAdmin(u))
}

// given is whether the target is u's own or shared with them. It decides for a
// person somebody else names: a mention, a reply and a publish never take an
// administrator for one of the people an item was shared with (#3100).
func (r *Reach) given(ctx context.Context, u *access.User, known bool, targetType, targetID string) Outcome {
	if r == nil || r.cfg.Access == nil || u == nil {
		return Failed
	}
	switch targetType {
	case targetStandalone:
		return openIf(known)
	case targetAsset:
		return r.asset(ctx, u, targetID)
	case targetCollection:
		return r.collection(ctx, u, targetID)
	case targetPrompt:
		return r.prompt(ctx, u, known, targetID)
	case targetKnowledgePage:
		return r.knowledgePage(ctx, known, targetID)
	case targetProject:
		return project(ctx, known, targetID)
	default:
		return BadTarget
	}
}

func openIf(ok bool) Outcome {
	if ok {
		return Open
	}
	return Denied
}

func (r *Reach) asset(ctx context.Context, u *access.User, id string) Outcome {
	if r.cfg.Assets == nil {
		return Unavailable
	}
	asset, err := r.cfg.Assets.Get(ctx, id)
	if err != nil || asset == nil || asset.DeletedAt != nil {
		return Missing
	}
	granted, err := r.cfg.Access.AssetGiven(ctx, id, asset, u)
	if err != nil {
		return Failed
	}
	return openIf(granted)
}

func (r *Reach) collection(ctx context.Context, u *access.User, id string) Outcome {
	if r.cfg.Collections == nil {
		return Unavailable
	}
	coll, err := r.cfg.Collections.Get(ctx, id)
	if err != nil || coll == nil || coll.DeletedAt != nil {
		return Missing
	}
	owner := coll.OwnerID == u.UserID ||
		(u.Email != "" && strings.EqualFold(coll.OwnerEmail, u.Email))
	return openIf(owner || r.cfg.Access.CollectionSharePermission(ctx, id, u) != "")
}

func (r *Reach) prompt(ctx context.Context, u *access.User, known bool, id string) Outcome {
	if r.cfg.Prompts == nil {
		return Unavailable
	}
	pr, err := r.cfg.Prompts.GetByID(ctx, id)
	if err != nil || pr == nil {
		return Missing
	}
	// A prompt that is not personal is open to every signed-in person.
	if pr.Scope != prompt.ScopePersonal && !known {
		return Denied
	}
	return openIf(r.cfg.Access.CanViewPrompt(ctx, u, pr))
}

func (r *Reach) knowledgePage(ctx context.Context, known bool, id string) Outcome {
	if r.cfg.KnowledgePages == nil {
		return Unavailable
	}
	// Asked first: a page of a project that could not be read looks missing.
	if knowledgepage.Projects(ctx).Err != nil {
		return Failed
	}
	page, err := r.cfg.KnowledgePages.Get(ctx, id)
	switch {
	case errors.Is(err, knowledgepage.ErrNotFound), err == nil && (page == nil || page.DeletedAt != nil):
		return Missing
	case err != nil:
		return Failed
	}
	return openIf(known)
}

// project is the topics of a project, for whoever reads the project's own
// pages (#3597): its team, with those who are on one above it, and
// administrators. To anybody else it is not there, as a page of it is not.
func project(ctx context.Context, known bool, id string) Outcome {
	p := knowledgepage.Projects(ctx)
	if p.Err != nil {
		return Failed
	}
	if known && id != "" && (p.All || slices.Contains(p.Projects, id)) {
		return Open
	}
	return Missing
}

// person is a named address judged as the person it belongs to: the roles the
// directory last recorded for it, and the persona they resolve to.
type person struct {
	User    *access.User
	Persona string
	Known   bool
}

// personIDPrefix marks the user id a named person is judged under. A share
// addressed by user id names an identity provider's subject, which the
// directory does not record; the prefix keeps that id from matching an empty
// one, so only the address, the persona and the roles decide.
const personIDPrefix = "threadreach:"

// personOf builds the person an address belongs to.
func (r *Reach) personOf(ctx context.Context, email string) person {
	email = strings.ToLower(strings.TrimSpace(email))
	return r.lookup(ctx, personIDPrefix+email, email)
}

// lookup builds the person recorded under userID and email, with the roles
// the directory last recorded for the address, and none when it was not read.
func (r *Reach) lookup(ctx context.Context, userID, email string) person {
	p, _ := r.read(ctx, userID, email)
	return p
}

// read is lookup with the error of a directory that was not read, which says
// nothing about the person.
func (r *Reach) read(ctx context.Context, userID, email string) (person, error) {
	p := person{User: &access.User{UserID: userID, Email: email}}
	if r.cfg.Directory == nil || email == "" {
		return p, nil
	}
	u, err := r.cfg.Directory.Get(ctx, email)
	switch {
	case errors.Is(err, user.ErrNotFound), err == nil && u == nil:
		return p, nil
	case err != nil:
		return p, fmt.Errorf("reading the person an address belongs to: %w", err)
	}
	p.Known = true
	p.User.Roles = u.Roles
	if r.cfg.PersonaName != nil {
		p.Persona = r.cfg.PersonaName(u.Roles)
	}
	return p, nil
}

// Person is the principal a record's owner is judged as -- the owner id and
// address it records, with the roles the directory last recorded for the
// address, none when it holds no record -- and the persona those roles
// resolve to. The collection item sweep (#2752) judges a collection's owner
// by it, as a mention judges a named person.
func (r *Reach) Person(ctx context.Context, userID, email string) (u *access.User, persona string) {
	p := r.lookup(ctx, userID, strings.ToLower(strings.TrimSpace(email)))
	return p.User, p.Persona
}

// KnownPerson is Person for an address the directory holds a record of, and
// nil for one it does not: an API key's identity, or an address that has
// never signed in. The notification link guard (#2907) leaves such a
// recipient's link as written, since the portal still decides when it is
// opened.
func (r *Reach) KnownPerson(ctx context.Context, userID, email string) (u *access.User, persona string) {
	p := r.lookup(ctx, userID, strings.ToLower(strings.TrimSpace(email)))
	if !p.Known {
		return nil, ""
	}
	return p.User, p.Persona
}

// PersonaName is the persona roles resolve to, "" with no resolver.
func (r *Reach) PersonaName(roles []string) string {
	if r.cfg.PersonaName == nil {
		return ""
	}
	return r.cfg.PersonaName(roles)
}

// Access is the authorization core the decisions are made with.
func (r *Reach) Access() *access.Checker { return r.cfg.Access }

// CanOpen reports whether the person at an address can open the target now,
// because it is theirs or shared with them.
func (r *Reach) CanOpen(ctx context.Context, email, targetType, targetID string) bool {
	if r == nil || strings.TrimSpace(email) == "" {
		return false
	}
	p := r.personOf(ctx, email)
	return r.given(asPerson(ctx, p), p.User, p.Known, targetType, targetID) == Open
}

// StillOpens is CanOpen for something that is told to a person or kept from
// them for good by the answer: the error is a check that could not complete,
// which is no answer.
func (r *Reach) StillOpens(ctx context.Context, email, targetType, targetID string) (bool, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if r == nil || email == "" {
		return false, nil
	}
	p, err := r.read(ctx, personIDPrefix+email, email)
	if err != nil {
		return false, err
	}
	outcome := r.given(asPerson(ctx, p), p.User, p.Known, targetType, targetID)
	if outcome == Failed {
		return false, errUndecided
	}
	return outcome == Open, nil
}

// asPerson is ctx with p as its caller. A knowledge page's store takes who is
// reading from the context, and the context a mention or a reply is judged on
// is its author's, or nobody's when a delivery runs in the background.
func asPerson(ctx context.Context, p person) context.Context {
	ctx = middleware.WithPlatformContext(ctx, nil)
	ctx = access.ContextWithUser(ctx, p.User)
	return portaldomain.WithCallerPersona(ctx, p.Persona)
}

// CallerOpens reports whether the signed-in caller on ctx can open the target.
// They are who they signed in as, so a directory that holds no record of them
// yet refuses them nothing. The error is a check that could not complete.
func (r *Reach) CallerOpens(ctx context.Context, targetType, targetID string) (bool, error) {
	outcome := r.Decide(ctx, access.GetUser(ctx), true, targetType, targetID)
	if outcome == Failed {
		return false, errUndecided
	}
	return outcome == Open, nil
}

var errUndecided = errors.New("checking who can open the target did not complete")

// Filter returns the addresses that can open the target, in their order.
func (r *Reach) Filter(ctx context.Context, targetType, targetID string, emails []string) []string {
	out := make([]string, 0, len(emails))
	for _, e := range emails {
		if r.CanOpen(ctx, e, targetType, targetID) {
			out = append(out, e)
		}
	}
	return out
}

// Eligible implements mention.Gate: a named address may be mentioned when
// its person can open the target.
func (r *Reach) Eligible(ctx context.Context, t mention.Target, emails []string) ([]string, error) {
	return r.Filter(ctx, t.Type, t.ID, emails), nil
}

var _ mention.Gate = (*Reach)(nil)
