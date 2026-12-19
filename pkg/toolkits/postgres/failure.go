package postgres

import (
	"context"
	"errors"
	"slices"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/personaname"
	"github.com/txn2/mcp-data-platform/internal/pgmigration"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// MigrationFailureOf is the failed migration err carries, nil when err is
// not one the server refused.
func MigrationFailureOf(err error) *pgmigration.Failure {
	if r, ok := errors.AsType[*RefusedError](err); ok && r.failure != nil {
		return r.failure
	}
	if f, ok := errors.AsType[*FailedError](err); ok {
		return f.Migration
	}
	return nil
}

// migrationFailed is err, which stopped migration version while sql (its up
// or its down) was being run, as a failure naming the version, and carrying
// the server's own account when the server refused it.
func (c *conn) migrationFailed(ctx context.Context, version int, sql string, err error) error {
	out := migrationFailure(version, c.failure(ctx, err))
	f, ok := errors.AsType[*FailedError](out)
	if !ok || f.Statement == nil {
		return out
	}
	f.Migration = &pgmigration.Failure{
		Migration: version, SQLState: f.Statement.SQLState, Condition: f.Statement.Condition,
		Message: f.Statement.Message, Detail: f.Statement.Detail, Hint: f.Statement.Hint,
	}
	if stopped, ok := errors.AsType[*pgmigration.ScriptError](err); ok {
		f.Migration.Locate(sql, stopped.Done, f.Statement.Position)
	}
	return out
}

// SetMigrationReaders installs who, beside an administrator and the personas
// that apply migrations, may read a schema's migrations: the caller ctx
// carries, for the platform the owner of the application holding the schema.
// Without one a schema's migrations are read by those and by their author.
func (t *Toolkit) SetMigrationReaders(f func(ctx context.Context, connection, schema string) bool) {
	t.readers = f
}

// mayReadFailure reports whether the caller is told what the server said of
// a failed command. An apply or a down was already held to those who apply.
// An add applies every migration of the schema, so what it meets can quote
// one the caller did not write: it is for those who may read them all. A
// plan runs on the live rows and needs no grant, so its answer names the
// SQLSTATE alone.
func (t *Toolkit) mayReadFailure(ctx context.Context, in schemaInput) bool {
	switch in.Command {
	case schemaApply, schemaDown:
		return true
	case schemaAdd:
		return t.mayReadMigrations(ctx, in)
	}
	return false
}

// mayReadMigrations reports whether the caller may read every migration an
// add of in.Version runs.
func (t *Toolkit) mayReadMigrations(ctx context.Context, in schemaInput) bool {
	if caller, ok := mcpcontext.GetCaller(ctx); ok && caller.IsAdmin {
		return true
	}
	if c, ok := t.lookup(in.Connection); ok && personaname.HoldsAny(mcpcontext.GetPersona(ctx), c.cfg.SchemaApplyPersonas) {
		return true
	}
	if t.readers != nil && t.readers(ctx, in.Connection, in.Schema) {
		return true
	}
	return t.wroteEvery(ctx, in)
}

// wroteEvery reports whether the caller wrote each migration of the schema
// beside the one being added.
func (t *Toolkit) wroteEvery(ctx context.Context, in schemaInput) bool {
	actor := actorOf(ctx)
	if actor == "" {
		return false
	}
	held, err := t.migrations.List(ctx, in.Connection, in.Schema)
	if err != nil {
		return false
	}
	return !slices.ContainsFunc(held, func(m Migration) bool { return m.Version != in.Version && m.Author != actor })
}

// schemaRefusal answers a manage_schema command that failed.
func (t *Toolkit) schemaRefusal(ctx context.Context, in schemaInput, err error) (*mcp.CallToolResult, error) {
	if f := MigrationFailureOf(err); f != nil && t.mayReadFailure(ctx, in) {
		return pgmigration.Result(err, f) //nolint:wrapcheck // a result, which no caller reads an error from
	}
	return toolkit.ErrorResult(err.Error()), nil
}
