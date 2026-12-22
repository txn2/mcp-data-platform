package application

import (
	"context"
	"fmt"
)

// PinnedBy is who the releases the platform makes to hold an environment at
// what it runs are recorded as made by (#3244).
const PinnedBy = "platform"

// firstPinNote says why the platform made a first release when a second
// environment was added.
const firstPinNote = "Made by the platform when environment %s was added, to keep %s running what it ran."

// FirstPinDeps is what pinning reads: the version an environment never
// released runs of a script or an asset part (0 pins nothing), and the
// highest migration its schema applied.
type FirstPinDeps struct {
	Running func(ctx context.Context, p Part) (int, error)
	Applied func(ctx context.Context, a *Application, env *Environment) (int, error)
}

// PinWhatRuns is the first release for a's one environment, never released,
// that pins exactly what it runs now, recorded with environment added in one
// transaction (#3244); needed is false when none is.
// Until then that environment, being the last, ran each script's newest save;
// once another comes before it, a save meant for the first would reach it
// first. The release pins only versions already running there, never a newer
// one, and moves nothing into it, so it is no way past who_may_release. An
// application with several environments, one already released, or no script
// or asset part needs none. Every failure is "nothing was added".
func PinWhatRuns(ctx context.Context, d FirstPinDeps, a *Application, added string) (pin Recorded, needed bool, err error) {
	if len(a.Environments) != 1 || a.Environments[0].Release != 0 {
		return Recorded{}, false, nil
	}
	pins, err := runningPins(ctx, d, a)
	if err != nil || len(pins) == 0 {
		return Recorded{}, false, err
	}
	env := &a.Environments[0]
	migration, err := d.Applied(ctx, a, env)
	if err != nil {
		return Recorded{}, false, fmt.Errorf("nothing was added: reading the migrations %s has applied: %w", env.Name, err)
	}
	return Recorded{
		Release: Release{
			Action: ActionPin, Pins: pins, MigrationVersion: migration,
			Note: fmt.Sprintf(firstPinNote, added, env.Name), CreatedBy: PinnedBy,
		},
		Environment: env.Name,
	}, true, nil
}

// runningPins is each script and asset part at the version it runs now.
func runningPins(ctx context.Context, d FirstPinDeps, a *Application) ([]Pin, error) {
	pins := []Pin{}
	for _, p := range a.Parts {
		if p.Kind != KindScript && p.Kind != KindAsset {
			continue
		}
		version, err := d.Running(ctx, p)
		if err != nil {
			return nil, fmt.Errorf("nothing was added: reading %s %s: %w", p.Kind, p.ID, err)
		}
		if version > 0 {
			pins = append(pins, Pin{Kind: p.Kind, PartID: p.ID, Version: version})
		}
	}
	return pins, nil
}
