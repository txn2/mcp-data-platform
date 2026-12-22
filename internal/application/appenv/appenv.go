// Package appenv is how a run finds the application environment it executes
// in (#2696): the version that environment's release pins and its variables.
package appenv

import (
	"context"
	"errors"
	"fmt"

	"github.com/txn2/mcp-data-platform/pkg/script"
)

// First names the environment a draft runs in (#2709): the application's
// first, where its releases land, so a draft of a part reads and writes the
// first environment's schema and never the last's. No environment's name can
// be it.
const First = "\x00first"

// ErrNoEnvironment is an environment the application does not have.
var ErrNoEnvironment = errors.New("the application has no such environment")

// Script is what a run of a script in an environment executes
// with (#2696): the version the environment's release pins (0 when it pins
// none), the environment's name, and its variables. OK is false for a script
// no application holds, which runs as it always has.
type Script struct {
	OK          bool
	Environment string
	Version     int
	Variables   map[string]string
	// Last is true when Environment is the application's last, which runs
	// what "" does: the script's released version (#2709).
	Last bool
	// Single is true when the application has this one environment, which
	// runs each save at once until it is released (#3244).
	Single bool
	// ReleasedOnly is true when only what the environment's release pins runs
	// there (#2938).
	ReleasedOnly bool
}

// ErrNotReleased is a version an environment that runs released versions
// alone does not run: its release does not hold it.
var ErrNotReleased = errors.New("not in the environment's release")

// Admit refuses version in an environment that runs released versions alone when the
// environment's release pins none, or an earlier one. An earlier version than
// the pinned one is admitted: a run queued before a promote, and the version
// approved for callers with no session.
func (s *Script) Admit(version int) error {
	if !s.OK || !s.ReleasedOnly || (s.Version > 0 && version <= s.Version) {
		return nil
	}
	return s.notReleased()
}

func (s *Script) notReleased() error {
	return fmt.Errorf("%w: environment %s runs released versions only and its release holds no such version of the script; "+
		"release the application and promote it there", ErrNotReleased, s.Environment)
}

// ErrRead is an environment that could not be read, which is no refusal to run
// in it: the next read may answer.
var ErrRead = errors.New("reading the application's environment failed")

// Resolver resolves a script's environment ("" for the last).
type Resolver interface {
	ForScript(ctx context.Context, scriptID, env string) (*Script, error)
}

// DraftResolver resolves the environment a draft runs in (#3068): the first
// one (First) of the application holding its script, or of the application it
// names when the script is not yet a part of one.
type DraftResolver interface {
	Resolver
	// ForApplication is an environment of an application: its name and its
	// variables, with no script version. ErrNoEnvironment when it has none
	// by that name.
	ForApplication(ctx context.Context, applicationID, env string) (*Script, error)
}

// ForDraft is the environment a draft of scriptID runs in and its variables:
// the first of the application it names, else of the one holding the script.
// A draft outside any application, and one in an application with no
// environments, runs in none.
func ForDraft(ctx context.Context, r DraftResolver, scriptID, applicationID string) (name string, vars map[string]string, err error) {
	var res *Script
	switch {
	case r == nil || (scriptID == "" && applicationID == ""):
		return "", nil, nil
	case applicationID != "":
		res, err = r.ForApplication(ctx, applicationID, First)
	default:
		res, err = r.ForScript(ctx, scriptID, First)
	}
	if errors.Is(err, ErrNoEnvironment) {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, fmt.Errorf("%w: %w", ErrRead, err) //nolint:revive // begins with the error it wraps
	}
	if !res.OK {
		return "", nil, nil
	}
	return res.Environment, res.Variables, nil
}

// RunVersionIn is the version a run of sc in env executes. An application's
// only environment, named "" or by name, runs the script's released version or
// else its newest, unless it runs released versions alone. Once an application
// has several, every environment, the last included, runs the version its
// release pins (#3244): a save reaches none of them until a release holds it.
// Refused when sc belongs to no application, the application has no such
// environment, or its release pins no version of sc.
func RunVersionIn(ctx context.Context, r Resolver, sc *script.Script, env string) (int, error) {
	if r == nil {
		if env == "" {
			return sc.RunVersion(), nil
		}
		return 0, fmt.Errorf("environment %q: this deployment keeps no application environments", env)
	}
	res, err := r.ForScript(ctx, sc.ID, env)
	if env == "" && (errors.Is(err, ErrNoEnvironment) || (err == nil && !res.OK)) {
		return sc.RunVersion(), nil
	}
	if errors.Is(err, ErrNoEnvironment) {
		return 0, fmt.Errorf("the application holding script %s has no environment %q", sc.Name, env)
	}
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrRead, err) //nolint:revive // begins with the error it wraps
	}
	if !res.OK {
		return 0, fmt.Errorf("script %s belongs to no application, so it has no environment %q", sc.Name, env)
	}
	return res.runVersion(sc)
}

// runVersion is the version of sc that runs in the resolved environment.
func (s *Script) runVersion(sc *script.Script) (int, error) {
	switch {
	case s.ReleasedOnly && s.Version == 0:
		return 0, fmt.Errorf("script %s does not run: %w", sc.Name, s.notReleased())
	case s.Last && s.Single && !s.ReleasedOnly:
		return sc.RunVersion(), nil
	case s.Version == 0 && s.Last:
		return 0, fmt.Errorf("script %s runs in %s, the application's last environment, once a release holds it; "+
			"release the application and promote it to %s", sc.Name, s.Environment, s.Environment)
	case s.Version == 0:
		return 0, fmt.Errorf("environment %s runs no release that holds script %s; release or promote one to it", s.Environment, sc.Name)
	}
	return s.Version, nil
}

// ForRun is the environment run executes in and its variables, read when the run executes so a variable
// changed since it was queued is the one it sees. A script no application
// holds runs in none; a nil resolver resolves nothing. A version the
// environment does not admit is ErrNotReleased, read here too because a run
// may be queued before its script joins the application.
func ForRun(ctx context.Context, r Resolver, run *script.Run) (name string, vars map[string]string, err error) {
	if r == nil {
		return "", nil, nil
	}
	res, err := r.ForScript(ctx, run.ScriptID, run.Environment)
	if err != nil || !res.OK {
		return "", nil, err
	}
	if err := res.Admit(run.Version); err != nil {
		return "", nil, err
	}
	return res.Environment, res.Variables, nil
}

// Lister lists every environment of the application holding a script, first
// to last, each with the version its release pins of the script (#3105).
type Lister interface {
	EnvironmentsOf(ctx context.Context, scriptID string) ([]Script, error)
}
