//go:build integration

package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// appMoves is an application that keeps its migrations under app and has an
// environment in app_dev.
type appMoves struct {
	busy, lost error
	held       int
}

func (m *appMoves) install(tk *Toolkit) {
	tk.SetMoves(Moves{
		Hold: func(ctx context.Context, _, _ string) (context.Context, func(), error) {
			if m.busy != nil {
				return nil, nil, m.busy
			}
			m.held++
			return ctx, func() { m.held-- }, nil
		},
		Still:   func(context.Context) error { return m.lost },
		Schemas: func(context.Context, string, string) ([]string, error) { return []string{"app", "app_dev"}, nil },
	})
}

// TestSchemaIsHeldForItsApplication_RealDB: a migration that an environment
// has applied is not replaced, an environment's schema takes none of its own,
// and while the application moves nothing is added, applied or taken back
// (#3584).
func TestSchemaIsHeldForItsApplication_RealDB(t *testing.T) {
	onTargets(t, func(t *testing.T) {
		tk, store := newSchemaTarget(t, nil)
		ctx := admin()
		m := &appMoves{}
		m.install(tk)
		add := func(schemaName string, version int, up string) schemaInput {
			return schemaInput{Command: schemaAdd, Schema: schemaName, Version: version, Name: "m", Up: up, Down: "DROP TABLE t"}
		}
		schema(t, ctx, tk, add("app", 1, "CREATE TABLE t (id int)"), false)
		if _, err := tk.Apply(ctx, ApplyOptions{Connection: "target", Schema: "app_dev", Actor: "admin@example.com"}, store.migrations); err != nil {
			t.Fatal(err)
		}
		refused := func(in schemaInput, want string) {
			t.Helper()
			if out := schema(t, ctx, tk, in, true); !strings.Contains(out["error"].(string), want) {
				t.Errorf("%s: %v; want %q", in.Command, out, want)
			}
		}
		refused(add("app", 1, "CREATE TABLE t (id bigint)"), "applied")
		refused(add("app_dev", 2, "CREATE TABLE u (id int)"), `kept under "app"`)
		if got := store.migrations[0].Up; !strings.Contains(got, "id int") {
			t.Errorf("the migration dev applied is now %q", got)
		}

		m.busy = errors.New("another move runs")
		refused(add("app", 2, "CREATE TABLE u (id int)"), "another move runs")
		refused(schemaInput{Command: schemaApply, Schema: "app"}, "another move runs")
		m.busy = nil
		schema(t, ctx, tk, schemaInput{Command: schemaApply, Schema: "app"}, false)
		m.busy = errors.New("another move runs")
		refused(schemaInput{Command: schemaDown, Schema: "app"}, "another move runs")

		m.busy, m.lost = nil, errors.New("the hold ended")
		refused(schemaInput{Command: schemaDown, Schema: "app"}, "the hold ended")
		if n := count(t, tk, "app.t"); n != "0" {
			t.Errorf("app.t is gone: %s", n)
		}
		if m.held != 0 {
			t.Errorf("%d holds were not given back", m.held)
		}
	})
}
