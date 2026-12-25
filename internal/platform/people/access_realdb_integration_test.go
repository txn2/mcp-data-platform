//go:build integration

package people_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
)

func TestTheAccessOfSeveralPeopleIsOneChange_RealDB(t *testing.T) {
	svc := adminService(t)
	ctx := context.Background()
	by := "boss@example.com"
	on, off := true, false
	all := []string{"ana@example.com", "bo@example.com", "cy@example.com"}

	_, err := svc.EditAccess(ctx, people.Edit{People: all, NoAccess: &on, By: by})
	assert.True(t, lastAdmin(err), "%v", err)
	got, err := svc.Store.Access(ctx, all)
	require.NoError(t, err)
	for _, a := range got {
		assert.False(t, a.NoAccess, "refused for one is refused for all")
	}

	first, err := svc.EditAccess(ctx, people.Edit{People: all, Add: []string{"admin"}, By: by})
	require.NoError(t, err)
	assert.Len(t, first.Before, 3)
	second, err := svc.EditAccess(ctx, people.Edit{People: all, Add: []string{"admin"}, By: "other@example.com"})
	require.NoError(t, err)
	assert.Empty(t, second.Before, "nothing changed for any of them")
	held, err := svc.Store.AssignedPersonas(ctx, "cy@example.com")
	require.NoError(t, err)
	assert.Equal(t, by, held[0].By)
	at := held[0].At

	removed, err := svc.EditAccess(ctx, people.Edit{People: []string{"cy@example.com"}, Remove: []string{"admin"}, NoAccess: &on, By: "other@example.com"})
	require.NoError(t, err)
	require.NoError(t, svc.UndoAccess(ctx, removed))
	held, err = svc.Store.AssignedPersonas(ctx, "cy@example.com")
	require.NoError(t, err)
	require.Len(t, held, 1)
	assert.Equal(t, by, held[0].By, "who gave it stays")
	assert.True(t, at.Equal(*held[0].At))

	require.NoError(t, svc.AddRole(ctx, "bo@example.com", "extra", by))
	var stale *basedon.StaleError
	require.ErrorAs(t, svc.UndoAccess(ctx, first), &stale, "one of them was changed since")
	_, err = svc.EditAccess(ctx, people.Edit{People: []string{"nobody@example.com"}, NoAccess: &off})
	require.ErrorIs(t, err, people.ErrNoPerson)
	_, err = svc.EditAccess(ctx, people.Edit{People: all, Add: []string{"nothing"}})
	require.Error(t, err)

	edited, err := svc.EditAccess(ctx, people.Edit{People: []string{"bo@example.com"}, RemoveRoles: []string{"extra"}, AddRoles: []string{"more"}, By: by})
	require.NoError(t, err)
	require.NoError(t, svc.UndoAccess(ctx, edited))
	roles, err := svc.Store.AssignedRoles(ctx, "bo@example.com")
	require.NoError(t, err)
	require.Len(t, roles, 1)
	assert.Equal(t, by, roles[0].By)
}

func TestSomebodyInvitedDoesNotReplaceTheLastAdministrator_RealDB(t *testing.T) {
	svc := adminService(t)
	ctx := context.Background()
	require.NoError(t, svc.AddPerson(ctx, people.NewPerson{Email: "new@example.com", Personas: []string{"admin"}, By: "x"}))
	require.NoError(t, svc.SetNoAccess(ctx, "bo@example.com", true, "x"))
	err := svc.SetNoAccess(ctx, "ana@example.com", true, "x")
	assert.True(t, lastAdmin(err), "%v", err)
}

func TestPeopleAreAddedTogetherAndTakenBack_RealDB(t *testing.T) {
	svc := adminService(t)
	ctx := context.Background()
	_, err := svc.AddAlias(ctx, "cy@example.com", "cy.other@example.com", "x")
	require.NoError(t, err)
	all := []people.NewPerson{
		{Email: "One@Example.com", FirstName: "One"}, {Email: "two@example.com"}, {Email: "bo@example.com", FirstName: "Not Bo"}, {Email: "cy.other@example.com"},
	}
	_, err = svc.AddPeople(ctx, append(all, people.NewPerson{Email: "nonsense"}), nil, "x")
	require.Error(t, err)
	done, err := svc.AddPeople(ctx, all, []string{"sales"}, "x")
	require.NoError(t, err)
	assert.Equal(t, []string{"one@example.com", "two@example.com"}, done.Added)
	assert.True(t, done.Known["bo@example.com"].Person)
	assert.True(t, done.Known["cy.other@example.com"].Alias)
	assert.Equal(t, []string{"sales"}, svc.Resolver.Assigned("two@example.com"))
	assert.Empty(t, svc.Resolver.Assigned("bo@example.com"))

	db := svc.Store.(*people.Store)
	_, err = svc.EditAccess(ctx, people.Edit{People: []string{"one@example.com"}, AddRoles: []string{"more"}, By: "x"})
	require.NoError(t, err)
	bo, err := db.Access(ctx, []string{"bo@example.com"})
	require.NoError(t, err)
	gone, err := svc.DropAdded(ctx, append(done.Was, bo...))
	require.NoError(t, err)
	assert.Equal(t, []string{"two@example.com"}, gone, "somebody who signed in, or has another access since, stays")
	left, err := db.Directory(ctx, "")
	require.NoError(t, err)
	assert.Len(t, left, 4)
	assert.Equal(t, []string{"sales"}, svc.Resolver.Assigned("one@example.com"))
}
