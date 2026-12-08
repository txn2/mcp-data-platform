// Package schedulefire decides whether a schedule's fire may run and keeps the
// record of the fires that may not (#2936). The scheduler asks it before it
// creates a run, and a handler's description asks it what the next fire will
// do, so the two cannot disagree.
package schedulefire

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/txn2/mcp-data-platform/internal/application/appenv"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// RefusedError is why a fire does not run. Its text is the platform's own sentence:
// it is stored as the run's error, which everyone signed in reads, so it
// repeats no argument value and no store's error.
type RefusedError struct{ Reason string }

func (r *RefusedError) Error() string { return r.Reason }

// Refused is err's refusal, nil when err is a failure to find out.
func Refused(err error) *RefusedError {
	if r, ok := errors.AsType[*RefusedError](err); ok {
		return r
	}
	return nil
}

func refuse(format string, args ...any) error {
	return &RefusedError{Reason: fmt.Sprintf(format, args...)}
}

// Versions reads one saved version of a script.
type Versions interface {
	GetVersion(ctx context.Context, scriptID string, version int) (*script.Version, error)
}

// Version is the version of sc that runs in env, or a *RefusedError.
func Version(ctx context.Context, envs appenv.Resolver, sc *script.Script, env string) (int, error) {
	if err := script.RefuseRun(sc); err != nil {
		return 0, refuse("%s", err)
	}
	version, err := appenv.RunVersionIn(ctx, envs, sc, env)
	switch {
	case errors.Is(err, appenv.ErrRead):
		return 0, err //nolint:wrapcheck // names what could not be read
	case err != nil:
		return 0, refuse("%s", err)
	}
	return version, nil
}

// Reader is what a fire is resolved from.
type Reader struct {
	Environments appenv.Resolver
	Saved        Versions
}

// Resolve is the version and the parameters sched's fire runs sc with, or a
// *RefusedError.
func (r Reader) Resolve(ctx context.Context, sc *script.Script, sched *script.Schedule, fire time.Time) (*script.Version, map[string]any, error) {
	version, err := Version(ctx, r.Environments, sc, sched.Environment)
	if err != nil {
		return nil, nil, err
	}
	v, err := r.Saved.GetVersion(ctx, sc.ID, version)
	if err != nil {
		return nil, nil, fmt.Errorf("reading the script's version failed: %w", err)
	}
	if v == nil {
		return nil, nil, refuse("version %d of the script, which this schedule runs, is missing from its history", version)
	}
	cronSpec, err := script.ParseCron(sched.CronSpec, sched.Timezone)
	if err != nil {
		return nil, nil, fmt.Errorf("reading the schedule's cadence failed: %w", err)
	}
	params, err := script.BindScheduleParams(v.Params, sched.Params, fire, cronSpec.Location())
	if err != nil {
		return nil, nil, refuse("%s", paramReason(err, version))
	}
	return v, params, nil
}

var namedParam = regexp.MustCompile(`parameter "([A-Za-z0-9_]+)"`)

// paramReason says the schedule's arguments do not fit, naming the parameter
// and never the value, which the binding's own error may quote.
func paramReason(err error, version int) string {
	about := ""
	if m := namedParam.FindStringSubmatch(err.Error()); m != nil {
		about = fmt.Sprintf(" (parameter %q)", m[1])
	}
	return fmt.Sprintf("the schedule's arguments do not fit version %d of the script%s; set the schedule again with arguments that do", version, about)
}
