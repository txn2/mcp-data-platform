//go:build integration

package people_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

func adminService(t *testing.T) *people.Service {
	t.Helper()
	db := testdb.New(t)
	_, err := db.ExecContext(context.Background(), `INSERT INTO users (email, roles, confirmed, email_verified) VALUES
		('ana@example.com', '["dp_admin"]', true, true), ('bo@example.com', '["dp_admin"]', true, true), ('cy@example.com', '["dp_sales"]', true, true)`)
	require.NoError(t, err)
	reg := persona.NewRegistry()
	require.NoError(t, reg.Register(&persona.Persona{Name: "admin", DisplayName: "Administrators", Roles: []string{"dp_admin"}, Priority: 10}))
	require.NoError(t, reg.Register(&persona.Persona{Name: "sales", Roles: []string{"dp_sales"}}))
	store := people.NewStore(db)
	svc := &people.Service{Store: store, Resolver: people.NewResolver(store), Registry: reg, AdminPersona: "admin", Hold: store.Hold}
	require.NoError(t, svc.Resolver.Reload(context.Background()))
	return svc
}

func lastAdmin(err error) bool {
	var refused *people.RefusalError
	return errors.As(err, &refused) && refused.Code == people.RefusedLastAdmin
}

func TestTwoAdministratorsCannotBothBeTakenAway_RealDB(t *testing.T) {
	svc := adminService(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, email := range []string{"ana@example.com", "bo@example.com"} {
		wg.Go(func() { errs[i] = svc.SetNoAccess(ctx, email, true, "x@example.com") })
	}
	wg.Wait()
	assert.NotEqual(t, lastAdmin(errs[0]), lastAdmin(errs[1]), "one of the two is refused: %v, %v", errs[0], errs[1])
}

func TestEveryWayToLoseTheLastAdministratorIsRefused_RealDB(t *testing.T) {
	svc := adminService(t)
	ctx := context.Background()
	require.NoError(t, svc.SetNoAccess(ctx, "bo@example.com", true, "x@example.com"))
	wrote := false
	write := func(context.Context) error { wrote = true; return nil }
	admin := func(p persona.Persona) people.Change {
		p.Name = "admin"
		return people.Change{Personas: func(r *persona.Registry) { _ = r.Register(&p) }}
	}
	for name, err := range map[string]error{
		"no access":       svc.SetNoAccess(ctx, "ana@example.com", true, "x@example.com"),
		"deleted":         svc.Delete(ctx, "ana@example.com", write),
		"roles":           svc.KeepAnAdmin(ctx, admin(persona.Persona{Roles: []string{"dp_other"}}), write),
		"external":        svc.KeepAnAdmin(ctx, admin(persona.Persona{Roles: []string{"dp_admin"}, External: true}), write),
		"persona deleted": svc.KeepAnAdmin(ctx, people.Change{Personas: func(r *persona.Registry) { _ = r.Unregister("admin") }}, write),
		"other in front": svc.KeepAnAdmin(ctx, people.Change{Personas: func(r *persona.Registry) {
			_ = r.Register(&persona.Persona{Name: "sales", Roles: []string{"dp_admin"}, Priority: 20})
		}}, write),
		"assigned": svc.CheckAdmin(ctx, people.Change{People: func(s *people.Snapshot) { s.NoAccess["ana@example.com"] = true }}),
	} {
		assert.True(t, lastAdmin(err), "%s: %v", name, err)
	}
	assert.False(t, wrote)

	require.NoError(t, svc.AssignPersonas(ctx, "cy@example.com", []string{"admin"}, "x@example.com"))
	require.NoError(t, svc.SetNoAccess(ctx, "ana@example.com", true, "x@example.com"), "cy administers now")
	assert.True(t, lastAdmin(svc.ReturnToIdentityProvider(ctx, "cy@example.com")))
}

func TestAChangeOfAPersonSaysWhatItIsBasedOn_RealDB(t *testing.T) {
	svc := adminService(t)
	ctx := context.Background()
	seen := svc.Version("cy@example.com")
	require.NoError(t, svc.AddRole(basedon.With(ctx, seen), "cy@example.com", "dp_extra", "x@example.com"))
	var stale *basedon.StaleError
	require.ErrorAs(t, svc.RemoveRole(basedon.With(ctx, seen), "cy@example.com", "dp_extra"), &stale)
	require.NoError(t, svc.RemoveRole(basedon.With(ctx, svc.Version("cy@example.com")), "cy@example.com", "dp_extra"))
	assert.Equal(t, seen, svc.Version("cy@example.com"))
}
