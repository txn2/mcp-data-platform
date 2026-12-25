package appprepare

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appschema"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptbehavior"
	"github.com/txn2/mcp-data-platform/internal/schemaref"
	"github.com/txn2/mcp-data-platform/pkg/script"
	postgreskit "github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

// downStarts is the line above the SQL that takes a migration back.
const downStarts = "-- Down: the SQL that takes the migration back"

// bothWays is the text of a migration as a plan shows it, with the SQL that
// takes it back: prepare changes both, so both are read and are part of the
// plan's version (#3584).
func bothWays(up, down string) string {
	if strings.TrimSpace(down) == "" {
		return up
	}
	return strings.TrimRight(up, "\n") + "\n\n" + downStarts + "\n" + down
}

// readMigrations adds each pending migration that names the schema or a
// role; an applied one stays as its ledger records it.
func (p *Preparer) readMigrations(ctx context.Context, a *application.Application, plan *Plan) error {
	if p.Migrations == nil || p.Schema == nil {
		return nil
	}
	pending, err := p.pending(ctx, a)
	if err != nil {
		return err
	}
	ms, err := p.Migrations.List(ctx, a.Connection, a.Schema)
	if err != nil {
		return fmt.Errorf("reading the schema's migrations: %w", err)
	}
	for _, m := range ms {
		if !slices.Contains(pending, m.Version) {
			continue
		}
		up, n := migrationText(m.Up, a.Schema)
		down, d := migrationText(m.Down, a.Schema)
		before := bothWays(m.Up, m.Down)
		plan.addValues(KindMigration, m.Name, schemaref.ValuesIn(before, []string{a.Schema}))
		if n+d == 0 {
			continue
		}
		plan.Files = append(plan.Files, File{
			Kind: KindMigration, ID: fmt.Sprint(m.Version), Name: m.Name, Version: m.Version, Names: n + d,
			Before: before, After: bothWays(up, down), up: up, down: down, Replayed: []string{}, Differences: []scriptbehavior.Difference{},
		})
		plan.Counts.Migrations++
	}
	return nil
}

// pending is the application's migrations no schema it runs in has applied:
// one that is applied in any environment stays as its ledger records it.
func (p *Preparer) pending(ctx context.Context, a *application.Application) ([]int, error) {
	var out []int
	for i, schema := range schemas(a) {
		st, err := p.Schema.StateIn(ctx, appschema.Target{Connection: a.Connection, Source: a.Schema, Schema: schema})
		if err != nil {
			return nil, fmt.Errorf("reading the schema's migrations: %w", err)
		}
		if i == 0 {
			out = slices.Clone(st.Pending)
			continue
		}
		out = slices.DeleteFunc(out, func(v int) bool { return !slices.Contains(st.Pending, v) })
	}
	return out, nil
}

// saveMigrations replaces each pending migration the plan changes.
func (p *Preparer) saveMigrations(ctx context.Context, a *application.Application, plan *Plan, author script.Author) error {
	if p.Migrations == nil {
		return nil
	}
	ms, err := p.Migrations.List(ctx, a.Connection, a.Schema)
	if err != nil {
		return fmt.Errorf("reading the schema's migrations: %w", err)
	}
	for i := range plan.Files {
		f := &plan.Files[i]
		if f.Kind != KindMigration {
			continue
		}
		at := slices.IndexFunc(ms, func(m postgreskit.Migration) bool { return m.Version == f.Version })
		if at < 0 {
			continue
		}
		m := ms[at]
		m.Up, m.Down = f.up, f.down
		m.Checksum, m.Author = postgreskit.ChecksumOf(m.Up, m.Down, m.Transactional), author.Email
		if err := p.stillHeld(ctx, plan, f); err != nil {
			return err
		}
		if _, err := p.Migrations.Put(ctx, m); err != nil {
			return fmt.Errorf("saving migration %d: %w", m.Version, err)
		}
		f.Saved = m.Version
	}
	return nil
}

// stillHeld refuses to replace a migration once the application is not held
// any more: another move may have applied or changed it by then.
func (p *Preparer) stillHeld(ctx context.Context, plan *Plan, f *File) error {
	if p.StillHeld == nil {
		return nil
	}
	if err := p.StillHeld(ctx); err != nil {
		return fmt.Errorf("prepare stopped before migration %d. %s: %w", f.Version, strings.TrimSpace(plan.savedSoFar()+" Prepare again"), err)
	}
	return nil
}
