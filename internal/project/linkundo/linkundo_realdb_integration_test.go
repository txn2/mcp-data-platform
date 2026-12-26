//go:build integration

package linkundo

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/project/projecttest"
	"github.com/txn2/mcp-data-platform/internal/site/sitestore"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/siteteam"
	"github.com/txn2/mcp-data-platform/internal/site/teamgrant"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
)

type everything struct{}

func (everything) Resolve(_ context.Context, _ project.Actor, kind string, ids []string) (map[string]project.Item, error) {
	out := map[string]project.Item{}
	for _, id := range ids {
		out[id] = project.Item{Kind: kind, ID: id, Name: id}
	}
	return out, nil
}

// TestASiteGoesBackWithItsTeamsAccessRealDB (#3317): by the Member who took it
// out, who could not give that access themselves; not once they are off the
// team, and not over what was done since.
func TestASiteGoesBackWithItsTeamsAccessRealDB(t *testing.T) {
	db, ctx := testdb.New(t), context.Background()
	priya, sam := project.Actor{Email: "priya@example.com"}, project.Actor{Email: "sam@example.com"}
	store, sites := projectstore.New(db), sitestore.New(db)
	teams := &siteteam.Service{Sites: &sitesvc.Service{Store: sites}, Store: sites}
	svc := &project.Service{Repo: store, Items: everything{}, Unlinked: func(ctx context.Context, _ project.Actor, id string, links []project.Link) {
		teams.Unlinked(ctx, sitesvc.Actor{}, id, links[0].ItemID)
	}}
	require.NoError(t, store.Insert(ctx, &project.Project{ID: "prj_h", Name: "Harbor Street", Status: project.StatusActive}, project.Member{Email: priya.Email, Role: project.RoleLead, AddedBy: priya.Email}))
	_, err := svc.SetMember(ctx, priya, "prj_h", project.MemberInput{Email: sam.Email, Role: project.RoleMember}, nil)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO sites (id, name, owner_email, created_by) VALUES ('st_1', 'harbor-street', 'priya@example.com', 'priya@example.com')`)
	require.NoError(t, err)
	require.NoError(t, svc.Link(ctx, priya, "prj_h", project.KindSite, "harbor-street"))
	granted := teamgrant.Grant{ProjectID: "prj_h", Level: "view", Environments: []string{"staging"}, GrantedBy: priya.Email}
	require.NoError(t, sites.SetTeamGrant(ctx, "st_1", &granted))

	steps, caller := undo.New(db), sam
	links := &Service{
		DB: db, Projects: svc, Steps: steps, Actor: func(context.Context) (project.Actor, bool) { return caller, true },
		Access: func(ctx context.Context, projectID, site string) (json.RawMessage, error) {
			if g := teams.Held(ctx, projectID, site); g != nil {
				return json.Marshal(g)
			}
			return nil, nil
		},
		Stands: func(ctx context.Context, site string, access json.RawMessage) (bool, error) {
			var k siteteam.Kept
			require.NoError(t, json.Unmarshal(access, &k))
			return teams.StillTheirs(ctx, site, k)
		},
		GiveBack: func(ctx context.Context, _ project.Actor, site string, access json.RawMessage) error {
			var k siteteam.Kept
			require.NoError(t, json.Unmarshal(access, &k))
			return teams.Relinked(ctx, sitesvc.Actor{}, site, k.Grant)
		},
	}
	links.Register()
	linked := func() int {
		got, err := store.Links(ctx, []string{"prj_h"})
		require.NoError(t, err)
		return len(got)
	}

	_, err = links.TakeOut(ctx, project.Actor{Email: "other@example.com"}, "prj_h", project.KindSite, "harbor-street")
	require.ErrorIs(t, err, project.ErrNotFound)
	ticket, err := links.TakeOut(ctx, sam, "prj_h", project.KindSite, "harbor-street")
	require.NoError(t, err)
	assert.Zero(t, linked())
	assert.Nil(t, teams.Held(ctx, "prj_h", "harbor-street"))
	require.ErrorIs(t, undotest.TakeOn(ctx, steps, ticket.ID, priya.Email), undo.ErrNotThere, "only who took it out")
	require.NoError(t, undotest.TakeOn(ctx, steps, ticket.ID, sam.Email))
	assert.Equal(t, 1, linked())
	back := teams.Held(ctx, "prj_h", "harbor-street")
	require.NotNil(t, back)
	assert.Equal(t, []any{"view", []string{"staging"}, priya.Email}, []any{back.Level, back.Environments, back.GrantedBy})

	ticket, err = links.TakeOut(ctx, sam, "prj_h", project.KindSite, "harbor-street")
	require.NoError(t, err)
	require.NoError(t, svc.Link(ctx, priya, "prj_h", project.KindSite, "harbor-street"))
	require.ErrorIs(t, undotest.TakeOn(ctx, steps, ticket.ID, sam.Email), undo.ErrChanged, "someone added it again")
	assert.Nil(t, teams.Held(ctx, "prj_h", "harbor-street"))

	// Sam opened the site as part of the team only, and it goes back all the same;
	// with a new owner, or made again under its name, nothing of before does.
	svc.Items = projecttest.Items{Open: map[string][]string{priya.Email: {"site/harbor-street"}}}
	for _, since := range []string{`UPDATE sites SET owner_email = 'lena@example.com' WHERE id = 'st_1'`, `UPDATE sites SET id = 'st_2'`, `DELETE FROM sites`} {
		require.NoError(t, sites.SetTeamGrant(ctx, "st_1", &granted))
		ticket, err = links.TakeOut(ctx, sam, "prj_h", project.KindSite, "harbor-street")
		require.NoError(t, err)
		require.NoError(t, undotest.TakeOn(ctx, steps, ticket.ID, sam.Email))
		require.NotNil(t, teams.Held(ctx, "prj_h", "harbor-street"))

		ticket, err = links.TakeOut(ctx, sam, "prj_h", project.KindSite, "harbor-street")
		require.NoError(t, err)
		_, err = db.Exec(since)
		require.NoError(t, err)
		require.ErrorIs(t, undotest.TakeOn(ctx, steps, ticket.ID, sam.Email), undo.ErrChanged, since)
		assert.Zero(t, linked(), since)
		assert.Nil(t, teams.Held(ctx, "prj_h", "harbor-street"), since)
		_, err = db.Exec(`DELETE FROM sites`)
		require.NoError(t, err)
		_, err = db.Exec(`INSERT INTO sites (id, name, owner_email, created_by) VALUES ('st_1', 'harbor-street', 'priya@example.com', 'priya@example.com')`)
		require.NoError(t, err)
		require.NoError(t, svc.Link(ctx, priya, "prj_h", project.KindSite, "harbor-street"))
	}
	svc.Items = everything{}

	ticket, err = links.TakeOut(ctx, sam, "prj_h", project.KindSite, "harbor-street")
	require.NoError(t, err)
	require.NoError(t, svc.RemoveMember(ctx, priya, "prj_h", sam.Email, ""))
	require.ErrorIs(t, undotest.TakeOn(ctx, steps, ticket.ID, sam.Email), undo.ErrNotAllowed)
	assert.Zero(t, linked())
}

// TestAnItemGoesBackIfItCanBeOpenedNowRealDB (#3317): one that was closed to the
// person since stays out, and one they could not open gives nothing to undo.
func TestAnItemGoesBackIfItCanBeOpenedNowRealDB(t *testing.T) {
	db, ctx := testdb.New(t), context.Background()
	priya := project.Actor{Email: "priya@example.com"}
	store := projectstore.New(db)
	may := projecttest.Items{Open: map[string][]string{priya.Email: {"asset/plan"}}}
	svc := &project.Service{Repo: store, Items: may}
	require.NoError(t, store.Insert(ctx, &project.Project{ID: "prj_h", Name: "Harbor Street", Status: project.StatusActive}, project.Member{Email: priya.Email, Role: project.RoleLead, AddedBy: priya.Email}))
	steps := undo.New(db)
	links := &Service{DB: db, Projects: svc, Steps: steps, Actor: func(context.Context) (project.Actor, bool) { return priya, true }}
	links.Register()
	require.NoError(t, svc.Link(ctx, priya, "prj_h", project.KindAsset, "plan"))
	ticket, err := links.TakeOut(ctx, priya, "prj_h", project.KindAsset, "plan")
	require.NoError(t, err)

	may.Open[priya.Email] = nil
	require.ErrorIs(t, undotest.TakeOn(ctx, steps, ticket.ID, priya.Email), undo.ErrNotAllowed)
	got, err := store.Links(ctx, []string{"prj_h"})
	require.NoError(t, err)
	assert.Empty(t, got)
	may.Open[priya.Email] = []string{"asset/plan"}
	require.NoError(t, undotest.TakeOn(ctx, steps, ticket.ID, priya.Email), "they may again")

	may.Open[priya.Email] = nil
	ticket, err = links.TakeOut(ctx, priya, "prj_h", project.KindAsset, "plan")
	require.NoError(t, err)
	assert.Nil(t, ticket)
}

// TestALinkedPageIsALeadsToTakeOutRealDB (#3323): a Member is refused, and
// nothing they could take back is kept; whoever added a page takes it out again
// for as long as that can be undone.
func TestALinkedPageIsALeadsToTakeOutRealDB(t *testing.T) {
	db, ctx := testdb.New(t), context.Background()
	priya, sam := project.Actor{Email: "priya@example.com"}, project.Actor{Email: "sam@example.com"}
	store := projectstore.New(db)
	svc := &project.Service{Repo: store, Items: everything{}}
	require.NoError(t, store.Insert(ctx, &project.Project{ID: "prj_h", Name: "Harbor Street", Status: project.StatusActive}, project.Member{Email: priya.Email, Role: project.RoleLead, AddedBy: priya.Email}))
	_, err := svc.SetMember(ctx, priya, "prj_h", project.MemberInput{Email: sam.Email, Role: project.RoleMember}, nil)
	require.NoError(t, err)
	steps, caller := undo.New(db), priya
	links := &Service{DB: db, Projects: svc, Steps: steps, Actor: func(context.Context) (project.Actor, bool) { return caller, true }}
	links.Register()

	require.NoError(t, svc.Link(ctx, priya, "prj_h", project.KindKnowledgePage, "kp_1"))
	require.NoError(t, svc.Link(ctx, sam, "prj_h", project.KindKnowledgePage, "kp_1"), "adding it again changes nothing")
	_, err = links.TakeOut(ctx, sam, "prj_h", project.KindKnowledgePage, "kp_1")
	require.ErrorContains(t, err, "only a Lead takes a page from Knowledge out")
	ticket, err := links.TakeOut(ctx, priya, "prj_h", project.KindKnowledgePage, "kp_1")
	require.NoError(t, err)
	require.NoError(t, undotest.TakeOn(ctx, steps, ticket.ID, priya.Email))

	require.NoError(t, svc.Link(ctx, sam, "prj_h", project.KindKnowledgePage, "kp_2"))
	_, err = db.Exec(`UPDATE project_links SET linked_at = NOW() - interval '11 minutes' WHERE item_id = 'kp_2'`)
	require.NoError(t, err)
	_, err = links.TakeOut(ctx, sam, "prj_h", project.KindKnowledgePage, "kp_2")
	require.ErrorContains(t, err, "only a Lead")
	_, err = db.Exec(`UPDATE project_links SET linked_at = NOW() WHERE item_id = 'kp_2'`)
	require.NoError(t, err)
	_, err = links.TakeOut(ctx, sam, "prj_h", project.KindKnowledgePage, "kp_2")
	require.NoError(t, err)
}
