package postgres

// The plan a manage_schema plan reports: the pending migrations run in a
// transaction on a session of the target database, read and rolled back. The
// unit tests drive it through a fake session; the RealDB tests in
// schema_realdb_integration_test.go run it against PostgreSQL.

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/txn2/mcp-data-platform/internal/pgmigration"
	"github.com/txn2/mcp-data-platform/internal/pgplan"
)

// Lock is a relation lock a planned migration took.
type Lock = pgplan.Lock

// Plan is what applying the pending migrations would do.
type Plan struct {
	// Migrations are the versions planned, in order.
	Migrations []int `json:"migrations"`
	// Changed are the relations and columns the migrations created or
	// altered, read from the system catalog rows the transaction wrote.
	Changed []string `json:"changed"`
	// Locks are the relation locks the transaction held at its end, with
	// their modes: the locks the apply takes.
	Locks []Lock `json:"locks"`
	// Unplanned are migrations that run outside a transaction, which cannot
	// be rolled back and so are not planned.
	Unplanned []int `json:"unplanned"`
	// Objects are what the migrations make, change and remove (#3468).
	Objects []pgplan.Object `json:"objects"`
}

// PlanMigrations runs the pending migrations in one transaction, reads the
// objects they changed and the locks they took, and rolls back. PostgreSQL's
// DDL is transactional, so the plan is exactly what an apply would do,
// against the database as it is now.
func (t *Toolkit) PlanMigrations(ctx context.Context, connection, schema string, pending []Migration) (*Plan, error) {
	return t.plan(ctx, ApplyOptions{Connection: connection, Schema: schema}, pending)
}

// PlanConfined is PlanMigrations of an apply that is Confined: it refuses what
// that apply would refuse, before anything is applied (#3753).
func (t *Toolkit) PlanConfined(ctx context.Context, connection, schema string, pending []Migration) (*Plan, error) {
	return t.plan(ctx, ApplyOptions{Connection: connection, Schema: schema, Confined: true}, pending)
}

func (t *Toolkit) plan(ctx context.Context, o ApplyOptions, pending []Migration) (*Plan, error) {
	c, err := t.schemaConn(o.Connection, o.Schema)
	if err != nil {
		return nil, err
	}
	pc, err := c.session(ctx)
	if err != nil {
		return nil, c.failure(ctx, err)
	}
	defer pc.Release()
	tx, err := pc.Begin(ctx)
	if err != nil {
		return nil, c.failure(ctx, err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err := c.prepareMigration(ctx, tx, o.Schema, 0); err != nil {
		return nil, c.failure(ctx, err)
	}
	plan, err := c.runPlanned(ctx, tx, o, pending)
	if err != nil {
		return nil, err
	}
	if err := pgmigration.OwnStatement(ctx, tx, o.Schema, func() (err error) {
		plan.Changed, plan.Locks, err = pgplan.Effects(ctx, tx)
		return err
	}); err != nil {
		return nil, c.failure(ctx, err)
	}
	// Read with the schema's path, so that a definition names what is in the
	// schema as the migration does. It is shown and decides nothing.
	if plan.Objects, err = pgplan.Read(ctx, tx); err == nil {
		// What was there before is read once the transaction is undone.
		_ = tx.Rollback(ctx)
		plan.Objects, err = pgplan.Settle(ctx, pc, plan.Objects)
	}
	if err != nil {
		return nil, c.failure(ctx, err)
	}
	return plan, nil
}

// runPlanned runs each pending migration that runs in a transaction, and
// lists the ones that do not as unplanned.
func (c *conn) runPlanned(ctx context.Context, tx pgx.Tx, o ApplyOptions, pending []Migration) (*Plan, error) {
	plan := &Plan{Migrations: []int{}, Changed: []string{}, Locks: []Lock{}, Unplanned: []int{}}
	for _, m := range pending {
		if !m.Transactional {
			if err := o.confinable(m, m.Up); err != nil {
				return nil, c.migrationFailed(ctx, m.Version, m.Up, err)
			}
			plan.Unplanned = append(plan.Unplanned, m.Version)
			continue
		}
		if err := pgmigration.CheckSQL(m.Up, true); err != nil {
			return nil, migrationFailure(m.Version, refuse(err))
		}
		if err := o.run(ctx, tx, m.Up); err != nil {
			return nil, c.migrationFailed(ctx, m.Version, m.Up, err)
		}
		plan.Migrations = append(plan.Migrations, m.Version)
	}
	return plan, nil
}
