package application

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/releasepolicy"
)

// What the owner of an application may do to what it runs without being an
// administrator (#3753): the first environment of an application that has two
// or more is theirs, and everything after it is an administrator's. Each step
// asks here with the environments it really changes, by their place in the
// record, and not with the name its caller gave.

// MayChange refuses a step that changes what the environments of a at the
// places in changed run, or how they are reached, to anyone it is not for: the
// owner in the first of two or more, and administrators anywhere.
func MayChange(a *Application, actor Actor, changed ...int) error {
	switch {
	case actor.Admin:
		return nil
	case actor.Run:
		return errRun
	case !a.MayEdit(actor):
		return fmt.Errorf("the owner of application %q releases into its first environment and rolls it back when it has two or more; "+
			"everything else it runs is for administrators: %w", a.Name, ErrNotAllowed)
	case len(a.Environments) < 2:
		return fmt.Errorf("people use the one environment of application %q, so releasing into it and rolling it back is for administrators. "+
			"Add an environment before it (manage_application command add_environment, or Add environment on the application's page): "+
			"you release into that one and roll it back yourself: %w", a.Name, ErrNotAllowed)
	}
	for _, i := range changed {
		if i != 0 {
			return fmt.Errorf("environment %s of application %q is for administrators. %s: %w", placeName(a, i), a.Name, OwnersPart(a), ErrNotAllowed)
		}
	}
	return nil
}

// OwnersPart says what the owner of an application with two or more
// environments may do in it.
func OwnersPart(a *Application) string {
	first, next := a.Environments[0].Name, a.Environments[1].Name
	return fmt.Sprintf("Its owner releases into %s and rolls it back, and asks an administrator to put a release into %s by promoting from %s", first, next, first)
}

// errRun refuses an automation what its author may do in person.
var errRun = fmt.Errorf("an automation never releases, and changes no environment; do it from your own session: %w", ErrNotAllowed)

func placeName(a *Application, i int) string {
	if i < 0 || i >= len(a.Environments) {
		return "none"
	}
	return a.Environments[i].Name
}

// AsksToPromote refuses a promotion from the environment at place from to
// anyone who may neither make it nor ask for it. asks is true for the owner,
// whose promotion out of the first environment goes ahead once an
// administrator has approved it.
func AsksToPromote(a *Application, actor Actor, from int) (asks bool, err error) {
	if from == 0 && !actor.Admin && !actor.Run && a.MayEdit(actor) && len(a.Environments) > 1 {
		return true, nil
	}
	return false, MayChange(a, actor, from+1)
}

// MayAddEnvironment refuses a new environment to anyone it is not for: the
// owner may put one before the only one there is, and leaves its rules as they
// are.
func MayAddEnvironment(a *Application, actor Actor, e Environment, after string) error {
	switch {
	case actor.Admin:
		return nil
	case actor.Run:
		return errRun
	case !a.MayEdit(actor):
		return fmt.Errorf("the environments of application %q are for administrators; its owner adds the first one: %w", a.Name, ErrNotAllowed)
	case len(a.Environments) != 1 || after != "":
		return fmt.Errorf("the owner of an application adds an environment before the only one it has. "+
			"Application %q has %s, and further environments are for administrators: %w", a.Name, EnvironmentNames(a), ErrNotAllowed)
	case e.WhoMayRelease == releasepolicy.People || e.ReleasedOnly:
		return fmt.Errorf("the rules of an environment are for administrators; leave out who_may_release and released_only: %w", ErrNotAllowed)
	}
	return nil
}

// Holding reads the application a script is a part of, and its releases.
type Holding interface {
	Owning(ctx context.Context, kind, id string) (*Application, error)
	Release(ctx context.Context, applicationID string, number int) (*Release, error)
}

// MayBind refuses the endpoints of a script to anyone they are not for. An
// endpoint has no environment: it answers in the first, which every release
// goes into, and in each later one whose release holds the script.
func MayBind(ctx context.Context, store Holding, actor Actor, scriptID string) error {
	if actor.Admin {
		return nil
	}
	a, err := store.Owning(ctx, KindScript, scriptID)
	if errors.Is(err, ErrNotFound) {
		return fmt.Errorf("it is in no application, whose owner could bind it while only the first environment runs it: %w", ErrNotAllowed)
	}
	if err != nil {
		return err
	}
	if err := MayChange(a, actor, 0); err != nil {
		return err
	}
	for _, e := range a.Environments[1:] {
		if e.Release == 0 {
			continue
		}
		rel, err := store.Release(ctx, a.ID, e.Release)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(rel.Pins, func(p Pin) bool { return p.Kind == KindScript && p.PartID == scriptID }) {
			return fmt.Errorf("release %d in %s holds it, so its endpoint answers there too and is an administrator's to change: %w", e.Release, e.Name, ErrNotAllowed)
		}
	}
	return nil
}
