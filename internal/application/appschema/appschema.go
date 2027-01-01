// Package appschema is what an application's release does to its
// application database schema (#2411): apply the pending migrations so that
// a release with a failing migration changes nothing, and revert to an
// earlier release's migration version when every migration between has a
// down migration. It drives the appdb kind through the toolkit's exported
// methods and records each step in the migration history manage_schema
// keeps.
package appschema

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/application"
	postgreskit "github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

// Kit is the part of the appdb toolkit a release uses.
type Kit interface {
	Status(ctx context.Context, connection, schema string, migrations []postgreskit.Migration) (*postgreskit.LedgerStatus, error)
	PlanMigrations(ctx context.Context, connection, schema string, pending []postgreskit.Migration) (*postgreskit.Plan, error)
	// PlanConfined is PlanMigrations of migrations held to their schema.
	PlanConfined(ctx context.Context, connection, schema string, pending []postgreskit.Migration) (*postgreskit.Plan, error)
	Apply(ctx context.Context, o postgreskit.ApplyOptions, migrations []postgreskit.Migration) ([]postgreskit.Migration, error)
	Revert(ctx context.Context, o postgreskit.ApplyOptions, migrations []postgreskit.Migration, toVersion int) ([]postgreskit.Migration, error)
}

// Store is the platform's record of the migrations and their history.
type Store interface {
	List(ctx context.Context, connection, schema string) ([]postgreskit.Migration, error)
	Record(ctx context.Context, e postgreskit.MigrationEvent) error
}

// ErrNoKit is a release of an application with a schema on a deployment with
// no application database kind.
var ErrNoKit = errors.New("this deployment has no application database connection kind")

// Schema applies and reverts an application's migrations.
type Schema struct {
	// Kit is the live toolkit, nil when none is registered.
	Kit   func() Kit
	Store Store
}

func (s *Schema) kit() (Kit, error) {
	if s.Kit == nil {
		return nil, ErrNoKit
	}
	k := s.Kit()
	if k == nil {
		return nil, ErrNoKit
	}
	return k, nil
}

// State is where a schema's migrations stand.
type State struct {
	// Applied is the highest applied version, 0 for none.
	Applied int `json:"applied"`
	// Pending is the versions a release would apply.
	Pending []int `json:"pending"`
}

// State reads where the schema's migrations stand. Drift between the target's
// ledger and the platform's migrations is an error.
func (s *Schema) State(ctx context.Context, connection, schema string) (*State, error) {
	return s.StateIn(ctx, Target{Connection: connection, Source: schema, Schema: schema})
}

// Target is where an application's migrations apply (#2709): the schema
// they are kept under, Source, which is the application's, and the schema
// an environment runs in, Schema, whose ledger records what it applied.
// Every environment applies the one set of migrations to its own schema.
type Target struct {
	Connection, Source, Schema string
	// Confined refuses a migration that reaches outside Schema (#3753): what
	// someone who is not an administrator applies there.
	Confined bool
	// Approved is the digest of the migrations' text an administrator
	// approved, "" for a move that needed no approval of it. Another text is
	// not applied.
	Approved string
}

// try runs ms together in a transaction that is rolled back.
func (at Target) try(ctx context.Context, k Kit, ms []postgreskit.Migration) error {
	plan := k.PlanMigrations
	if at.Confined {
		plan = k.PlanConfined
	}
	_, err := plan(ctx, at.Connection, at.Schema, ms)
	return err
}

// Digest names the text of the source's migrations through version upTo: it
// changes when one of them does.
func (s *Schema) Digest(ctx context.Context, at Target, upTo int) (string, error) {
	ms, err := s.Store.List(ctx, at.Connection, at.Source)
	if err != nil {
		return "", fmt.Errorf("reading the schema's migrations: %w", err)
	}
	return digest(upToVersion(ms, upTo)), nil
}

func digest(ms []postgreskit.Migration) string {
	h := sha256.New()
	for _, m := range ms {
		_, _ = fmt.Fprintf(h, "%d %s\n", m.Version, m.Checksum)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// errRewritten refuses migrations whose text is not the one that was approved.
var errRewritten = fmt.Errorf("%w: a migration was changed after an administrator approved this; "+
	"ask again", application.ErrApprovalRequired)

// StateIn is where the source's migrations stand in at's schema.
func (s *Schema) StateIn(ctx context.Context, at Target) (*State, error) {
	k, err := s.kit()
	if err != nil {
		return nil, err
	}
	_, st, err := s.read(ctx, k, at)
	if err != nil {
		return nil, err
	}
	return &State{Applied: highest(st.Applied), Pending: versions(st.Pending)}, nil
}

func (s *Schema) read(ctx context.Context, k Kit, at Target) ([]postgreskit.Migration, *postgreskit.LedgerStatus, error) {
	connection, schema := at.Connection, at.Schema
	ms, err := s.Store.List(ctx, connection, at.Source)
	if err != nil {
		return nil, nil, fmt.Errorf("reading the schema's migrations: %w", err)
	}
	st, err := k.Status(ctx, connection, schema, ms)
	if err != nil {
		return nil, nil, fmt.Errorf("reading the schema's ledger: %w", err)
	}
	if len(st.Drift) > 0 {
		return nil, nil, fmt.Errorf("version %d: %s; resolve it with manage_schema before releasing", st.Drift[0].Version, st.Drift[0].Reason)
	}
	return ms, st, nil
}

func highest(applied []postgreskit.Applied) int {
	top := 0
	for _, a := range applied {
		top = max(top, a.Version)
	}
	return top
}

func versions(ms []postgreskit.Migration) []int {
	out := make([]int, 0, len(ms))
	for _, m := range ms {
		out = append(out, m.Version)
	}
	return out
}

// FailedError is a release whose migrations did not all apply. Undone is the
// versions applied before the failure and reverted again; Left is any that
// could not be reverted and stay applied.
type FailedError struct {
	Err    error
	Undone []int
	Left   []int
}

func (e *FailedError) Error() string {
	msg := "the release's migrations did not apply: " + e.Err.Error()
	switch {
	case len(e.Left) > 0 && errors.Is(e.Err, application.ErrMoveLost):
		msg += fmt.Sprintf("; migrations %v were applied before it and stay applied", e.Left)
	case len(e.Left) > 0:
		msg += fmt.Sprintf("; migrations %v applied before the failure have no down migration and stay applied", e.Left)
	}
	return msg
}

func (e *FailedError) Unwrap() error { return e.Err }

// Applied is what a release did to the schema.
type Applied struct {
	// Versions is the migrations applied, in order.
	Versions []int
	// Head is the highest applied version after the release.
	Head int
}

// Release applies every pending migration. The pending migrations that run in
// a transaction are first run together in one transaction that is rolled
// back, so one that fails is found before anything changes. Should a
// migration still fail during the apply, the ones this release applied are
// reverted with their down migrations.
func (s *Schema) Release(ctx context.Context, connection, schema, actor string) (*Applied, error) {
	return s.ApplyIn(ctx, Target{Connection: connection, Source: schema, Schema: schema}, actor, AllVersions)
}

// AllVersions is the upTo that applies every pending migration.
const AllVersions = -1

// ApplyIn applies the source's pending migrations to at's schema, as Release
// does: up to and including version upTo, every one for AllVersions, none
// for 0. A promote applies what the release it moves recorded, no more
// (#2709).
func (s *Schema) ApplyIn(ctx context.Context, at Target, actor string, upTo int) (*Applied, error) {
	k, err := s.kit()
	if err != nil {
		return nil, err
	}
	ms, st, err := s.read(ctx, k, at)
	if err != nil {
		return nil, err
	}
	head := highest(st.Applied)
	ms, pending := upToVersion(ms, upTo), upToVersion(st.Pending, upTo)
	// What is applied is this list and no later reading of it, so a migration
	// saved over since the approval was read is seen here (#3753).
	if at.Approved != "" && digest(ms) != at.Approved {
		return nil, errRewritten
	}
	if len(pending) == 0 {
		return &Applied{Versions: []int{}, Head: head}, nil
	}
	application.Enter(ctx, application.StepMigrations, 0, len(pending))
	if err := at.try(ctx, k, pending); err != nil {
		s.planFailed(ctx, at, actor, pending[0].Version, err)
		return nil, &FailedError{Err: err, Undone: []int{}, Left: []int{}}
	}
	o := s.options(ctx, at, actor, postgreskit.EventApplied)
	o.OnDone = counting(ctx, o.OnDone, len(pending))
	done, err := k.Apply(ctx, o, ms)
	if err != nil {
		return nil, s.undo(ctx, k, target{at: at, actor: actor, before: head}, done, err)
	}
	for _, m := range done {
		head = max(head, m.Version)
	}
	return &Applied{Versions: versions(done), Head: head}, nil
}

// planFailed records in the schema's history that a release stopped before it
// applied anything (#3468): the migration the database refused while all of
// them were tried together, first when none is named. The words of the database
// are for the administrator who released and are not kept (#3180).
func (s *Schema) planFailed(ctx context.Context, at Target, actor string, first int, cause error) {
	e := postgreskit.MigrationEvent{
		Connection: at.Connection, Schema: at.Schema, Version: first, Event: postgreskit.EventFailed, Actor: actor,
		Detail: "an application release stopped before it applied anything: " + cause.Error(),
	}
	if f := postgreskit.MigrationFailureOf(cause); f != nil {
		e.Version = f.Migration
	}
	_ = s.Store.Record(context.WithoutCancel(ctx), e)
}

// counting is done, telling who follows the release how many of the
// migrations ran.
func counting(ctx context.Context, done func(postgreskit.Migration, time.Duration, error), of int) func(postgreskit.Migration, time.Duration, error) {
	n := 0
	return func(m postgreskit.Migration, took time.Duration, err error) {
		done(m, took, err)
		if err == nil {
			n++
			application.Enter(ctx, application.StepMigrations, n, of)
		}
	}
}

// upToVersion is ms through version upTo, all of them for AllVersions.
func upToVersion(ms []postgreskit.Migration, upTo int) []postgreskit.Migration {
	if upTo < 0 {
		return ms
	}
	out := make([]postgreskit.Migration, 0, len(ms))
	for _, m := range ms {
		if m.Version <= upTo {
			out = append(out, m)
		}
	}
	return out
}

// Baseline records the source's migrations through version upTo as applied
// in at's schema without running them (#2709): a new environment's schema,
// built from the structure of a schema that applied them, holds what they
// made already.
func (s *Schema) Baseline(ctx context.Context, at Target, actor string, upTo int) error {
	k, err := s.kit()
	if err != nil {
		return err
	}
	if upTo <= 0 {
		return nil
	}
	ms, err := s.Store.List(ctx, at.Connection, at.Source)
	if err != nil {
		return fmt.Errorf("reading the schema's migrations: %w", err)
	}
	o := s.options(ctx, at, actor, postgreskit.EventApplied)
	o.MarkOnly = true
	if _, err := k.Apply(ctx, o, upToVersion(ms, upTo)); err != nil {
		return fmt.Errorf("recording the new schema's baseline: %w", err)
	}
	return nil
}

// target is the schema an apply acts on, who acts, and the version applied
// before it began.
type target struct {
	at     Target
	actor  string
	before int
}

// undo reverts what a failed apply did, down to at.before.
func (s *Schema) undo(ctx context.Context, k Kit, at target, done []postgreskit.Migration, cause error) error {
	before := at.before
	failed := &FailedError{Err: cause, Undone: []int{}, Left: versions(done)}
	if len(done) == 0 {
		failed.Left = []int{}
		return failed
	}
	// Another move may hold the application by now and build on what this one
	// applied, so nothing is taken back from under it (#3584).
	if errors.Is(cause, application.ErrMoveLost) {
		return failed
	}
	if missing := withoutDown(done); len(missing) > 0 {
		return failed
	}
	ms, err := s.Store.List(context.WithoutCancel(ctx), at.at.Connection, at.at.Source)
	if err != nil {
		return failed
	}
	o := s.options(ctx, at.at, at.actor, postgreskit.EventReverted)
	o.Only = versions(done)
	reverted, revertErr := k.Revert(context.WithoutCancel(ctx), o, ms, before)
	failed.Undone = versions(reverted)
	failed.Left = slices.DeleteFunc(failed.Left, func(v int) bool { return slices.Contains(failed.Undone, v) })
	if revertErr != nil {
		failed.Err = fmt.Errorf("the apply failed (%w), and reverting what it applied failed too: %w", cause, revertErr)
	}
	return failed
}

func withoutDown(ms []postgreskit.Migration) []int {
	out := []int{}
	for _, m := range ms {
		if m.Down == "" {
			out = append(out, m.Version)
		}
	}
	return out
}

// Reverted is what a rollback did to the schema.
type Reverted struct {
	Versions []int
	// Head is the highest applied version after the rollback.
	Head int
	// Kept says why migrations stayed applied, empty when none did.
	Kept string
}

// Back is how far a rollback takes a schema: every applied migration above To
// that the releases it takes back applied.
type Back struct {
	To int
	// Needs is the highest migration of the release that is restored. One of
	// them that the schema does not have refuses the rollback, which applies
	// none: its code would run without its tables (#3584).
	Needs int
	// From is the highest migration of the release that runs. One applied
	// above it belongs to none of the releases taken back, and refuses the
	// rollback (#3584); below To it asks for nothing.
	From int
	// Shown is the versions the person was told, nil when they were not: a
	// rollback that would take back others is refused.
	Shown []int
}

// Rollback reverts every applied migration above to when each has a down
// migration. When any lacks one nothing is reverted and Kept says which.
func (s *Schema) Rollback(ctx context.Context, connection, schema, actor string, back Back) (*Reverted, error) {
	return s.RollbackIn(ctx, Target{Connection: connection, Source: schema, Schema: schema}, actor, back)
}

// RollbackIn is Rollback of the source's migrations in at's schema. The down
// migrations that run in a transaction are first run together in one that is
// rolled back, so one that fails is found before anything changes.
func (s *Schema) RollbackIn(ctx context.Context, at Target, actor string, back Back) (*Reverted, error) {
	k, err := s.kit()
	if err != nil {
		return nil, err
	}
	ms, st, err := s.read(ctx, k, at)
	if err != nil {
		return nil, err
	}
	head := highest(st.Applied)
	r := reverts(ms, st, back)
	if err := r.refusal(at.Schema, back); err != nil {
		return nil, err
	}
	if len(r.above) == 0 || r.kept != "" {
		return &Reverted{Versions: []int{}, Head: head, Kept: r.kept}, nil
	}
	application.Enter(ctx, application.StepMigrations, 0, len(r.above))
	try, untried := triable(downs(r.above))
	if len(try) > 0 {
		if err := at.try(ctx, k, try); err != nil {
			return nil, fmt.Errorf("taking back migrations %v would fail: %w", versions(r.above), err)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("taking back migrations %v: %w", versions(r.above), err)
	}
	// Its caller may go from here on: a schema half taken back fits neither
	// release (#3584).
	ctx = context.WithoutCancel(ctx)
	o := s.options(ctx, at, actor, postgreskit.EventReverted)
	o.OnDone, o.Only = counting(ctx, o.OnDone, len(r.above)), versions(r.above)
	reverted, err := k.Revert(ctx, o, ms, back.To)
	if err != nil {
		return nil, &BackError{Err: err, Reverted: versions(reverted), Untried: versions(untried)}
	}
	return &Reverted{Versions: versions(reverted), Head: back.To}, nil
}

// BackError is a rollback that stopped while it took migrations back.
type BackError struct {
	Err error
	// Reverted is what it had taken back by then.
	Reverted []int
	// Untried is the ones that could not be tried before anything changed.
	Untried []int
}

func (e *BackError) Error() string {
	if len(e.Reverted) == 0 {
		return "no migration was taken back: " + e.Err.Error()
	}
	msg := fmt.Sprintf("migrations %v were taken back and the environment still runs the release that needs them, so roll back again, or "+
		"promote or release again to apply them again", e.Reverted)
	if len(e.Untried) > 0 {
		msg += fmt.Sprintf(" (migrations %v could not be tried first, since one of them runs outside a transaction)", e.Untried)
	}
	return msg + ": " + e.Err.Error()
}

func (e *BackError) Unwrap() error { return e.Err }

// triable is the ways back that can be tried together in one transaction, and
// the rest: from the first that runs outside one, since those after it may need
// what it did.
func triable(ms []postgreskit.Migration) (try, untried []postgreskit.Migration) {
	i := slices.IndexFunc(ms, func(m postgreskit.Migration) bool { return !m.Transactional })
	if i < 0 {
		return ms, nil
	}
	return ms[:i], ms[i:]
}

// downs is ms with their way back as what they run, newest first, which is
// how a rollback runs them.
func downs(ms []postgreskit.Migration) []postgreskit.Migration {
	out := make([]postgreskit.Migration, 0, len(ms))
	for _, m := range slices.Backward(ms) {
		m.Up, m.Down = m.Down, ""
		out = append(out, m)
	}
	return out
}

// taken is what a rollback takes back.
type taken struct {
	above []postgreskit.Migration
	// others is the ones above that no release taken back applied.
	others []postgreskit.Migration
	// kept is why it takes back none of them, "" when it does.
	kept string
	// missing is the ones the release that is restored needs and the schema
	// does not have.
	missing []postgreskit.Migration
}

// reverts is the applied migrations a rollback takes back.
func reverts(ms []postgreskit.Migration, st *postgreskit.LedgerStatus, back Back) taken {
	t := taken{missing: upToVersion(st.Pending, max(back.Needs, 0))}
	for _, m := range ms {
		if m.Version <= back.To || !slices.ContainsFunc(st.Applied, func(a postgreskit.Applied) bool { return a.Version == m.Version }) {
			continue
		}
		t.above = append(t.above, m)
		if m.Version > back.From {
			t.others = append(t.others, m)
		}
	}
	if missing := withoutDown(t.above); len(missing) > 0 {
		t.kept = keptReason(missing)
	}
	return t
}

// refusal refuses a rollback to a release that needs what the schema does not
// have, and one that would take back what no release it takes
// back applied, or what the person was not shown; nil for one that takes back
// nothing.
func (t taken) refusal(schema string, back Back) error {
	if len(t.missing) > 0 {
		return &application.RefusedError{Msg: fmt.Sprintf("the release to go back to needs %s, which schema %s does not have, and a rollback "+
			"applies none. Promote or release a release that has it, or apply it first (manage_schema apply)", named(t.missing), schema)}
	}
	if t.kept != "" {
		return nil
	}
	if len(t.others) > 0 {
		return &application.RefusedError{Msg: fmt.Sprintf("schema %s holds %s, applied after the release that runs: a rollback takes back "+
			"only what its releases applied. Take it back first (manage_schema down to version %d)", schema, named(t.others), max(back.From, back.To))}
	}
	if back.Shown == nil {
		return nil
	}
	unseen := slices.DeleteFunc(slices.Clone(t.above), func(m postgreskit.Migration) bool { return slices.Contains(back.Shown, m.Version) })
	if len(unseen) > 0 {
		return &application.RefusedError{Msg: fmt.Sprintf("this rollback would also take back %s, which was not shown. Look at it again", named(unseen))}
	}
	return nil
}

// named is migrations in words.
func named(ms []postgreskit.Migration) string {
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = fmt.Sprintf("migration %d (%s)", m.Version, m.Name)
	}
	return strings.Join(out, ", ")
}

// Named is a migration by its number and its name.
type Named struct {
	Version int    `json:"version" example:"54"`
	Name    string `json:"name" example:"add delivery notes"`
	// Reversible is false for one that has no way back.
	Reversible bool `json:"reversible"`
}

func namesOf(ms []postgreskit.Migration) []Named {
	out := make([]Named, 0, len(ms))
	for _, m := range ms {
		out = append(out, Named{Version: m.Version, Name: m.Name, Reversible: m.Down != ""})
	}
	return out
}

// WouldApply is what ApplyIn would apply now.
func (s *Schema) WouldApply(ctx context.Context, at Target, upTo int) ([]Named, error) {
	k, err := s.kit()
	if err != nil {
		return nil, err
	}
	_, st, err := s.read(ctx, k, at)
	if err != nil {
		return nil, err
	}
	return namesOf(upToVersion(st.Pending, upTo)), nil
}

// WouldRevert is what RollbackIn would do now.
type WouldRevert struct {
	Revert []Named
	// Others is the ones among them that no release taken back applied, which
	// refuse the rollback.
	Others []Named
	// Missing is the ones the release to go back to needs and the schema does
	// not have, which refuse the rollback too.
	Missing []Named
	// Kept is why it would take back none of them, "" when it does.
	Kept string
}

// WouldRevert is what RollbackIn would take back now.
func (s *Schema) WouldRevert(ctx context.Context, at Target, back Back) (*WouldRevert, error) {
	k, err := s.kit()
	if err != nil {
		return nil, err
	}
	ms, st, err := s.read(ctx, k, at)
	if err != nil {
		return nil, err
	}
	t := reverts(ms, st, back)
	out := &WouldRevert{Revert: namesOf(t.above), Others: []Named{}, Missing: namesOf(t.missing), Kept: t.kept}
	if t.kept == "" {
		out.Others = namesOf(t.others)
	}
	return out, nil
}

func keptReason(missing []int) string {
	names := make([]string, len(missing))
	for i, v := range missing {
		names[i] = strconv.Itoa(v)
	}
	if len(missing) == 1 {
		return "migration " + names[0] + " has no down migration, so no migration was reverted"
	}
	return "migrations " + strings.Join(names, ", ") + " have no down migration, so no migration was reverted"
}

// options are the apply options a release runs with: each step recorded in the
// schema's history under the actor.
func (s *Schema) options(ctx context.Context, at Target, actor, event string) postgreskit.ApplyOptions {
	connection, schema := at.Connection, at.Schema
	return postgreskit.ApplyOptions{
		Connection: connection, Schema: schema, Actor: actor, Confined: at.Confined,
		OnDone: func(m postgreskit.Migration, took time.Duration, err error) {
			e := postgreskit.MigrationEvent{
				Connection: connection, Schema: schema, Version: m.Version, Event: event,
				Actor: actor, Checksum: m.Checksum, DurationMS: took.Milliseconds(), Detail: "application release",
			}
			if err != nil {
				e.Event, e.Detail = postgreskit.EventFailed, event+" in an application release: "+err.Error()
			}
			_ = s.Store.Record(context.WithoutCancel(ctx), e)
		},
	}
}
