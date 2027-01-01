package appgate

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/releasepolicy"
)

const (
	jane  = "jane@example.com"
	envQA = "qa"
)

// queue is the approvals of a deployment: what was approved, asked and used.
type queue struct {
	approved []Approved
	filed    []Move
	used     []string
}

func (q *queue) ApprovedMoves(context.Context, string, string) []Approved { return q.approved }

func (q *queue) UseMove(_ context.Context, _ *sql.Tx, id string) error {
	q.used = append(q.used, id)
	return nil
}

func (*queue) SettleMove(context.Context, string, string, string, int) {}

func (q *queue) FileMove(_ context.Context, _ application.Actor, m Move, _ string) (*Request, error) {
	q.filed = append(q.filed, m)
	return &Request{}, nil
}

// kept is the releases of the application, by number; down fails every read.
type kept struct {
	rels map[int]application.Release
	down error
}

func (k kept) Release(_ context.Context, _ string, n int) (*application.Release, error) {
	r, ok := k.rels[n]
	if !ok {
		return nil, application.ErrNotFound
	}
	return &r, k.down
}

func (k kept) Releases(context.Context, string) ([]application.Release, error) {
	out := make([]application.Release, 0, len(k.rels))
	for _, r := range k.rels {
		out = append(out, r)
	}
	return out, k.down
}

// world is an application with dev at release 2 and prod at release 1, its
// releases, an empty queue, and what its migrations say.
type world struct {
	Gate
	app  *application.Application
	q    *queue
	text *string
}

func newWorld() world {
	q, text := &queue{}, "create orders"
	rels := kept{rels: map[int]application.Release{}}
	for _, n := range []int{1, 2, 3} {
		rels.rels[n] = application.Release{Number: n, MigrationVersion: n, Pins: []application.Pin{
			{Kind: application.KindSite, PartID: application.SitePartID("shop-site", "prod"), Version: n}, {Kind: application.KindScript, PartID: "s1", Version: n},
		}}
	}
	return world{
		Approvals: q, Releases: rels, Digest: func(context.Context, *application.Application, *application.Environment, int) (string, error) {
			if text == "down" {
				return "", errors.New("the store is down")
			}
			return text, nil
		},
		app: &application.Application{ID: "app_1", Name: "shop", OwnerEmail: jane, Schema: "shop", Environments: []application.Environment{
			{Name: "dev", Release: 2}, {Name: "prod", Release: 1},
		}},
		q: q, text: &text,
	}
}

func (w world) promotion(number int) Promotion {
	rel, _ := w.Releases.Release(context.Background(), w.app.ID, number)
	return Promotion{From: &w.app.Environments[0], To: &w.app.Environments[1], Release: rel, Asks: true}
}

// waits is the move err waits for.
func waits(t *testing.T, err error) Move {
	t.Helper()
	var w *WaitingError
	require.ErrorAs(t, err, &w)
	require.ErrorIs(t, err, application.ErrApprovalRequired)
	assert.Equal(t, w.Move, w.Waiting())
	assert.NotEmpty(t, w.Error())
	return w.Move
}

// An agent's move waits only where only people release, and goes ahead with
// the person's yes in their client or an approval of exactly it.
func TestPass(t *testing.T) {
	ctx, w := context.Background(), newWorld()
	dev, agent := &w.app.Environments[0], application.Actor{Email: jane, Agent: true}
	by, err := w.Pass(ctx, agent, w.app, dev, Move{Action: Release})
	require.NoError(t, err)
	assert.Empty(t, by, "anyone releases into dev")

	dev.WhoMayRelease = releasepolicy.People
	by, err = w.Pass(ctx, application.Actor{Email: jane}, w.app, dev, Move{Action: Release})
	require.NoError(t, err)
	assert.Empty(t, by, "a person does")

	_, err = w.Pass(ctx, agent, w.app, dev, Move{Action: Release})
	m := waits(t, err)
	assert.Equal(t, 4, m.Release, "the number it will be recorded under")
	assert.False(t, m.ForAdministrator())

	agent.Decided = m.Key()
	by, err = w.Pass(ctx, agent, w.app, dev, Move{Action: Release})
	require.NoError(t, err)
	assert.Equal(t, DecidedByElicitation, by)

	agent.Decided, w.q.approved = "", []Approved{{ID: "r0", Stamp: "another"}, {ID: "r1", Stamp: m.Stamp}}
	by, err = w.Pass(ctx, agent, w.app, dev, Move{Action: Release})
	require.NoError(t, err)
	assert.Equal(t, DecidedByApproval, by)

	w.Releases = kept{down: errors.New("down")}
	_, err = w.Pass(ctx, agent, w.app, dev, Move{Action: Release})
	assert.Zero(t, waits(t, err).Release, "releases that cannot be read name no move a person approved")

	w.Approvals = nil
	_, err = w.Pass(ctx, agent, w.app, dev, Move{Action: Release})
	require.ErrorIs(t, err, application.ErrApprovalRequired)
	var asked *WaitingError
	assert.NotErrorAs(t, err, &asked)
}

// The owner's promotion waits for an administrator, whoever may release there
// and whatever was accepted in the owner's client. An approval is for the
// release, the text of its migrations and what prod ran, and is carried out
// as the administrator's.
func TestPromote(t *testing.T) {
	ctx, w, owner := context.Background(), newWorld(), application.Actor{Email: jane}
	_, err := w.Promote(ctx, owner, w.app, w.promotion(2))
	m := waits(t, err)
	assert.True(t, m.ForAdministrator())
	assert.Contains(t, m.Question(), "The owner of the application asks to promote release 2 of application shop from dev to prod, which runs release 1 now. It moves site shop-site/prod to its release 2.")

	_, err = w.Ask(ctx, owner, m, "for Monday")
	require.NoError(t, err)
	assert.Equal(t, []Move{m}, w.q.filed)

	owner.Decided = m.Key()
	_, err = w.Promote(ctx, owner, w.app, w.promotion(2))
	waits(t, err)

	w.q.approved = []Approved{{ID: "r1", Stamp: m.Stamp, Release: 2}}
	leave, err := w.Promote(ctx, owner, w.app, w.promotion(2))
	require.NoError(t, err)
	assert.Equal(t, DecidedByApproval, leave.By)
	assert.True(t, leave.Actor.Admin)
	assert.Equal(t, "create orders", leave.Text)
	require.NoError(t, leave.Spend(ctx, nil))
	assert.Equal(t, []string{"r1"}, w.q.used)

	for name, change := range map[string]func(world){
		"another release in prod":     func(w world) { w.app.Environments[1].Release = 3 },
		"another text of a migration": func(w world) { *w.text = "drop orders" },
	} {
		changed := newWorld()
		changed.q.approved = w.q.approved
		change(changed)
		_, err = changed.Promote(ctx, owner, changed.app, changed.promotion(2))
		assert.NotEqual(t, m.Stamp, waits(t, err).Stamp, name)
	}
	_, err = w.Promote(ctx, owner, w.app, w.promotion(3))
	waits(t, err)

	*w.text = "down"
	_, err = w.Promote(ctx, owner, w.app, w.promotion(2))
	require.ErrorContains(t, err, "the store is down")

	w.Approvals = nil
	_, err = w.Promote(ctx, owner, w.app, w.promotion(2))
	require.ErrorIs(t, err, application.ErrNotAllowed)
}

// An administrator's promotion asks nobody and spends nothing.
func TestPromote_AnAdministrators(t *testing.T) {
	w := newWorld()
	p := w.promotion(2)
	p.Asks = false
	leave, err := w.Promote(context.Background(), application.Actor{Email: "ada@example.com", Admin: true}, w.app, p)
	require.NoError(t, err)
	assert.Empty(t, leave.By)
	assert.Empty(t, leave.Text)
	assert.Nil(t, leave.Spend)
	assert.Equal(t, "dev", p.RunsIn())
	assert.Empty(t, w.promotion(3).RunsIn(), "a release dev runs no more")
}

// Ready is what the owner's button promotes: the approved release, also when
// dev runs a newer one, and nothing once it does not fit any more.
func TestReady(t *testing.T) {
	ctx, owner := context.Background(), application.Actor{Email: jane}
	fresh := func() world {
		w := newWorld()
		_, err := w.Promote(ctx, owner, w.app, w.promotion(2))
		w.q.approved = []Approved{{ID: "r0"}, {ID: "r1", Stamp: waits(t, err).Stamp, Release: 2}, {ID: "r2", Stamp: "older", Release: 2}}
		return w
	}
	w := fresh()
	w.app.Environments[0].Release = 3
	require.NotNil(t, w.Ready(ctx, owner, w.app, "prod"))
	assert.Equal(t, "r1", w.Ready(ctx, owner, w.app, "prod").ID)
	assert.Nil(t, w.Ready(ctx, owner, w.app, "dev"), "nothing goes into the first by a promotion")
	assert.Nil(t, w.Ready(ctx, owner, w.app, envQA))
	assert.Nil(t, w.Ready(ctx, application.Actor{Email: "sam@example.com"}, w.app, "prod"), "another person is not told")
	assert.Nil(t, w.Ready(ctx, application.Actor{Email: "ada@example.com", Admin: true}, w.app, "prod"), "an administrator needs none")

	for name, change := range map[string]func(*world){
		"prod runs it already":    func(w *world) { w.app.Environments[1].Release = 2 },
		"the text was changed":    func(w *world) { *w.text = "drop orders" },
		"the text cannot be read": func(w *world) { *w.text = "down" },
		"the release is gone":     func(w *world) { w.Releases = kept{} },
		"no approvals":            func(w *world) { w.Approvals = nil },
	} {
		w := fresh()
		change(&w)
		assert.Nil(t, w.Ready(ctx, owner, w.app, "prod"), name)
	}
	w = fresh()
	w.Approvals = nil
	assert.Nil(t, w.Earlier(ctx, w.app, w.promotion(2), 2))
}

func TestPinsDetail(t *testing.T) {
	assert.Equal(t, "script s1 at version 2, asset a1 at version 5", PinsDetail([]application.Pin{
		{Kind: application.KindScript, PartID: "s1", Version: 2}, {Kind: application.KindAsset, PartID: "a1", Version: 5},
	}))
}

func TestAsk_NoQueue(t *testing.T) {
	_, err := Gate{}.Ask(context.Background(), application.Actor{}, Move{}, "")
	require.Error(t, err)
}

func TestMoveQuestion_Forms(t *testing.T) {
	back := Move{Action: Rollback, App: "a", Environment: "prod", Release: 1, Running: 3}
	assert.Contains(t, back.Question(), "back from release 3 to release 1. An approval is for this one move")
	back.Name = "first\nrelease " + strings.Repeat("x", 90)
	assert.Contains(t, back.Question(), `to release 1 ("first release `+strings.Repeat("x", 66)+`…").`)
	q := Move{Action: Release, App: "a", Environment: "prod", Release: 4, Running: 3, Detail: "script x at version 2", Migrations: 7}.Question()
	assert.Contains(t, q, "It pins script x at version 2.")
	assert.Contains(t, q, "migrations up to version 7")
	assert.NotContains(t, Move{Action: Release, App: "a", Environment: "prod", Release: 4, Running: 3}.Question(), "migrations")
	assert.NotEqual(t, Move{Release: 1}.stamp(), Move{Release: 2}.stamp())
}
