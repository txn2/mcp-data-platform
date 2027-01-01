package appsvc

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appgate"
	"github.com/txn2/mcp-data-platform/internal/application/appschema"
)

// Environments (#2696): a release lands in an application's first
// environment, a promote copies an environment's release to the next, and a
// rollback moves one environment back. The last environment is what
// /endpoints/<name> and every handler naming no environment run. Each
// environment runs in a schema of its own (envschema.go, #2709): a release
// applies the migrations to the first environment's schema, a promote to the
// target's, and a rollback reverts them in a schema only its environment
// runs in.

// errNoEnvironments is an environment operation on a deployment wired with
// no environment store.
var errNoEnvironments = errors.New("this deployment keeps no application environments")

// releaseOf is release number of the application, an empty one for 0.
func (s *Service) releaseOf(ctx context.Context, a *application.Application, number int) (*application.Release, error) {
	if number == 0 {
		return &application.Release{Pins: []application.Pin{}}, nil
	}
	return s.Store.Release(ctx, a.ID, number)
}

func (s *Service) envStore() (application.EnvironmentStore, error) {
	if s.Environments == nil {
		return nil, errNoEnvironments
	}
	return s.Environments, nil
}

// Promoted is what a promote did.
type Promoted struct {
	From    string `json:"from" example:"dev"`
	To      string `json:"to" example:"prod"`
	Release int    `json:"release" example:"8"`
	// Replaced is the release the target ran before, 0 for none.
	Replaced int `json:"replaced" example:"6"`
	// Applied is the migrations the promote applied to the target's schema
	// (#2709), [] for none.
	Applied []int `json:"applied"`
	// DecidedBy is how a person let the promote go ahead (#2968, #3753),
	// empty when no decision was needed.
	DecidedBy string `json:"decided_by,omitempty"`
}

// Promote makes the environment after from run from's release. Where that one
// runs already it is not moved, and what a promotion does beside moving it is
// done again: migrations of the release that are missing there, the grants of
// its run role, and its sites (#3584).
// looked is the release the actor looked at there: another one is a
// basedon.NewerError and moves nothing, and 0 does not say. The owner of the
// application promotes out of the first environment what an administrator
// approved, and is answered a *MoveWaitingError until then (#3753).
func (s *Service) Promote(ctx context.Context, actor application.Actor, ref, from string, looked int) (*Promoted, error) {
	store, err := s.envStore()
	if err != nil {
		return nil, err
	}
	var a *application.Application
	ctx, done, err := s.heldFor(ctx, ref, &a, MayPromote(actor, from))
	if err != nil {
		return nil, err
	}
	defer done()
	p, err := s.promotable(ctx, actor, a, from, looked)
	if err != nil {
		return nil, err
	}
	leave, err := s.gate().Promote(ctx, actor, a, p)
	if err != nil {
		return nil, err
	}
	dst, rel := p.To, p.Release
	out := &Promoted{From: p.From.Name, To: dst.Name, Release: rel.Number, Replaced: dst.Release, Applied: []int{}, DecidedBy: leave.By}
	// The target's schema applies what the release recorded before the
	// environment moves (#2709); a migration that fails there refuses the
	// promote and leaves the target as it was.
	if a.Schema != "" {
		applied, err := s.applyToEnvironment(ctx, leave, a, dst, rel.MigrationVersion)
		if err != nil {
			return nil, fmt.Errorf("nothing was promoted: %w", err)
		}
		out.Applied = applied.Versions
	}
	move := application.Move{Environment: dst.Name, Number: rel.Number, Expect: dst.Release, By: actor.Email, Action: application.MovePromote, From: p.RunsIn(), Spend: leave.Spend}
	ctx = context.WithoutCancel(ctx) // what it applied is recorded when its caller has gone
	if err := s.setRelease(ctx, store, a.ID, move); err != nil {
		return nil, application.Unrecorded(err, out.Applied, "were applied")
	}
	if s.MoveApprovals != nil && move.Number != move.Expect {
		s.MoveApprovals.SettleMove(ctx, actor.Email, a.ID, dst.Name, rel.Number)
	}
	// The site parts calling the target move with it (#2709), to the site
	// release the source ran this release with.
	if err := s.applySitePins(ctx, actor, application.PinsCalling(a, rel.Pins, dst.Name), promoteAgain(rel.Number, dst.Name)); err != nil {
		return nil, err
	}
	return out, nil
}

// MayPromote refuses a promotion from env to anyone who may neither make it
// nor ask for it.
func MayPromote(actor application.Actor, env string) func(*application.Application) error {
	return func(a *application.Application) error {
		_, i, err := application.EnvironmentOf(a, env)
		if err != nil {
			return err
		}
		_, err = application.AsksToPromote(a, actor, i)
		return err
	}
}

// promotable is where a promotion of from's release goes and the release,
// refused when it is not the one that was looked at. The owner may still
// promote a release that was approved and that from runs no more. An agent is
// refused what runs there already where only people release, and so is the
// owner: nothing moves, so there is nothing to ask a person.
func (s *Service) promotable(ctx context.Context, actor application.Actor, a *application.Application, from string, looked int) (appgate.Promotion, error) {
	src, dst, err := application.Promotion(a, from)
	if err != nil {
		return appgate.Promotion{}, err
	}
	_, i, _ := a.EnvironmentNamed(src.Name)
	asks, err := application.AsksToPromote(a, actor, i)
	if err != nil {
		return appgate.Promotion{}, err
	}
	p := appgate.Promotion{From: src, To: dst, Asks: asks}
	if s.approvedEarlier(ctx, a, p, looked) {
		p.Release, err = s.releaseReadable(ctx, a, looked)
		return p, err
	}
	if p.Release, err = s.releaseReadable(ctx, a, src.Release); err != nil {
		return appgate.Promotion{}, err
	}
	if err := application.Looked(src.Name, looked, *p.Release); err != nil {
		return appgate.Promotion{}, err
	}
	if src.Release == dst.Release && (asks || appgate.OnlyPeople(actor, a, dst) != nil) {
		return appgate.Promotion{}, refused("%s already runs release %d; an administrator promotes it again to apply a migration or move a site that is left", dst.Name, dst.Release)
	}
	return p, nil
}

// approvedEarlier reports whether the release the owner looked at was approved
// and is not used yet, though the environment it comes from runs another one
// now.
func (s *Service) approvedEarlier(ctx context.Context, a *application.Application, p appgate.Promotion, looked int) bool {
	return p.Asks && looked != 0 && looked != p.From.Release && s.gate().Earlier(ctx, a, p, looked) != nil
}

// held reads *a again once nothing else moves it (#3584): what the caller
// decides from it stays true until done gives it back. The work of the move
// runs on the context returned.
func (s *Service) held(ctx context.Context, a **application.Application) (_ context.Context, done func(), err error) {
	done = func() {}
	id := (*a).ID
	if s.Moves != nil {
		if ctx, done, err = s.Moves.Hold(ctx, id); err != nil {
			return nil, nil, err
		}
	}
	now, err := s.Store.Get(ctx, id)
	if err != nil {
		done()
		return nil, nil, err
	}
	*a = now
	return ctx, done, nil
}

// HoldMove holds the application for a move of several steps, an import's;
// each step that moves it is part of the same move.
func (s *Service) HoldMove(ctx context.Context, applicationID string) (held context.Context, done func(), err error) {
	if s.Moves == nil {
		return ctx, func() {}, nil
	}
	return s.Moves.Hold(ctx, applicationID)
}

// stillHeld is the refusal of a move whose hold ended while it ran.
func (s *Service) stillHeld(ctx context.Context) error {
	if s.Moves == nil {
		return nil
	}
	return s.Moves.StillHeld(ctx)
}

// setRelease records m while its move still holds the application. One that
// goes where the environment is already moves nothing and is not recorded.
func (s *Service) setRelease(ctx context.Context, store application.EnvironmentStore, applicationID string, m application.Move) error {
	if err := s.stillHeld(ctx); err != nil || m.Number == m.Expect {
		return err
	}
	return store.SetEnvironmentRelease(ctx, applicationID, m)
}

// recordRelease is setRelease for a move that is recorded as a release.
func (s *Service) recordRelease(ctx context.Context, applicationID string, r application.Recorded) (*application.Release, error) {
	if err := s.stillHeld(ctx); err != nil {
		return nil, err
	}
	return s.Store.Record(ctx, applicationID, r)
}

// notRolledBack is why a rollback stopped at the migrations.
func notRolledBack(err error) error {
	if back, ok := errors.AsType[*appschema.BackError](err); ok && len(back.Reverted) > 0 {
		return err
	}
	return fmt.Errorf("nothing was rolled back: %w", err)
}

// releaseReadable is release number, refused when its pins can no longer be
// read.
func (s *Service) releaseReadable(ctx context.Context, a *application.Application, number int) (*application.Release, error) {
	rel, err := s.Store.Release(ctx, a.ID, number)
	if err != nil {
		return nil, err
	}
	if err := s.pinsReadable(ctx, "promoted", rel.Pins); err != nil {
		return nil, err
	}
	return rel, nil
}

// RollbackIn moves one environment back to an earlier release: to, or the
// release before the one it runs when to is 0. In the last environment it is
// recorded as a release; in any other it points the environment at the
// earlier release and records nothing new.
func (s *Service) RollbackIn(ctx context.Context, actor application.Actor, ref, env string, to int) (*application.Release, error) {
	return s.RollbackShown(ctx, actor, ref, env, application.Back{To: to})
}

// Rollback is RollbackIn of the last environment, or of an application that
// has none.
func (s *Service) Rollback(ctx context.Context, actor application.Actor, ref string, to int) (*application.Release, error) {
	return s.RollbackIn(ctx, actor, ref, "", to)
}

// RollbackShown is RollbackIn of what a person was shown: nothing is rolled
// back when the environment runs another release now, or when it would take
// back a migration that was not shown (#3584).
func (s *Service) RollbackShown(ctx context.Context, actor application.Actor, ref, env string, back application.Back) (*application.Release, error) {
	var a *application.Application
	ctx, done, err := s.heldFor(ctx, ref, &a, MayRollBack(actor, env))
	if err != nil {
		return nil, err
	}
	defer done()
	if made, err := s.rollbacks().Asked(ctx, a, env, back); err != nil {
		return nil, err
	} else if made > 0 {
		return s.Store.Release(ctx, a.ID, made)
	}
	e, target, err := s.rollbacks().Place(ctx, a, env, back.To)
	if err != nil {
		return nil, err
	}
	decidedBy, err := s.gateBack(ctx, actor, a, e, target)
	if err != nil {
		return nil, err
	}
	back.To = target.Number // what was decided is what is done
	if application.LastOrOnly(a, env) {
		return s.rollbackLast(ctx, actor, a, back, decidedBy)
	}
	out, err := s.pointAt(ctx, actor, a, e, back)
	if err != nil {
		return nil, err
	}
	// A rollback in another environment records no release; the answer
	// says how the person decided it.
	moved := *out
	moved.Changes.DecidedBy = decidedBy
	return &moved, nil
}

// gateBack is the gate of a rollback of e to target; an application without
// environments has none.
func (s *Service) gateBack(ctx context.Context, actor application.Actor, a *application.Application, e *application.Environment, target *application.Release) (string, error) {
	if e == nil {
		return "", nil
	}
	return s.gate().Pass(ctx, actor, a, e, Move{Action: MoveRollback, Release: target.Number, Name: target.Note})
}

// rollbacks is what decides where a rollback goes.
func (s *Service) rollbacks() application.Rollbacks {
	r := application.Rollbacks{Read: s.Store.Release}
	if s.Environments != nil {
		r.Last = s.Environments.LastRollback
	}
	return r
}

// pointAt makes e run release back.To, refused when its pins can no longer be
// read.
func (s *Service) pointAt(ctx context.Context, actor application.Actor, a *application.Application, e *application.Environment, back application.Back) (*application.Release, error) {
	target, err := s.Store.Release(ctx, a.ID, back.To)
	if err != nil {
		return nil, err
	}
	if err := s.pinsReadable(ctx, "rolled back", target.Pins); err != nil {
		return nil, err
	}
	store, err := s.envStore()
	if err != nil {
		return nil, err
	}
	current, err := s.releaseOf(ctx, a, e.Release)
	if err != nil {
		return nil, err
	}
	// Only the site parts calling this environment return with it (#2709).
	sites := application.PinsCalling(a, application.RollbackSitePins(a, current, target), e.Name)
	if err := s.mayPin(ctx, actor, sites); err != nil {
		return nil, notRolledBack(err)
	}
	_, i, _ := a.EnvironmentNamed(e.Name)
	reverted, _, err := s.revertEnvironment(ctx, actor, a, i, appschema.Back{To: target.MigrationVersion, Needs: target.MigrationVersion, From: current.MigrationVersion, Shown: back.Reverts})
	if err != nil {
		return nil, notRolledBack(err)
	}
	ctx = context.WithoutCancel(ctx) // what it took back is recorded when its caller has gone
	if err := s.setRelease(ctx, store, a.ID, application.Move{Environment: e.Name, Number: back.To, Expect: e.Release, By: actor.Email, Action: application.MoveRollback}); err != nil {
		return nil, application.Unrecorded(err, reverted.Versions, "were taken back")
	}
	if err := s.applySitePins(ctx, actor, sites, siteBack); err != nil {
		return nil, err
	}
	return target, nil
}

// AddEnvironment adds an environment after the one named after ("" puts it
// first). It runs no release until one is promoted or released to it. An
// application's one environment that was never released is first pinned at
// what it runs (#3244), so a save that now lands in the new environment does
// not reach it. An application's owner adds the first one before it (#3753).
func (s *Service) AddEnvironment(ctx context.Context, actor application.Actor, ref string, e application.Environment, after string) (*application.Application, error) {
	store, err := s.envStore()
	if err != nil {
		return nil, err
	}
	if err := application.CheckEnvironment(e); err != nil {
		return nil, refused("%s", err.Error())
	}
	var a *application.Application
	ctx, done, err := s.heldFor(ctx, ref, &a, func(a *application.Application) error {
		return application.MayAddEnvironment(a, actor, e, after)
	})
	if err != nil {
		return nil, err
	}
	defer done()
	if err := placeFor(a, e.Name, after); err != nil {
		return nil, err
	}
	if err := s.newEnvironmentSchema(ctx, actor, a, &e); err != nil {
		return nil, err
	}
	e.UpdatedBy = actor.Email
	e.FirstPin, err = s.pinWhatRuns(ctx, a, e.Name)
	if err == nil {
		err = s.stillHeld(ctx)
	}
	if err == nil {
		err = store.AddEnvironment(ctx, a.ID, e, after)
	}
	if err != nil {
		if e.Held != nil {
			s.dropRunRole(ctx, a.Connection, e.Schema)
			err = fmt.Errorf("schema %s was built and is left for an administrator to drop: %w", e.Schema, err)
		}
		if errors.Is(err, application.ErrNameTaken) {
			return nil, refused("application %q already has an environment %q", a.Name, e.Name)
		}
		return nil, err
	}
	return s.Find(ctx, a.ID)
}

// placeFor refuses a new environment that has no place after another.
func placeFor(a *application.Application, name, after string) error {
	if after != "" {
		if _, _, err := application.EnvironmentOf(a, after); err != nil {
			return err
		}
		if a.Last().Name == after {
			return refused("%s is application %q's last environment, which /endpoints serves; add the new one before it", after, a.Name)
		}
	}
	if len(a.Environments) >= application.MaxEnvironments {
		return refused("application %q has %d environments, and at most %d are kept", a.Name, len(a.Environments), application.MaxEnvironments)
	}
	if _, _, taken := a.EnvironmentNamed(name); taken {
		return refused("application %q already has an environment %q", a.Name, name)
	}
	return nil
}

// errEnvNeedsAdmin refuses a change to an application's environments by
// someone who is not an administrator.
var errEnvNeedsAdmin = fmt.Errorf("changing an application's environments is for administrators: %w", application.ErrNotAllowed)

// RemoveEnvironment removes an environment other than the last, with its
// variables.
func (s *Service) RemoveEnvironment(ctx context.Context, actor application.Actor, ref, env string) (*application.Application, error) {
	if !actor.Admin {
		return nil, errEnvNeedsAdmin
	}
	store, err := s.envStore()
	if err != nil {
		return nil, err
	}
	a, err := s.Find(ctx, ref)
	if err != nil {
		return nil, err
	}
	ctx, done, err := s.held(ctx, &a)
	if err != nil {
		return nil, err
	}
	defer done()
	removed, _, err := application.EnvironmentOf(a, env)
	if err != nil {
		return nil, err
	}
	if a.Last().Name == env {
		return nil, refused("%s is application %q's last environment, which /endpoints serves, and cannot be removed", env, a.Name)
	}
	if part := application.CallerOf(a, env); part != "" {
		kept := ""
		if schema := application.EnvironmentSchema(a, removed); schema != a.Schema {
			kept = fmt.Sprintf(". Its schema %s is kept until an administrator drops it", schema)
		}
		return nil, refused("%s can't be removed: site part %s calls it. Remove that site part first%s", env, part, kept)
	}
	if err := store.RemoveEnvironment(ctx, a.ID, env); err != nil {
		return nil, err
	}
	s.forgetEnvironmentSchema(ctx, a, removed)
	return s.Find(ctx, a.ID)
}

// SetEnvironmentRules changes who may release into env and whether it runs
// released versions alone (#2938), and moves env off a shared schema onto
// one of its own (#3151). Where only people release, an agent loosens
// neither.
func (s *Service) SetEnvironmentRules(ctx context.Context, actor application.Actor, ref, env string, r application.EnvironmentRules) (*application.Application, error) {
	if !actor.Admin {
		return nil, errEnvNeedsAdmin
	}
	if err := application.CheckRules(r); err != nil {
		return nil, err
	}
	store, err := s.envStore()
	if err != nil {
		return nil, err
	}
	a, err := s.Find(ctx, ref)
	if err != nil {
		return nil, err
	}
	ctx, done, err := s.held(ctx, &a)
	if err != nil {
		return nil, err
	}
	defer done()
	e, _, err := application.EnvironmentOf(a, env)
	if err != nil {
		return nil, err
	}
	// A rule an agent may not loosen is refused before a move, so a call is
	// done whole or not at all.
	if e.Loosens(r) {
		if err := appgate.OnlyPeople(actor, a, e); err != nil {
			return nil, err
		}
	}
	if err := s.applyRules(ctx, actor, store, ruleChange{app: a, env: env, rules: r}); err != nil {
		return nil, err
	}
	return s.Find(ctx, a.ID)
}

// ruleChange is the rules one call sets on one environment of an application.
type ruleChange struct {
	app   *application.Application
	env   string
	rules application.EnvironmentRules
}

// applyRules moves c.env onto its own schema when asked, then records c.rules.
func (s *Service) applyRules(ctx context.Context, actor application.Actor, store application.EnvironmentStore, c ruleChange) error {
	if c.rules.OwnSchema != nil {
		if err := s.moveToOwnSchema(ctx, actor, store, c.app, c.env); err != nil {
			return err
		}
	}
	if c.rules.WhoMayRelease == nil && c.rules.ReleasedOnly == nil {
		return nil
	}
	return store.SetEnvironmentRules(ctx, c.app.ID, c.env, c.rules, actor.Email)
}

// errVarsNotAllowed refuses reading or changing variables to anyone but the
// owner and administrators.
var errVarsNotAllowed = fmt.Errorf("an application's variables are its owner's and administrators': %w", application.ErrNotAllowed)

// Variables is the application's variables, for its owner and
// administrators.
func (s *Service) Variables(ctx context.Context, actor application.Actor, ref string) ([]application.Variable, error) {
	store, err := s.envStore()
	if err != nil {
		return nil, err
	}
	a, err := s.Find(ctx, ref)
	if err != nil {
		return nil, err
	}
	if !a.MayEdit(actor) {
		return nil, errVarsNotAllowed
	}
	return store.Variables(ctx, a.ID)
}

// SetVariable writes NAME=value in env, "" for the application-wide
// default. The next run reads it; no release is needed.
func (s *Service) SetVariable(ctx context.Context, actor application.Actor, ref string, v application.Variable) error {
	store, a, err := s.variableTarget(ctx, actor, ref, v.Environment)
	if err != nil {
		return err
	}
	if err := application.CheckVariable(v); err != nil {
		return refused("%s", err.Error())
	}
	return store.SaveVariable(ctx, a.ID, application.VariableChange{Name: v.Name, Set: map[string]string{v.Environment: v.Value}, By: actor.Email})
}

// DeleteVariable removes NAME from env, "" for the default.
func (s *Service) DeleteVariable(ctx context.Context, actor application.Actor, ref, env, name string) error {
	store, a, err := s.variableTarget(ctx, actor, ref, env)
	if err != nil {
		return err
	}
	return store.SaveVariable(ctx, a.ID, application.VariableChange{Name: name, Remove: []string{env}, By: actor.Email})
}

func (s *Service) variableTarget(ctx context.Context, actor application.Actor, ref, env string) (application.EnvironmentStore, *application.Application, error) {
	store, err := s.envStore()
	if err != nil {
		return nil, nil, err
	}
	a, err := s.Find(ctx, ref)
	if err != nil {
		return nil, nil, err
	}
	if !a.MayEdit(actor) {
		return nil, nil, errVarsNotAllowed
	}
	if env != "" && !slices.ContainsFunc(a.Environments, func(e application.Environment) bool { return e.Name == env }) {
		return nil, nil, refused("application %q has no environment %q; it has %s", a.Name, env, application.EnvironmentNames(a))
	}
	return store, a, nil
}

// approvedLast is appgate.OnlyPeople of what changes what /endpoints serves.
func approvedLast(actor application.Actor, a *application.Application) error {
	if last := a.Last(); last != nil {
		return appgate.OnlyPeople(actor, a, last)
	}
	return nil
}
