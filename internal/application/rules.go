package application

import (
	"fmt"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/releasepolicy"
)

// What an application's record allows and what a move of a release does to it,
// decided from the record alone: the service that acts and the pages that show
// what an action would do read the same functions.

// MaxEnvironments is how many environments an application may have. One that
// has more keeps them.
const MaxEnvironments = 10

// RefusedError is an operation refused for a reason the caller can act on.
type RefusedError struct{ Msg string }

func (e *RefusedError) Error() string { return e.Msg }

func refused(format string, args ...any) error {
	return &RefusedError{Msg: fmt.Sprintf(format, args...)}
}

// EnvironmentSchema is the schema e runs in: its own, or the application's for one
// that names none.
func EnvironmentSchema(a *Application, e *Environment) string {
	if e == nil || e.Schema == "" {
		return a.Schema
	}
	return e.Schema
}

// Exclusive reports whether no environment of a but the one at i runs in its
// schema. A rollback reverts the migrations of a schema only its own
// environment runs in: one that environments share (as every environment of an
// application did before #2709) is left alone, as it was then.
func Exclusive(a *Application, i int) bool {
	if i < 0 || i >= len(a.Environments) {
		return len(a.Environments) == 0
	}
	schema := EnvironmentSchema(a, &a.Environments[i])
	for j := range a.Environments {
		if j != i && EnvironmentSchema(a, &a.Environments[j]) == schema {
			return false
		}
	}
	return true
}

// UsedBy is the environment of a running in schema, "" for none.
func UsedBy(a *Application, schema string) string {
	for i := range a.Environments {
		if EnvironmentSchema(a, &a.Environments[i]) == schema {
			return a.Environments[i].Name
		}
	}
	return ""
}

// Sharing is the environments of a but the last that run in the
// application's schema, as every environment did before #2709 and as one
// existing when the schema was added did before #3151.
func Sharing(a *Application) []*Environment {
	var out []*Environment
	for i := 0; i < len(a.Environments)-1; i++ {
		if EnvironmentSchema(a, &a.Environments[i]) == a.Schema {
			out = append(out, &a.Environments[i])
		}
	}
	return out
}

// Sharers is the other environments of a running in the schema the one at i
// runs in.
func Sharers(a *Application, i int) []string {
	schema := EnvironmentSchema(a, &a.Environments[i])
	var out []string
	for j := range a.Environments {
		if j != i && EnvironmentSchema(a, &a.Environments[j]) == schema {
			out = append(out, a.Environments[j].Name)
		}
	}
	return out
}

// Landing is where a release lands: the first environment and the release
// it runs, or the application's current release when it has none listed.
func Landing(a *Application) (env string, running int) {
	if len(a.Environments) == 0 {
		return "", a.CurrentRelease
	}
	return a.Environments[0].Name, a.Environments[0].Release
}

// EnvironmentOf is the application's environment named name ("" for the
// last), refused naming the ones it has.
func EnvironmentOf(a *Application, name string) (*Environment, int, error) {
	e, i, ok := a.EnvironmentNamed(name)
	if !ok {
		return nil, -1, refused("application %q has no environment %q; it has %s", a.Name, name, EnvironmentNames(a))
	}
	return e, i, nil
}

// EnvironmentNames is the application's environments in words, "none" without
// any.
func EnvironmentNames(a *Application) string {
	names := make([]string, 0, len(a.Environments))
	for _, e := range a.Environments {
		names = append(names, e.Name)
	}
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}

// NextEnvironment is the environment a promote from env moves into.
func NextEnvironment(a *Application, env string) (*Environment, error) {
	_, i, err := EnvironmentOf(a, env)
	if err != nil {
		return nil, err
	}
	if i == len(a.Environments)-1 {
		return nil, refused("%s is application %q's last environment; there is nothing to promote it to", a.Environments[i].Name, a.Name)
	}
	return &a.Environments[i+1], nil
}

// Promotion is the environment a promote moves from and the one it moves
// into, refused when there is nothing to move. Both may run the same release:
// promoting it again finishes what was left when it moved (#3584).
func Promotion(a *Application, from string) (src, dst *Environment, err error) {
	if src, _, err = EnvironmentOf(a, from); err != nil {
		return nil, nil, err
	}
	if dst, err = NextEnvironment(a, src.Name); err != nil {
		return nil, nil, err
	}
	if src.Release == 0 {
		return nil, nil, refused("%s runs no release yet; release application %q first", src.Name, a.Name)
	}
	return src, dst, nil
}

// LastOrOnly reports whether env is the application's last environment, or
// it lists none.
func LastOrOnly(a *Application, env string) bool {
	return env == "" || len(a.Environments) == 0 || a.Last().Name == env
}

// CheckRules refuses rules that set nothing, or a choice there is not.
func CheckRules(r EnvironmentRules) error {
	if r.WhoMayRelease == nil && r.ReleasedOnly == nil && r.OwnSchema == nil {
		return refused("name who_may_release (anyone or people), released_only (true or false), own_schema (true), or several")
	}
	if r.OwnSchema != nil && !*r.OwnSchema {
		return refused("own_schema is true or left out: an environment is moved onto a schema of its own, never back onto a shared one")
	}
	if r.WhoMayRelease != nil {
		if err := releasepolicy.Check(*r.WhoMayRelease); err != nil {
			return refused("%s", err.Error())
		}
	}
	return nil
}

// CheckEnvironments refuses the environments an application is created with
// when a name is malformed or repeated; none named gives it one, prod, so
// its releases go live as they always have.
func CheckEnvironments(envs []Environment) error {
	if len(envs) > MaxEnvironments {
		return refused("an application has at most %d environments", MaxEnvironments)
	}
	seen := map[string]int{}
	for i := range envs {
		if err := CheckEnvironment(envs[i]); err != nil {
			return refused("%s", err.Error())
		}
		if first, twice := seen[envs[i].Name]; twice {
			return refused("environment %d is the same as environment %d", i+1, first)
		}
		seen[envs[i].Name] = i + 1
		envs[i].Release = 0
	}
	return nil
}

// SiteCalls refuses a site part whose environment names no environment of
// the application: a site environment's endpoints run in the application
// environment of its own name (#2709), and there would be none to run.
func SiteCalls(a *Application, partID string) error {
	_, env, ok := ParseSitePartID(partID)
	if !ok || len(a.Environments) == 0 {
		return nil
	}
	if _, _, found := a.EnvironmentNamed(env); found {
		return nil
	}
	return refused("site part %s would call environment %s of application %q, which it does not have (it has %s); add environment %s first", partID, env, a.Name, EnvironmentNames(a), env)
}

// LastName is the application's last environment, "" for none.
func LastName(a *Application) string {
	if l := a.Last(); l != nil {
		return l.Name
	}
	return ""
}

// Moving is the set of site parts a release moves besides the coupled ones,
// refusing a name that is not one of the application's site parts.
func Moving(a *Application, names []string) (map[string]bool, error) {
	out := make(map[string]bool, len(names))
	for _, n := range names {
		if !slices.ContainsFunc(a.Parts, func(p Part) bool { return p.Kind == KindSite && p.ID == n }) {
			return nil, refused("move_sites names %q, which is not a site part of %s", n, a.Name)
		}
		out[n] = true
	}
	return out, nil
}

// Moves reports whether a release moves a part: every part but a linked site
// environment the release does not name.
func Moves(p Part, named map[string]bool) bool {
	return p.Kind != KindSite || p.ReleaseMode != ModeLinked || named[p.ID]
}

// Unmoved is the site parts a release leaves alone, by id.
func Unmoved(a *Application, named map[string]bool) map[string]bool {
	out := map[string]bool{}
	for _, p := range a.Parts {
		if !Moves(p, named) {
			out[p.ID] = true
		}
	}
	return out
}

// WithoutSites is pins without the site parts in skip: what a diff compares,
// so a linked part the release leaves alone is not read as unpinned.
func WithoutSites(pins []Pin, skip map[string]bool) []Pin {
	out := make([]Pin, 0, len(pins))
	for _, p := range pins {
		if p.Kind == KindSite && skip[p.PartID] {
			continue
		}
		out = append(out, p)
	}
	return out
}

// RollbackSitePins is the site pins a rollback applies: a coupled part's pin
// in the target release, and a linked part the rolled-back release moved,
// returned to the release it served before that move. A linked part the
// rolled-back release left alone stays where the site put it.
func RollbackSitePins(a *Application, current, target *Release) []Pin {
	mode := map[string]string{}
	for _, p := range a.Parts {
		if p.Kind == KindSite {
			mode[p.ID] = p.ReleaseMode
		}
	}
	out := []Pin{}
	for _, p := range target.Pins {
		if p.Kind == KindSite && mode[p.PartID] == ModeLinked {
			continue
		}
		out = append(out, p)
	}
	for _, c := range current.Changes.Parts {
		if c.Kind == KindSite && mode[c.PartID] == ModeLinked && c.From > 0 {
			out = append(out, Pin{Kind: KindSite, PartID: c.PartID, Version: c.From})
		}
	}
	return out
}

// PartMode is the release mode a part of kind is added with: what the caller
// asked for, linked when nothing (#2679), refusing a kind that is none.
func PartMode(kind, mode string) (string, error) {
	if !ValidKind(kind) {
		return "", refused("kind %q: one of script, asset, source, schema, site", kind)
	}
	if kind != KindSite {
		if mode != "" {
			return "", refused("release_mode is a site part's; a %s part has none", kind)
		}
		return "", nil
	}
	mode = strings.TrimSpace(mode)
	if mode == "" {
		return ModeLinked, nil
	}
	if !ValidMode(mode) {
		return "", refused("release_mode %q: linked or coupled", mode)
	}
	return mode, nil
}

// CurrentSitePart reads a site part named by dev's old name (#2604) as dev,
// for one release; every other part is as given.
func CurrentSitePart(kind, id string) string {
	if name, env, ok := ParseSitePartID(id); ok && kind == KindSite && env == "default" {
		return name + "/dev"
	}
	return id
}
