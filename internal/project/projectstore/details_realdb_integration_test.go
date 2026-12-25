//go:build integration

package projectstore

import (
	"cmp"
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

const (
	priya = "priya@example.com"
	sam   = "sam@example.com"
)

func made(t *testing.T, s *Store, id, name, parent string) *project.Project {
	t.Helper()
	p := &project.Project{ID: id, Name: name, Status: project.StatusActive, ParentID: parent, CreatedBy: priya}
	require.NoError(t, s.Insert(context.Background(), p, project.Member{Email: priya, Role: project.RoleLead, AddedBy: priya}))
	got, err := s.Get(context.Background(), id)
	require.NoError(t, err)
	return got
}

// TestTwoPeopleSavingAProjectNoticeEachOtherRealDB (#3328): the second of two
// saves from the same page is refused and names the first, and arranging the
// project's pages is not such a change.
func TestTwoPeopleSavingAProjectNoticeEachOtherRealDB(t *testing.T) {
	s, ctx := New(testdb.New(t)), context.Background()
	opened := made(t, s, "prj_a", "Harbor Street", "")
	require.NotEmpty(t, opened.Version)
	require.NoError(t, s.SetPageArrangement(ctx, "prj_a", []string{"kp_1"}, ""))

	first, err := s.Update(basedon.With(ctx, opened.Version), "prj_a", project.Patch{Description: new("The new store at the harbor.")}, sam)
	require.NoError(t, err)
	assert.NotEqual(t, opened.Version, first.Version)

	var stale *basedon.StaleError
	_, err = s.Update(basedon.With(ctx, opened.Version), "prj_a", project.Patch{Name: new("Harbor Street store")}, priya)
	require.ErrorAs(t, err, &stale)
	assert.Equal(t, sam, stale.By)
	assert.False(t, stale.At.IsZero())
	got, err := s.Get(ctx, "prj_a")
	require.NoError(t, err)
	assert.Equal(t, "Harbor Street", got.Name)
	assert.Equal(t, "The new store at the harbor.", got.Description)
	assert.Equal(t, first.Version, got.Version)
}

// meanwhile is the store, with somebody else's change made between what the
// service reads and what it writes.
type meanwhile struct {
	*Store
	other func()
}

func (m meanwhile) Update(ctx context.Context, id string, in project.Patch, by string) (*project.Project, error) {
	m.other()
	return m.Store.Update(ctx, id, in, by)
}

// TestAChangeWritesOnlyWhatItNamesRealDB (#3328): a description saved while
// somebody moves and renames the project leaves both as they are.
func TestAChangeWritesOnlyWhatItNamesRealDB(t *testing.T) {
	s, ctx := New(testdb.New(t)), context.Background()
	made(t, s, "prj_top", "Store openings", "")
	made(t, s, "prj_a", "Harbor Street", "")
	svc := &project.Service{Repo: meanwhile{s, func() {
		_, err := s.Update(ctx, "prj_a", project.Patch{Parent: new("prj_top"), Name: new("Harbor")}, sam)
		require.NoError(t, err)
	}}}
	got, err := svc.Update(ctx, project.Actor{Email: "alex@example.com", Admin: true}, "prj_a", project.Patch{Description: new("The new store.")})
	require.NoError(t, err)
	held, err := s.Get(ctx, "prj_a")
	require.NoError(t, err)
	assert.Equal(t, held.Version, got.Version)
	assert.Equal(t, []string{"Harbor", "The new store.", "prj_top"}, []string{held.Name, held.Description, held.ParentID})
}

// refusedOnce is the words of the one refusal among two changes.
func refusedOnce(t *testing.T, errs [2]error) string {
	t.Helper()
	require.True(t, (errs[0] == nil) != (errs[1] == nil), "one of the two is made: %v", errs)
	var refused *project.RefusedError
	require.ErrorAs(t, cmp.Or(errs[0], errs[1]), &refused)
	return refused.Msg
}

// TestTwoMovesAtOnceMakeNoCircleRealDB (#3328): each fits the tree as it was,
// and the second is asked again as the first left it.
func TestTwoMovesAtOnceMakeNoCircleRealDB(t *testing.T) {
	db, ctx := testdb.New(t), context.Background()
	s := New(db)
	for _, id := range []string{"prj_a", "prj_b", "prj_c", "prj_d"} {
		made(t, s, id, id, "")
	}
	under := func(id, parent string) func() error {
		return func() error { _, err := s.Update(ctx, id, project.Patch{Parent: &parent}, priya); return err }
	}
	const tree = `SELECT pg_advisory_xact_lock(hashtextextended('project_tree', 0))`
	assert.Contains(t, refusedOnce(t, testdb.AtOnce(t, db, tree, under("prj_a", "prj_b"), under("prj_b", "prj_a"))), "under itself")

	// Four in one line are too deep, whichever pair comes first.
	_, err := db.Exec(`UPDATE projects SET parent_id = CASE id WHEN 'prj_b' THEN 'prj_a' WHEN 'prj_d' THEN 'prj_c' END`)
	require.NoError(t, err)
	made(t, s, "prj_e", "prj_e", "")
	assert.Contains(t, refusedOnce(t, testdb.AtOnce(t, db, tree, under("prj_c", "prj_e"), under("prj_e", "prj_b"))), "levels deep")
	require.Error(t, s.Insert(ctx, &project.Project{ID: "prj_f", Name: "f", Status: project.StatusActive, ParentID: "prj_gone"}, project.Member{Email: priya, Role: project.RoleLead}))
}

// TestTwoLeadsLeavingAtOnceRealDB (#3316): one of them stays, whether they go or
// become a Member.
func TestTwoLeadsLeavingAtOnceRealDB(t *testing.T) {
	db, ctx := testdb.New(t), context.Background()
	s := New(db)
	made(t, s, "prj_a", "Harbor Street", "")
	lead := func(who, role string) error {
		_, err := s.SetMembers(ctx, []project.Member{{ProjectID: "prj_a", Email: who, Role: role, AddedBy: who}})
		return err
	}
	leave := func(who string) func() error {
		return func() error { _, err := s.RemoveMember(ctx, "prj_a", who, "", who); return err }
	}
	const team = `SELECT 1 FROM projects WHERE id = 'prj_a' FOR UPDATE`
	require.NoError(t, lead(sam, project.RoleLead))
	assert.Contains(t, refusedOnce(t, testdb.AtOnce(t, db, team, leave(priya), leave(sam))), "is the last named Lead of Harbor Street")
	require.NoError(t, lead(priya, project.RoleLead))
	require.NoError(t, lead(sam, project.RoleLead))
	assert.Contains(t, refusedOnce(t, testdb.AtOnce(t, db, team, leave(priya), func() error { return lead(sam, project.RoleMember) })), "is the last named Lead")
	var n int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM project_members WHERE role = 'lead'`).Scan(&n))
	assert.Equal(t, 1, n)
}

// TestADeletedProjectIsRememberedForItsTeamRealDB (#3316): the people its team
// and the team above it named read that it was deleted, and nobody else does.
func TestADeletedProjectIsRememberedForItsTeamRealDB(t *testing.T) {
	s, ctx := New(testdb.New(t)), context.Background()
	made(t, s, "prj_up", "Store openings", "")
	made(t, s, "prj_a", "Harbor Street", "prj_up")
	_, err := s.SetMembers(ctx, []project.Member{
		{ProjectID: "prj_up", Persona: "analyst", Role: project.RoleViewer, AddedBy: priya},
		{ProjectID: "prj_a", Email: "Sam@Example.com", Role: project.RoleMember, AddedBy: priya},
	})
	require.NoError(t, err)
	require.NoError(t, s.Delete(ctx, "prj_a", priya))

	for _, who := range []project.Actor{{Email: sam}, {Email: "new@example.com", Personas: []string{"analyst"}}, {Email: "root@example.com", Admin: true}} {
		gone, err := s.Deleted(ctx, who, "prj_a")
		require.NoError(t, err)
		require.NotNil(t, gone, who.Email)
		assert.Equal(t, "Harbor Street", gone.Name)
		assert.Equal(t, priya, gone.By)
	}
	for _, who := range []project.Actor{{Email: "other@example.com", Personas: []string{"finance"}}, {}, {Email: "guest@example.com", Personas: []string{"analyst"}, External: true}} {
		_, err := s.Deleted(ctx, who, "prj_a")
		require.ErrorIs(t, err, project.ErrNotFound, who.Email)
	}
	_, err = s.Deleted(ctx, project.Actor{Email: priya}, "prj_never")
	require.ErrorIs(t, err, project.ErrNotFound)
}

// TestLinesOfATeamAreAddedTogetherRealDB (#3327): one line that cannot be
// stored leaves the team as it was.
func TestLinesOfATeamAreAddedTogetherRealDB(t *testing.T) {
	s, ctx := New(testdb.New(t)), context.Background()
	made(t, s, "prj_a", "Harbor Street", "")
	_, err := s.SetMembers(ctx, []project.Member{
		{ProjectID: "prj_a", Email: sam, Role: project.RoleMember, AddedBy: priya},
		{ProjectID: "prj_a", Email: "zoe@example.com", Role: "owner", AddedBy: priya},
	})
	require.Error(t, err)
	team, err := s.Members(ctx, []string{"prj_a"})
	require.NoError(t, err)
	assert.Len(t, team["prj_a"], 1)
}

// TestARelationReadsFromBothSidesRealDB (#3328): each side keeps its own words,
// whichever of the two projects the relation was made from.
func TestARelationReadsFromBothSidesRealDB(t *testing.T) {
	s, ctx := New(testdb.New(t)), context.Background()
	made(t, s, "prj_a", "Harbor Street", "")
	made(t, s, "prj_b", "Website", "")
	svc := &project.Service{Repo: s}
	who := project.Actor{Email: priya}
	words := func(id string) (string, string) {
		v, err := svc.Get(ctx, who, id)
		require.NoError(t, err)
		require.Len(t, v.Related, 1)
		return v.Related[0].Label, v.Related[0].LabelOther
	}
	for _, from := range [][2]string{{"prj_a", "prj_b"}, {"prj_b", "prj_a"}} {
		require.NoError(t, svc.Relate(ctx, who, project.Relation{A: from[0], B: from[1], Label: "Needs", LabelOther: "Is needed by"}))
		here, there := words(from[0])
		assert.Equal(t, []string{"Needs", "Is needed by"}, []string{here, there})
		here, there = words(from[1])
		assert.Equal(t, []string{"Is needed by", "Needs"}, []string{here, there})
	}
	require.NoError(t, svc.Relate(ctx, who, project.Relation{A: "prj_b", B: "prj_a", Label: "same client"}))
	here, _ := words("prj_a")
	assert.Equal(t, "same client", here, "a relation with one text reads the same on both sides, as before")
}
