package application

import (
	"cmp"
	"context"
	"fmt"
	"strings"
)

// Where a rollback goes, and whether it was made already (#3584).

// ReadRelease reads one release of an application.
type ReadRelease func(ctx context.Context, applicationID string, number int) (*Release, error)

// Before is the release before the one numbered running, 0 for none. A
// rollback runs what the release it restored holds, so the one before it is
// the one before that: going back once more from it must not bring back what
// was just taken away (#3584).
func Before(ctx context.Context, applicationID string, running int, read ReadRelease) (int, error) {
	for running > 0 {
		rel, err := read(ctx, applicationID, running)
		if err != nil {
			return 0, fmt.Errorf("reading release %d: %w", running, err)
		}
		if rel.Restored == 0 || rel.Restored >= running {
			return running - 1, nil
		}
		running = rel.Restored
	}
	return 0, nil
}

// RollbackPlace is the environment a rollback moves and the release it moves
// to: to, or the one before the release it runs.
func RollbackPlace(ctx context.Context, a *Application, env string, to int, read ReadRelease) (*Environment, int, error) {
	e, _, err := EnvironmentOf(a, env)
	if err != nil {
		return nil, 0, err
	}
	if to == 0 {
		if to, err = Before(ctx, a.ID, e.Release, read); err != nil {
			return nil, 0, err
		}
	}
	if to > 0 && to == e.Release {
		return nil, 0, refused("%s runs release %d already", e.Name, to)
	}
	if to <= 0 || to >= e.Release {
		return nil, 0, refused("%s has no earlier release to roll back to (it runs release %d)", e.Name, e.Release)
	}
	return e, to, nil
}

// Rollbacks is what a rollback reads before it moves anything.
type Rollbacks struct {
	Read ReadRelease
	// Last is EnvironmentStore.LastRollback, nil on a deployment that keeps no
	// environments.
	Last func(ctx context.Context, applicationID, name string) (int, error)
}

// Called is a release's note behind its number, on one line and not longer
// than a question can hold.
func Called(note string) string {
	const longest = 80
	r := []rune(strings.Join(strings.Fields(note), " "))
	if len(r) == 0 {
		return ""
	}
	if len(r) > longest {
		r = append(r[:longest], '…')
	}
	return fmt.Sprintf(" (%q)", string(r))
}

// Place is where a rollback of env goes: the environment, nil for an
// application that has none, and the release, to or the one before what runs
// for 0. It is known before a person is asked, who is told the release.
func (r Rollbacks) Place(ctx context.Context, a *Application, env string, to int) (*Environment, *Release, error) {
	if LastOrOnly(a, env) {
		e, _, _ := a.EnvironmentNamed(env)
		rel, err := r.Target(ctx, a, to)
		return e, rel, err
	}
	e, to, err := RollbackPlace(ctx, a, env, to, r.Read)
	if err != nil {
		return nil, nil, err
	}
	rel, err := r.Read(ctx, a.ID, to)
	return e, rel, err
}

// Target is the release a rollback of the last environment, or of an
// application that has none, restores: to, or the one before what runs for 0.
func (r Rollbacks) Target(ctx context.Context, a *Application, to int) (*Release, error) {
	if to == 0 {
		var err error
		if to, err = Before(ctx, a.ID, a.CurrentRelease, r.Read); err != nil {
			return nil, err
		}
	}
	if to <= 0 || to >= a.CurrentRelease {
		return nil, refused("application %q has no earlier release to roll back to (current release %d)", a.Name, a.CurrentRelease)
	}
	return r.Read(ctx, a.ID, to)
}

// Asked keeps a rollback that is asked for twice from going back twice, as
// after a call whose answer was lost. One that names the release it takes back
// is refused when another runs by now. One that names the release to go back to
// is answered with the release that rollback left running, made, else 0. One
// that names neither is refused right after a rollback, where it cannot be told
// from the same call sent again.
func (r Rollbacks) Asked(ctx context.Context, a *Application, env string, back Back) (made int, err error) {
	name, running := env, a.CurrentRelease
	if e, _, ok := a.EnvironmentNamed(env); ok {
		name, running = e.Name, e.Release
	}
	if running == 0 {
		return 0, nil
	}
	now, err := r.Read(ctx, a.ID, running)
	if err != nil {
		return 0, err
	}
	if back.Running != 0 {
		return 0, Looked(cmp.Or(name, a.Name), back.Running, *now)
	}
	restored := now.Restored
	if !LastOrOnly(a, env) {
		if restored, err = r.last(ctx, a, name, running); err != nil {
			return 0, err
		}
	}
	switch {
	case restored == 0:
		return 0, nil
	case back.To == 0:
		return 0, refused("%s was rolled back to release %d last, so nothing was rolled back now: this may be the same request sent again. "+
			"To go back further name the release to go back to (to_release), or the one %s runs now, %d", cmp.Or(name, a.Name), restored, cmp.Or(name, "it"), running)
	case back.To == restored:
		return running, nil
	}
	return 0, nil
}

// last is the release env was rolled back to when that is how it came to run
// running, else 0.
func (r Rollbacks) last(ctx context.Context, a *Application, env string, running int) (int, error) {
	if r.Last == nil {
		return 0, nil
	}
	to, err := r.Last(ctx, a.ID, env)
	if err != nil || to != running {
		return 0, err
	}
	return to, nil
}
