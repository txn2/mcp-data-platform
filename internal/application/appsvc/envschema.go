package appsvc

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appoutbox"
	"github.com/txn2/mcp-data-platform/internal/application/appprepare"
	"github.com/txn2/mcp-data-platform/internal/application/appschema"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsave"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Each environment its own schema (#2709). An application holding a schema
// runs every environment against a schema of its own on the application's
// connection, logged in as a run role granted on that schema alone, so a dev
// run, a dev site and an agent acting in dev never read or write prod's rows:
// the database refuses them. The application's migrations are kept once,
// under its own schema, and each environment's schema applies them: a release
// to the first environment's, a promote to the target's, up to what the
// promoted release recorded. A new environment's schema is built from the
// structure of the last environment's and recorded as having applied what
// that one had. An environment that existed before #2709 runs in the
// application's schema, so nothing moves on upgrade.

// maxEnvSchemaBytes is the longest schema an environment is given: its run
// role's name is the schema followed by "_run_" and eight hex digits, within
// PostgreSQL's 63 bytes.
const maxEnvSchemaBytes = 50

// schemaPattern is a schema an environment may be given: a lowercase
// identifier, never quoted.
var schemaPattern = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

// DefaultSchema is the schema an environment added with none named runs in:
// the application's schema, an underscore, and the environment's name with
// each hyphen an underscore.
func DefaultSchema(appSchema, env string) string {
	return appSchema + "_" + strings.ReplaceAll(env, "-", "_")
}

// envSchema is the schema e runs in: its own, or the application's for one
// that names none.
func envSchema(a *application.Application, e *application.Environment) string {
	if e == nil || e.Schema == "" {
		return a.Schema
	}
	return e.Schema
}

// schemaTarget is where e's migrations apply.
func schemaTarget(a *application.Application, e *application.Environment) appschema.Target {
	return appschema.Target{Connection: a.Connection, Source: a.Schema, Schema: envSchema(a, e)}
}

// exclusive reports whether no environment of a but the one at i runs in its
// schema. A rollback reverts the migrations of a schema only its own
// environment runs in: one environments share (as every environment of an
// application did before #2709) is left alone, as it was then.
func exclusive(a *application.Application, i int) bool {
	if i < 0 || i >= len(a.Environments) {
		return len(a.Environments) == 0
	}
	schema := envSchema(a, &a.Environments[i])
	for j := range a.Environments {
		if j != i && envSchema(a, &a.Environments[j]) == schema {
			return false
		}
	}
	return true
}

// usedBy is the environment of a running in schema, "" for none.
func usedBy(a *application.Application, schema string) string {
	for i := range a.Environments {
		if envSchema(a, &a.Environments[i]) == schema {
			return a.Environments[i].Name
		}
	}
	return ""
}

// newEnvironmentSchema gives e, being added to a, its own schema (#2709):
// the one it names or DefaultSchema, built from the last environment's
// structure on the application's connection, with that environment's
// migrations recorded as applied and a run role granted on it alone. An
// application holding no schema gives it none.
func (s *Service) newEnvironmentSchema(ctx context.Context, actor application.Actor, a *application.Application, e *application.Environment) error {
	if a.Schema == "" {
		if e.Schema != "" {
			return refused("application %q holds no schema, so environment %s cannot be given one; add the application's schema first", a.Name, e.Name)
		}
		return nil
	}
	schema := e.Schema
	if schema == "" {
		schema = DefaultSchema(a.Schema, e.Name)
	}
	if err := s.mayBuild(ctx, a, schema); err != nil {
		return err
	}
	held, err := s.buildOwnSchema(ctx, actor, a, ownSchema{env: e.Name, from: envSchema(a, a.Last()), schema: schema, failed: "was not added"})
	if err != nil {
		return err
	}
	e.Schema, e.Held = schema, held
	return nil
}

// ownSchema is one schema built for an environment: the environment, the
// schema whose structure and migration version it starts from, the schema
// built, and the words a failure says was not done.
type ownSchema struct {
	env, from, schema, failed string
}

// buildOwnSchema builds o.schema from the structure of o.from on the
// application's connection, records it as having applied what o.from has,
// and creates its run role, granted on it alone.
func (s *Service) buildOwnSchema(ctx context.Context, actor application.Actor, a *application.Application, o ownSchema) (*application.HeldSchema, error) {
	st, err := s.Schema.StateIn(ctx, appschema.Target{Connection: a.Connection, Source: a.Schema, Schema: o.from})
	if err != nil {
		return nil, refused("environment %s %s: reading where schema %s's migrations stand: %s", o.env, o.failed, o.from, err.Error())
	}
	if err := s.Roles.CloneSchema(ctx, a.Connection, o.from, o.schema); err != nil {
		return nil, refused("environment %s %s: building schema %s from %s: %s", o.env, o.failed, o.schema, o.from, err.Error())
	}
	at := appschema.Target{Connection: a.Connection, Source: a.Schema, Schema: o.schema}
	if err := s.Schema.Baseline(ctx, at, actorName(actor, a), st.Applied); err != nil {
		return nil, fmt.Errorf("environment %s %s; schema %s was built and is left for an administrator to drop: %w", o.env, o.failed, o.schema, err)
	}
	held := application.HeldSchema{Connection: a.Connection, Schema: o.schema}
	if err := s.newRunRole(ctx, a.ID, &held); err != nil {
		return nil, fmt.Errorf("environment %s %s; schema %s was built and is left for an administrator to drop: %w", o.env, o.failed, o.schema, err)
	}
	return &held, nil
}

// sharing is the environments of a but the last that run in the
// application's schema, as every environment did before #2709 and as one
// existing when the schema was added did before #3151.
func sharing(a *application.Application) []*application.Environment {
	var out []*application.Environment
	for i := 0; i < len(a.Environments)-1; i++ {
		if envSchema(a, &a.Environments[i]) == a.Schema {
			out = append(out, &a.Environments[i])
		}
	}
	return out
}

// mayGiveOwnSchemas refuses taking on a schema when an environment of a but
// the last could not be given a schema of its own (#3151): a is the
// application with the schema it is taking on.
func (s *Service) mayGiveOwnSchemas(ctx context.Context, a *application.Application) error {
	for _, e := range sharing(a) {
		if err := s.mayBuild(ctx, a, DefaultSchema(a.Schema, e.Name)); err != nil {
			return fmt.Errorf("environment %s would get schema %s of its own: %w", e.Name, DefaultSchema(a.Schema, e.Name), err)
		}
	}
	return nil
}

// giveOwnSchemas gives every environment of a but the last, all running in
// the schema a has just taken on, a schema of its own (#3151), as adding an
// environment does: built from the schema's structure and recorded at its
// migration version, with a run role granted on it alone. The last
// environment keeps the application's schema and any rows it held.
func (s *Service) giveOwnSchemas(ctx context.Context, actor application.Actor, a *application.Application) error {
	if s.Environments == nil {
		return nil
	}
	for _, e := range sharing(a) {
		schema := DefaultSchema(a.Schema, e.Name)
		held, err := s.buildOwnSchema(ctx, actor, a, ownSchema{env: e.Name, from: a.Schema, schema: schema, failed: "still shares schema " + a.Schema})
		if err != nil {
			return stillShares(e.Name, err)
		}
		if err := s.Environments.SetEnvironmentSchema(ctx, a.ID, e.Name, *held, actor.Email); err != nil {
			s.dropRunRole(ctx, a.Connection, schema)
			return stillShares(e.Name, fmt.Errorf("schema %s was built and is left for an administrator to drop: %w", schema, err))
		}
		e.Schema = schema
	}
	return nil
}

// stillShares says the schema was added while env still shares it.
func stillShares(env string, err error) error {
	return fmt.Errorf("the schema was added, and environment %s still runs in it (move it with set_environment own_schema): %w", env, err)
}

// moveToOwnSchema moves environment env of a, which shares its schema, onto
// a schema of its own (#3151): DefaultSchema, built from the shared schema's
// structure and recorded at its migration version, with its own run role.
// The rows stay in the shared schema, with the environments still running
// there; the last environment never moves. Refused while a job of env runs.
func (s *Service) moveToOwnSchema(ctx context.Context, actor application.Actor, store application.EnvironmentStore, a *application.Application, env string) error {
	e, i, err := environment(a, env)
	if err != nil {
		return err
	}
	shared := envSchema(a, e)
	switch {
	case a.Schema == "":
		return refused("application %q holds no schema, so environment %s has none to move off", a.Name, e.Name)
	case exclusive(a, i):
		return refused("%s runs in schema %s of its own already", e.Name, shared)
	case i == len(a.Environments)-1:
		return refused("%s is application %q's last environment and keeps schema %s with its rows; move %s onto a schema of its own instead",
			e.Name, a.Name, shared, strings.Join(sharers(a, i), ", "))
	}
	if err := s.idle(ctx, a, e.Name); err != nil {
		return err
	}
	schema := DefaultSchema(a.Schema, e.Name)
	if err := s.mayBuild(ctx, a, schema); err != nil {
		return err
	}
	held, err := s.buildOwnSchema(ctx, actor, a, ownSchema{env: e.Name, from: shared, schema: schema, failed: "was not moved"})
	if err != nil {
		return err
	}
	if err := store.SetEnvironmentSchema(ctx, a.ID, e.Name, *held, actor.Email); err != nil {
		s.dropRunRole(ctx, a.Connection, schema)
		return fmt.Errorf("environment %s was not moved; schema %s was built and is left for an administrator to drop: %w", e.Name, schema, err)
	}
	return nil
}

// sharers is the other environments of a running in the schema the one at i
// runs in.
func sharers(a *application.Application, i int) []string {
	schema := envSchema(a, &a.Environments[i])
	var out []string
	for j := range a.Environments {
		if j != i && envSchema(a, &a.Environments[j]) == schema {
			out = append(out, a.Environments[j].Name)
		}
	}
	return out
}

// idle refuses a move while a run of one of a's scripts is running in env,
// never the last (#3151): it reads and writes the schema being left.
func (s *Service) idle(ctx context.Context, a *application.Application, env string) error {
	if s.RunningJob == nil {
		return nil
	}
	job, err := s.RunningJob(ctx, a.ID, env)
	if err != nil {
		return fmt.Errorf("reading the runs of environment %s: %w", env, err)
	}
	if job != "" {
		return refused("%s was not moved: a job of %s is running (%s). Move it when the job finishes", env, env, job)
	}
	return nil
}

// mayBuild refuses building schema for a new environment of a: one it cannot
// be given, a deployment that cannot seal its run role's password, or an
// application not prepared for environments of their own.
func (s *Service) mayBuild(ctx context.Context, a *application.Application, schema string) error {
	if err := s.schemaFree(ctx, a, schema); err != nil {
		return err
	}
	if err := s.canSeal(); err != nil {
		return err
	}
	return s.prepared(ctx, a)
}

// schemaFree refuses a schema a new environment cannot be given: not a
// lowercase identifier, too long for its run role's name, one of the
// application's environments' already, or another application's.
func (s *Service) schemaFree(ctx context.Context, a *application.Application, schema string) error {
	if !schemaPattern.MatchString(schema) {
		return refused("schema %q: a lowercase identifier (letters, digits and underscores)", schema)
	}
	if len(schema) > maxEnvSchemaBytes {
		return refused("schema %q is %d bytes; an environment's schema is at most %d, so its run role's name fits; name a shorter one", schema, len(schema), maxEnvSchemaBytes)
	}
	if env := usedBy(a, schema); env != "" {
		return refused("schema %s is environment %s's; each new environment runs in a schema of its own", schema, env)
	}
	other, err := s.Store.Holding(ctx, a.Connection, schema)
	if err == nil {
		return fmt.Errorf("schema %s belongs to application %q: %w", application.SchemaPartID(a.Connection, schema), other.Name, application.ErrSchemaHeld)
	}
	if !errors.Is(err, application.ErrNotFound) {
		return err //nolint:wrapcheck // the store's errors are read by identity
	}
	return nil
}

// forgetEnvironmentSchema drops the run role of the schema a removed
// environment ran in, when no other environment runs in it and it is not the
// application's own; the schema itself is kept until an administrator drops
// it. A failure is logged: the role is left, and logs in to nothing the
// platform hands out.
func (s *Service) forgetEnvironmentSchema(ctx context.Context, a *application.Application, removed *application.Environment) {
	schema := envSchema(a, removed)
	if s.Roles == nil || schema == "" || schema == a.Schema {
		return
	}
	for i := range a.Environments {
		if a.Environments[i].Name != removed.Name && envSchema(a, &a.Environments[i]) == schema {
			return
		}
	}
	if err := s.Roles.DropRunRole(ctx, a.Connection, schema); err != nil {
		slog.WarnContext(ctx, "application: dropping a removed environment's run role failed",
			"application", logsan.SanitizeForLog(a.Name), "schema", logsan.SanitizeForLog(schema),
			"error", logsan.SanitizeForLog(err.Error()))
	}
}

// applyToEnvironment applies the application's migrations to the schema e
// runs in, through version upTo (appschema.AllVersions for every pending
// one), and grants its run role what they made.
func (s *Service) applyToEnvironment(ctx context.Context, actor application.Actor, a *application.Application, e *application.Environment, upTo int) (*appschema.Applied, error) {
	at := schemaTarget(a, e)
	waiting := appoutbox.Waiting(ctx, s.Outboxes, a)
	applied, err := s.Schema.ApplyIn(ctx, at, actorName(actor, a), upTo)
	if err != nil {
		return nil, err //nolint:wrapcheck // each caller says what was not done
	}
	s.grantRunRole(ctx, a, at.Schema)
	// A source waiting for an outbox these migrations created is enabled
	// (#3152).
	appoutbox.EnableCreated(ctx, s.Outboxes, a, waiting)
	return applied, nil
}

// revertEnvironment reverts the migrations of the schema the environment at
// i runs in above version to, when that schema is its own; ok is false when
// it shares the schema and nothing was reverted.
func (s *Service) revertEnvironment(ctx context.Context, actor application.Actor, a *application.Application, i, to int) (rev *appschema.Reverted, ok bool, err error) {
	if a.Schema == "" || !exclusive(a, i) {
		return nil, false, nil
	}
	var e *application.Environment
	if i >= 0 && i < len(a.Environments) {
		e = &a.Environments[i]
	}
	rev, err = s.Schema.RollbackIn(ctx, schemaTarget(a, e), actorName(actor, a), max(to, a.SchemaAdoptedVersion))
	return rev, err == nil, err //nolint:wrapcheck // each caller says what was not done
}

// Preparer is what prepare does to an application (appprepare.Preparer).
type Preparer interface {
	Named(ctx context.Context, a *application.Application) (appprepare.Counts, error)
	Plan(ctx context.Context, a *application.Application, caller scriptsave.Caller) (*appprepare.Plan, error)
	Save(ctx context.Context, a *application.Application, caller scriptsave.Caller, author script.Author) (*appprepare.Plan, error)
}

// prepared refuses a new environment while anything in a names its schema
// or its roles (#2709): such SQL would reach another environment's data from
// the new one. A deployment with no preparer has nothing to count with and
// refuses nothing.
func (s *Service) prepared(ctx context.Context, a *application.Application) error {
	if s.Preparer == nil {
		return nil
	}
	c, err := s.Preparer.Named(ctx, a)
	if err != nil {
		return fmt.Errorf("reading what application %q names: %w", a.Name, err)
	}
	if c.Total() == 0 {
		return nil
	}
	return refused("application %q is not ready for an environment of its own: %d scripts, %d libraries and %d pending "+
		"migrations name schema %s or its roles, which from a new environment would reach this one's data. Prepare the "+
		"application first (manage_application command prepare, or Prepare on the application's page): it removes them, "+
		"replays each changed script's recent runs to show the answers are the same, and saves new versions to release",
		a.Name, c.Scripts, c.Libraries, c.Migrations, a.Schema)
}

// errPrepareNeedsAdmin refuses saving prepare's changes to anyone but an
// administrator, who adds the environment they prepare for.
var errPrepareNeedsAdmin = fmt.Errorf("saving prepare's changes is for administrators: %w", application.ErrNotAllowed)

// Prepare is what prepare changes in the application ref names (#2709):
// read by its owner and administrators, saved by an administrator when save
// is set. The save gate refusing any file saves nothing.
func (s *Service) Prepare(ctx context.Context, actor application.Actor, ref string, save bool) (*appprepare.Plan, error) {
	a, err := s.Find(ctx, ref)
	if err != nil {
		return nil, err
	}
	if !a.MayEdit(actor) {
		return nil, fmt.Errorf("prepare is the application's owner's and administrators': %w", application.ErrNotAllowed)
	}
	if s.Preparer == nil {
		return nil, refused("this deployment cannot prepare applications")
	}
	caller := scriptsave.Caller{Email: actor.Email, Admin: actor.Admin, Roles: slices.Clone(actor.Roles)}
	if !save {
		return s.Preparer.Plan(ctx, a, caller) //nolint:wrapcheck // the preparer says what it read
	}
	if !actor.Admin {
		return nil, errPrepareNeedsAdmin
	}
	plan, err := s.Preparer.Save(ctx, a, caller, script.Author{Email: actor.Email, Roles: slices.Clone(actor.Roles), Subject: actor.Subject})
	if errors.Is(err, appprepare.ErrNotReady) {
		return plan, &RefusedError{Msg: err.Error()}
	}
	return plan, err //nolint:wrapcheck // the preparer says what it saved
}
