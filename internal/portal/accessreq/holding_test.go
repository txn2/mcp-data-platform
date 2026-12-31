package accessreq

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/holder"
	"github.com/txn2/mcp-data-platform/internal/waitson"
	"github.com/txn2/mcp-data-platform/internal/waitson/holding"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// hands is whose each request is by hand.
type hands struct {
	of  map[string]string
	err error
}

func (h *hands) States(_ context.Context, _ string, ids []string) (map[string]holding.State, error) {
	out := map[string]holding.State{}
	for id, who := range h.of {
		if slices.Contains(ids, id) {
			out[id] = holding.State{Seq: 1, Holder: who, Why: waitson.Taken, By: who, At: time.Now()}
		}
	}
	return out, h.err
}

func (h *hands) Held(_ context.Context, _, email string) (ids []string, err error) {
	for id, who := range h.of {
		if who == email {
			ids = append(ids, id)
		}
	}
	return ids, h.err
}

const (
	owner = "sam@example.com"
	helps = "lena@example.com"
	root  = "root@example.com"
	asker = "kim@example.com"
)

// handed is a deployment where Lena may give access to what Sam owns, with a
// request for Sam's asset, one for the portal and one for an item that is gone.
func handed() (Deps, *memRequests, *hands) {
	at := time.Now().Add(-time.Hour)
	request := func(id, kind, target, of string) *Request {
		return &Request{ID: id, TargetType: kind, TargetID: target, RequesterEmail: asker, OwnerEmail: of, owner: of, Status: StatusPending, CreatedAt: at}
	}
	gone := request("ar_gone", TargetAsset, "a_gone", owner)
	gone.Gone = true
	store := &memRequests{rows: []*Request{request("ar_item", TargetAsset, "a1", owner), request("ar_portal", TargetPortal, TargetPortal, ""), gone}}
	h := &hands{of: map[string]string{}}
	gives := func(email, _, id string) bool { return id == "a1" && slices.Contains([]string{owner, helps}, email) }
	return Deps{
		Store: store, Holdings: h,
		IsAdmin: func(u *access.User) bool { return u != nil && u.Email == root },
		Left:    func(email string) bool { return email == "left@example.com" },
		Resolve: func(_ context.Context, _, id string) (Target, error) {
			if id != "a1" {
				return Target{}, errDown
			}
			return Target{Name: "Totals", OwnerEmail: owner}, nil
		},
		MayGive: func(_ context.Context, u *access.User, kind, id string) bool { return gives(u.Email, kind, id) },
		Days:    func(context.Context) holding.Days { return holding.Days{Show: 3} },
		Others: func(context.Context) Others {
			return Others{
				Admin: func(email string) bool { return email == root }, Gives: gives,
				All: func(kind, _ string) []string {
					if kind == "" {
						return []string{root}
					}
					return []string{root, "Lena@example.com", owner, asker, "left@example.com"}
				},
			}
		},
	}, store, h
}

func ids(t *testing.T, d Deps, email string) (mine []string, queues map[string]int) {
	t.Helper()
	found, err := d.Waits(t.Context(), &access.User{Email: email}, 10)
	require.NoError(t, err)
	mine, queues = make([]string, 0, len(found.Entries)), map[string]int{}
	for _, e := range found.Entries {
		mine = append(mine, e.ID)
	}
	for _, q := range found.Queues {
		queues[q.Name] = q.Total
	}
	return mine, queues
}

// TestWaits_FollowsWhoHasIt (#3710): a request waits on who took it, and on them no
// more once they may not answer it.
func TestWaits_FollowsWhoHasIt(t *testing.T) {
	d, _, h := handed()
	mine, queues := ids(t, d, owner)
	assert.ElementsMatch(t, []string{"ar_item", "ar_gone"}, mine)
	assert.Empty(t, queues)
	_, queues = ids(t, d, root)
	assert.Equal(t, map[string]int{waitson.Administrators: 1}, queues, "what no owner can answer")

	h.of["ar_item"], h.of["ar_portal"] = helps, root
	mine, _ = ids(t, d, helps)
	assert.Equal(t, []string{"ar_item"}, mine)
	mine, queues = ids(t, d, owner)
	assert.Equal(t, []string{"ar_gone"}, mine)
	assert.Equal(t, map[string]int{waitson.Approvers: 1}, queues, "they may answer it still")
	mine, _ = ids(t, d, root)
	assert.Equal(t, []string{"ar_portal"}, mine)

	h.of["ar_item"] = "omar@example.com"
	mine, _ = ids(t, d, "omar@example.com")
	assert.Empty(t, mine, "they may not give access any more")

	h.err = errDown
	_, err := d.Waits(t.Context(), &access.User{Email: owner}, 10)
	require.ErrorIs(t, err, errDown)
}

// TestHolding_OpensForWhoAnswers (#3710): not for the person who asks, nor for
// anybody who may not answer; one that ended says how.
func TestHolding_OpensForWhoAnswers(t *testing.T) {
	d, store, h := handed()
	kind := Holding(d)
	open := func(email, id string) (*holder.Request, error) {
		r := asked(persona.FullPortalAccess())
		if email == "" {
			return kind.Open(r, id)
		}
		return kind.Open(r.WithContext(access.ContextWithUser(r.Context(), &access.User{Email: email})), id)
	}
	for _, c := range [][2]string{{"", "ar_item"}, {asker, "ar_item"}, {"omar@example.com", "ar_item"}, {owner, "ar_none"}, {owner, "ar_portal"}} {
		_, err := open(c[0], c[1])
		require.ErrorIs(t, err, holder.ErrNotFound, "%v", c)
	}
	ext := (&persona.Persona{Name: "client-a", External: true}).PortalPermissions(nil)
	r := asked(ext)
	_, err := kind.Open(r.WithContext(access.ContextWithUser(r.Context(), &access.User{Email: owner})), "ar_item")
	require.ErrorIs(t, err, holder.ErrNotFound)

	h.of["ar_item"] = helps
	got, err := open(owner, "ar_item")
	require.NoError(t, err)
	assert.True(t, got.MayDecide)
	assert.Equal(t, helps, got.Asked.HeldBy())
	assert.Equal(t, []string{helps, root, owner}, got.Asked.All(), "each once, without who asks and who left")
	for email, may := range map[string]bool{owner: true, root: true, asker: false, "left@example.com": false, "omar@example.com": false} {
		assert.Equal(t, may, got.Asked.May(email), email)
	}
	got, err = open(root, "ar_portal")
	require.NoError(t, err)
	assert.Equal(t, []any{waitson.InQueue(), []string{root}}, []any{got.Asked.On, got.Asked.All()})
	got, err = open(owner, "ar_gone")
	require.NoError(t, err)
	assert.Equal(t, []any{true, false, []string{root, owner}}, []any{got.Asked.May(owner), got.Asked.May(helps), got.Asked.All()}, "of an item that is gone, its owner's")

	for status, says := range map[string]string{
		StatusExpired: "This request ran out, so there is nothing to answer.", StatusApproved: "This request was answered: root@example.com approved it.",
	} {
		store.rows[0].Status, store.rows[0].DecidedBy = status, root
		got, err = open(owner, "ar_item")
		require.NoError(t, err)
		assert.Equal(t, says, got.Ended)
	}
	h.err = errDown
	_, err = open(owner, "ar_gone")
	require.ErrorIs(t, err, errDown)
}

// TestHolding_Pending (#3710): every request that waits, as the platform reminds of
// it: nobody reads it, so nobody is judged by what they hold here.
func TestHolding_Pending(t *testing.T) {
	d, store, h := handed()
	store.rows = append(store.rows, &Request{ID: "ar_unread", TargetType: TargetResource, TargetID: "r1", RequesterEmail: asker, Status: StatusPending})
	kind := Holding(d)
	all, err := kind.Pending(t.Context())
	require.NoError(t, err)
	got := map[string]waitson.On{}
	for _, r := range all {
		got[r.ID] = r.Asked.On
	}
	assert.Equal(t, map[string]waitson.On{
		"ar_item": waitson.ByName(waitson.Owner, TargetAsset, owner), "ar_gone": waitson.ByName(waitson.Owner, TargetAsset, owner), "ar_portal": waitson.InQueue(),
	}, got, "a file that cannot be read has nobody to remind")
	assert.True(t, all[0].Asked.May(helps))
	h.err = errDown
	_, err = kind.Pending(t.Context())
	require.ErrorIs(t, err, errDown)
	d.Store = &failsForAll{store}
	_, err = Holding(d).Pending(t.Context())
	require.ErrorIs(t, err, errDown)

	alone, _, _ := handed()
	alone.Others, alone.Holdings, alone.Days = nil, nil, nil
	all, err = Holding(alone).Pending(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []any{false, []string{}}, []any{all[0].Asked.May(root), all[0].Asked.All()}, "where nobody else is known, nobody else may")
}

// TestHolding_Say (#3710): what a reminder says is asked, and where it is answered.
func TestHolding_Say(t *testing.T) {
	d, store, _ := handed()
	store.rows = append(store.rows, &Request{ID: "ar_section", TargetType: TargetSection, TargetID: "scratch_tables", RequesterEmail: asker, Status: StatusPending})
	for id, want := range map[string]string{
		"ar_item": "kim@example.com requests access to Totals", "ar_gone": "kim@example.com requests access to one of your items",
		"ar_portal": "kim@example.com requests access to the portal", "ar_section": "kim@example.com requests access to Scratch tables",
	} {
		asks, path, err := Holding(d).Say(t.Context(), id)
		require.NoError(t, err)
		assert.Equal(t, []string{want, "/feedback?open=access_request-" + id + "#waiting"}, []string{asks, path})
	}
	_, _, err := Holding(d).Say(t.Context(), "ar_none")
	require.ErrorIs(t, err, ErrNotFound)
}
