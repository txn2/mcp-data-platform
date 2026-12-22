package appsvc

import (
	"cmp"
	"context"

	"github.com/txn2/mcp-data-platform/internal/application"
)

// pinWhatRuns is the release that pins an application's only environment,
// never released, at what it runs, recorded with the one added (#3244).
func (s *Service) pinWhatRuns(ctx context.Context, a *application.Application, added string) (*application.Recorded, error) {
	pin, needed, err := application.PinWhatRuns(ctx, application.FirstPinDeps{Running: s.running, Applied: s.applied}, a, added)
	if !needed {
		return nil, err
	}
	return &pin, nil
}

// running is the version of a script or asset part an environment never
// released runs: a script's run version; an asset's released version, else
// its published one, else its newest.
func (s *Service) running(ctx context.Context, p application.Part) (int, error) {
	if p.Kind == application.KindScript {
		sc, err := s.script(ctx, p.ID)
		if err != nil {
			return 0, err
		}
		return sc.RunVersion(), nil
	}
	as, err := s.asset(ctx, p.ID)
	if err != nil {
		return 0, err
	}
	return cmp.Or(as.ReleasedVersion, as.PublishedVersion, as.CurrentVersion), nil
}

// applied is the highest migration env's schema has applied, 0 with no schema.
func (s *Service) applied(ctx context.Context, a *application.Application, env *application.Environment) (int, error) {
	if a.Schema == "" || s.Schema == nil {
		return 0, nil
	}
	st, err := s.Schema.StateIn(ctx, schemaTarget(a, env))
	if err != nil {
		return 0, err
	}
	return st.Applied, nil
}
