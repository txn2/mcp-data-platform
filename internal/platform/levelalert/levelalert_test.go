package levelalert

import (
	"context"
	"errors"
	"slices"
	"sort"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

type sent struct {
	key   string
	title string
	body  string
}

type fakeSender struct {
	sent []sent
	told []string
}

func (f *fakeSender) Send(_ context.Context, names []string, key string, p notification.Payload) int {
	f.sent = append(f.sent, sent{key: key, title: p.Document.Title, body: p.Document.Body})
	return len(names)
}

// Tell records each notice told to people, by its title.
func (f *fakeSender) Tell(_ context.Context, to notification.Routing, p notification.Payload) int {
	f.told = append(f.told, p.Document.Title)
	return len(to.People)
}

func (*fakeSender) Check(_ context.Context, to notification.Routing) error {
	if slices.Contains(to.Personas, "nope") {
		return errors.New("no persona nope")
	}
	return nil
}

type fakeStore struct {
	rows map[string]Record
	fam  map[string]string
	err  map[string]error
}

func newStore() *fakeStore {
	return &fakeStore{rows: map[string]Record{}, fam: map[string]string{}, err: map[string]error{}}
}

func (f *fakeStore) List(_ context.Context, family string) ([]Record, error) {
	if err := f.err["list"]; err != nil {
		return nil, err
	}
	var out []Record
	for k, r := range f.rows {
		if f.fam[k] == family {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

func (f *fakeStore) Upsert(_ context.Context, family string, fd Finding, now time.Time) error {
	if err := f.err["upsert"]; err != nil {
		return err
	}
	r, ok := f.rows[fd.Key]
	if !ok || r.Level != fd.Level {
		r.Since = now
	}
	r.Key, r.Level, r.Title = fd.Key, fd.Level, fd.Title
	f.rows[fd.Key], f.fam[fd.Key] = r, family
	return nil
}

func (f *fakeStore) Delete(_ context.Context, key string) error {
	if err := f.err["delete"]; err != nil {
		return err
	}
	delete(f.rows, key)
	return nil
}

func keys(s []sent) []string {
	out := make([]string, 0, len(s))
	for _, x := range s {
		out = append(out, x.key)
	}
	return out
}

// TestApplyWalksWarningCriticalResolved holds the engine to its contract: a
// condition is sent at its level on every pass under a key carrying the level,
// a move to critical is a new key, and a condition that clears is resolved
// once and forgotten.
func TestApplyWalksWarningCriticalResolved(t *testing.T) {
	ctx := context.Background()
	store, sender := newStore(), &fakeSender{}
	e := New(store, sender)
	clock := time.Unix(1000, 0)
	e.now = func() time.Time { return clock }
	ch := notification.Routing{Channels: []string{"ops"}}
	age := func(l Level) Finding {
		return Finding{Key: "webhook:spool_age:a", Level: l, Title: "spool age on a", Body: "35m of 1h", Link: "https://p/admin/webhooks"}
	}

	res, err := e.Apply(ctx, "webhook", ch, []Finding{age(Warning)})
	require.NoError(t, err)
	assert.Equal(t, Result{Alerting: 1}, res)
	clock = time.Unix(1060, 0)
	_, err = e.Apply(ctx, "webhook", ch, []Finding{age(Warning)})
	require.NoError(t, err)
	clock = time.Unix(1120, 0)
	_, err = e.Apply(ctx, "webhook", ch, []Finding{age(Critical)})
	require.NoError(t, err)
	res, err = e.Apply(ctx, "webhook", ch, nil)
	require.NoError(t, err)
	assert.Equal(t, Result{Resolved: 1}, res)
	res, err = e.Apply(ctx, "webhook", ch, nil)
	require.NoError(t, err)
	assert.Equal(t, Result{}, res, "a resolved condition is resolved once")

	assert.Equal(t, []string{
		"webhook:spool_age:a:warning:1000", "webhook:spool_age:a:warning:1000",
		"webhook:spool_age:a:critical:1120", "webhook:spool_age:a:resolved:1120",
	}, keys(sender.sent), "an episode repeats under one key; a new level is a new key")
	assert.Equal(t, "Warning: spool age on a", sender.sent[0].title)
	assert.Equal(t, "Critical: spool age on a", sender.sent[2].title)
	assert.Equal(t, "Resolved: spool age on a", sender.sent[3].title)
	assert.Contains(t, sender.sent[3].body, "This critical alert began on January 1 at 12:18 AM UTC. The problem has been resolved.")
	assert.Empty(t, store.rows)
}

// TestApplyKeepsFamiliesApart: one family's pass never resolves another's.
func TestApplyKeepsFamiliesApart(t *testing.T) {
	ctx := context.Background()
	store, sender := newStore(), &fakeSender{}
	e := New(store, sender)
	_, err := e.Apply(ctx, "storage", notification.Routing{Channels: []string{"ops"}}, []Finding{{Key: "storage:database:used", Level: Warning, Title: "db"}})
	require.NoError(t, err)
	_, err = e.Apply(ctx, "webhook", notification.Routing{Channels: []string{"ops"}}, nil)
	require.NoError(t, err)
	assert.Len(t, store.rows, 1)
	assert.Len(t, sender.sent, 1)
	assert.Contains(t, sender.sent[0].key, "storage:database:used:warning:")
}

// TestApplyWithNoChannelsRecordsAndSendsNothing: conditions are still
// recorded, so naming a channel later does not raise a resolved for a
// condition nobody was told about.
func TestApplyWithNoChannelsRecordsAndSendsNothing(t *testing.T) {
	ctx := context.Background()
	store, sender := newStore(), &fakeSender{}
	e := New(store, sender)
	_, err := e.Apply(ctx, "webhook", notification.Routing{}, []Finding{{Key: "k", Level: Critical}})
	require.NoError(t, err)
	assert.Empty(t, sender.sent)
	assert.Len(t, store.rows, 1)
	assert.Nil(t, New(nil, sender))
	res, err := (*Engine)(nil).Apply(ctx, "x", notification.Routing{}, nil)
	require.NoError(t, err)
	assert.Equal(t, Result{}, res)
	_, err = New(store, nil).Apply(ctx, "webhook", notification.Routing{Channels: []string{"ops"}}, nil)
	require.NoError(t, err)
}

func TestApplyFailures(t *testing.T) {
	ctx := context.Background()
	boom := errors.New("boom")
	for name, want := range map[string]string{"list": "reading", "upsert": "recording", "delete": "recording"} {
		t.Run(name, func(t *testing.T) {
			store := newStore()
			store.rows["old"], store.fam["old"] = Record{Key: "old", Level: Warning}, "f"
			store.err[name] = boom
			_, err := New(store, &fakeSender{}).Apply(ctx, "f", notification.Routing{Channels: []string{"ops"}}, []Finding{{Key: "new", Level: Warning}})
			require.Error(t, err)
			assert.Contains(t, err.Error(), want)
		})
	}
}

func TestThresholds(t *testing.T) {
	up := Thresholds{Warning: 75, Critical: 90}
	assert.Equal(t, Level(""), up.Of(74.9))
	assert.Equal(t, Warning, up.Of(75))
	assert.Equal(t, Critical, up.Of(95))
	down := Thresholds{Warning: 30, Critical: 7, Below: true}
	assert.Equal(t, Level(""), down.Of(31))
	assert.Equal(t, Warning, down.Of(30))
	assert.Equal(t, Critical, down.Of(2))
	assert.Equal(t, Level(""), Thresholds{}.Of(1e9), "zero thresholds are off")
	assert.Equal(t, Critical, Thresholds{Critical: 10}.Of(10))
	assert.Equal(t, Critical, Worse(Warning, Critical))
	assert.Equal(t, Critical, Worse(Critical, Warning))
	assert.Equal(t, Warning, Worse("", Warning))
}

// TestAConditionThatReturnsIsANewEpisode: a condition that resolves and comes
// back is sent under a new key, so the channel's repeat window for the first
// episode does not hold it back.
func TestAConditionThatReturnsIsANewEpisode(t *testing.T) {
	ctx := context.Background()
	store, sender := newStore(), &fakeSender{}
	e := New(store, sender)
	clock := time.Unix(1000, 0)
	e.now = func() time.Time { return clock }
	f := Finding{Key: "webhook:refusals:esp", Level: Warning, Title: "refusals"}
	_, err := e.Apply(ctx, "webhook", notification.Routing{Channels: []string{"ops"}}, []Finding{f})
	require.NoError(t, err)
	clock = time.Unix(1360, 0)
	_, err = e.Apply(ctx, "webhook", notification.Routing{Channels: []string{"ops"}}, nil)
	require.NoError(t, err)
	clock = time.Unix(1480, 0)
	_, err = e.Apply(ctx, "webhook", notification.Routing{Channels: []string{"ops"}}, []Finding{f})
	require.NoError(t, err)
	assert.Equal(t, []string{
		"webhook:refusals:esp:warning:1000", "webhook:refusals:esp:resolved:1000", "webhook:refusals:esp:warning:1480",
	}, keys(sender.sent))
}

// TestAConditionThatCouldNotBeJudgedIsCarried: a pass that could not read a
// store leaves its condition as it stands, neither resolved nor sent.
func TestAConditionThatCouldNotBeJudgedIsCarried(t *testing.T) {
	ctx := context.Background()
	store, sender := newStore(), &fakeSender{}
	e := New(store, sender)
	_, err := e.Apply(ctx, "storage", notification.Routing{Channels: []string{"ops"}}, []Finding{{Key: "storage:seaweedfs:used", Level: Critical}})
	require.NoError(t, err)
	res, err := e.Apply(ctx, "storage", notification.Routing{Channels: []string{"ops"}}, nil, "storage:seaweedfs:")
	require.NoError(t, err)
	assert.Equal(t, Result{}, res)
	assert.Len(t, sender.sent, 1, "nothing resolved while unknown")
	assert.Contains(t, store.rows, "storage:seaweedfs:used")
	res, err = e.Apply(ctx, "storage", notification.Routing{Channels: []string{"ops"}}, nil)
	require.NoError(t, err)
	assert.Equal(t, 1, res.Resolved, "a pass that can judge it resolves it")
}

// TestApplyPassSaysHowAConditionEnded is #2876: "Resolved" only for a
// condition checked under the settings it began under and gone; one no
// longer checked says why, and one gone after the settings were saved says
// the change may be why.
func TestApplyPassSaysHowAConditionEnded(t *testing.T) {
	ctx := context.Background()
	store, sender := newStore(), &fakeSender{}
	e := New(store, sender)
	began := time.Unix(1000, 0)
	e.now = func() time.Time { return began }
	ch := notification.Routing{Channels: []string{"ops"}}
	f := func(key string) Finding { return Finding{Key: key, Level: Warning, Title: key} }
	_, err := e.Apply(ctx, "webhook", ch, []Finding{f("gone"), f("fixed"), f("raised")})
	require.NoError(t, err)

	sender.sent = nil
	_, err = e.ApplyPass(ctx, "webhook", ch, Pass{
		Stopped: func(key string) string {
			if key == "gone" {
				return "Webhook source gone was deleted, so it is no longer checked."
			}
			return ""
		},
		SettingsSavedAt: began.Add(time.Minute),
	})
	require.NoError(t, err)
	got := map[string]sent{}
	for _, s := range sender.sent {
		got[s.title] = s
	}
	require.Contains(t, got, "No longer checked: gone")
	assert.Contains(t, got["No longer checked: gone"].body, "Webhook source gone was deleted")
	assert.Equal(t, "gone:unchecked:1000", got["No longer checked: gone"].key)
	require.Contains(t, got, "No longer alerting: fixed", "the settings were saved after it began, so it is not called resolved")
	assert.Contains(t, got["No longer alerting: fixed"].body, "so this alert no longer applies. The cause may still exist.")
	assert.Empty(t, store.rows, "every ended condition is forgotten")

	_, err = e.Apply(ctx, "webhook", ch, []Finding{f("again")})
	require.NoError(t, err)
	sender.sent = nil
	_, err = e.ApplyPass(ctx, "webhook", ch, Pass{SettingsSavedAt: began.Add(-time.Hour)})
	require.NoError(t, err)
	require.Len(t, sender.sent, 1)
	assert.Equal(t, "Resolved: again", sender.sent[0].title, "settings saved before it began leave a plain resolution")
}

// TestPeopleAreToldOfChangesNotOfEveryPass is #2909: a channel hears of a
// standing condition every pass, under its repeat window, while a person is
// told once when it begins, once when its level changes and once when it
// ends.
func TestPeopleAreToldOfChangesNotOfEveryPass(t *testing.T) {
	ctx := context.Background()
	store, sender := newStore(), &fakeSender{}
	e := New(store, sender)
	clock := time.Unix(1000, 0)
	e.now = func() time.Time { return clock }
	to := notification.Routing{People: []string{"lee@example.com"}, Personas: []string{"ops"}, Channels: []string{"ops"}}
	used := func(l Level) Finding {
		return Finding{Key: "storage:database:used", Level: l, Title: "database 80% used"}
	}

	for _, l := range []Level{Warning, Warning, Warning, Critical, Critical} {
		_, err := e.Apply(ctx, "storage", to, []Finding{used(l)})
		require.NoError(t, err)
		clock = clock.Add(time.Minute)
	}
	_, err := e.Apply(ctx, "storage", to, nil)
	require.NoError(t, err)
	_, err = e.Apply(ctx, "storage", to, nil)
	require.NoError(t, err)

	assert.Len(t, sender.sent, 6, "the channel hears every pass and the end")
	assert.Equal(t, []string{"Warning: database 80% used", "Critical: database 80% used", "Resolved: database 80% used"}, sender.told,
		"a person is told when it began, when its level changed and when it ended")

	channelsOnly := &fakeSender{}
	_, err = New(newStore(), channelsOnly).Apply(ctx, "storage", notification.Routing{Channels: []string{"ops"}}, []Finding{used(Warning)})
	require.NoError(t, err)
	assert.Empty(t, channelsOnly.told, "nobody is told when the alert names no person or persona")
}

// TestCheck asks the sender whether a routing's personas and channels exist;
// an engine with nobody to send through refuses nothing.
func TestCheck(t *testing.T) {
	ctx := context.Background()
	e := New(newStore(), &fakeSender{})
	require.NoError(t, e.Check(ctx, notification.Routing{Personas: []string{"ops"}}))
	require.Error(t, e.Check(ctx, notification.Routing{Personas: []string{"nope"}}))
	require.NoError(t, (*Engine)(nil).Check(ctx, notification.Routing{Personas: []string{"nope"}}))
	require.NoError(t, New(newStore(), nil).Check(ctx, notification.Routing{Personas: []string{"nope"}}))
}
