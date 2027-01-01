//go:build integration

package desktop

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/desktop/desktoptest"
	"github.com/txn2/mcp-data-platform/internal/desktop/idptest"
)

// With the cookie gone, a renewal gives a working one, and what the provider
// says about the person applies after it.
func TestARenewalReadsThePersonAgain_RealDB(t *testing.T) {
	w := newWorld(t)
	app := desktoptest.App(t)
	credential := w.signedIn(desktoptest.NewClient(t), app)
	app.Forget()
	require.Empty(t, w.me(0, app))
	w.person.Roles = []string{"analyst", "engineer"}
	res := w.renew(1, app, credential)
	require.Equal(t, http.StatusOK, res.Status, res.Body)
	assert.Equal(t, "Ana@example.com analyst,engineer", w.me(0, app))
	assert.Equal(t, []string{"Ana@example.com analyst,engineer"}, w.replicas[1].seen, "the directory hears of the roles")

	// A provider that sends no id_token when it renews changes nothing.
	w.provider.Set(func(p *idptest.Settings) { p.NoIDToken = true })
	w.person.Roles = nil
	res = w.renew(0, app, credentialOf(t, res))
	require.Equal(t, http.StatusOK, res.Status, res.Body)
	assert.Equal(t, "Ana@example.com analyst,engineer", w.me(0, app))
}

// A person the provider does not let in any more is out at the next renewal,
// and so is one it answers for somebody else.
func TestThePersonIsRefusedAtTheProvider_RealDB(t *testing.T) {
	for name, change := range map[string]func(*idptest.Person){
		"disabled":      func(p *idptest.Person) { p.Disabled = true },
		"somebody else": func(p *idptest.Person) { p.Subject = "kc-eve" },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			app := desktoptest.App(t)
			credential := w.signedIn(desktoptest.NewClient(t), app)
			require.NotEmpty(t, w.me(0, app))
			change(w.person)
			res := w.renew(0, app, credential)
			assert.Equal(t, http.StatusUnauthorized, res.Status)
			assert.Empty(t, res.Cookies)
			assert.Empty(t, w.me(0, app), "its cookie is refused too")
			assert.Zero(t, w.count(`SELECT count(*) FROM desktop_sessions`))
		})
	}
}

// A provider that cannot be reached is no refusal, until a browser session
// would have ended.
func TestAProviderThatDoesNotAnswer_RealDB(t *testing.T) {
	w := newWorld(t)
	app := desktoptest.App(t)
	credential := w.signedIn(desktoptest.NewClient(t), app)
	w.provider.Set(func(p *idptest.Settings) { p.Down = true })
	for range 7 {
		w.clock.pass(time.Hour)
		res := w.renew(0, app, credential)
		require.Equal(t, http.StatusOK, res.Status, res.Body)
		credential = credentialOf(t, res)
	}
	w.provider.Set(func(p *idptest.Settings) { p.Down = false })
	res := w.renew(0, app, credential)
	require.Equal(t, http.StatusOK, res.Status, "it answered in time")
	credential = credentialOf(t, res)

	w.provider.Set(func(p *idptest.Settings) { p.Down = true })
	w.clock.pass(sessionTTL - 5*time.Minute)
	res = w.renew(0, app, credential)
	require.Equal(t, http.StatusOK, res.Status)
	assert.InDelta(t, 300, res.Cookies[0].MaxAge, 5, "the cookie does not outlast the time without an answer")
	w.clock.pass(5*time.Minute + time.Second)
	assert.Equal(t, http.StatusUnauthorized, w.renew(0, app, credentialOf(t, res)).Status)
	assert.Zero(t, w.count(`SELECT count(*) FROM desktop_sessions`))
}

// Two renewals at the same moment on two replicas both leave the person signed
// in, with rotation on at the provider: only one of them asks it.
func TestRenewalsAtTheSameMoment_RealDB(t *testing.T) {
	w := newWorld(t)
	w.provider.Set(func(p *idptest.Settings) { p.Rotates = true })
	app := desktoptest.App(t)
	credential := w.signedIn(desktoptest.NewClient(t), app)
	const atOnce = 4
	for round := range 6 {
		before := w.provider.Refreshes()
		var answers [atOnce]desktoptest.Answer
		var wg sync.WaitGroup
		for i := range answers {
			client := desktoptest.App(t)
			wg.Go(func() { answers[i] = w.renew(i, client, credential) })
		}
		wg.Wait()
		for _, res := range answers {
			require.Equal(t, http.StatusOK, res.Status, "round %d: %s", round, res.Body)
		}
		assert.Equal(t, before+1, w.provider.Refreshes())
		// The app keeps one of the answers, whichever came last.
		credential = credentialOf(t, answers[round%atOnce])
		w.clock.pass(10 * time.Minute)
	}
	require.Equal(t, http.StatusOK, w.renew(0, app, credential).Status)
}

// The credential before is good for as long as its successor was not used, and
// a second user of a session is found out.
func TestTheCredentialBefore_RealDB(t *testing.T) {
	const good, out = http.StatusOK, http.StatusUnauthorized
	type step struct {
		use   string // the name of the credential that is sent
		gives string // the name of the one that comes back
		want  int
		after time.Duration
	}
	for name, steps := range map[string][]step{
		"an answer was lost before a night": {{use: "K", gives: "K1", want: good}, {use: "K", gives: "K2", want: good, after: 10 * time.Hour}, {use: "K2", gives: "K3", want: good, after: time.Hour}},
		"two generations old":               {{use: "K", gives: "K1", want: good}, {use: "K1", gives: "K2", want: good}, {use: "K", want: out}, {use: "K2", want: out}},
		"the thief is first and goes on":    {{use: "K", gives: "T1", want: good}, {use: "T1", gives: "T2", want: good}, {use: "K", want: out, after: time.Minute}, {use: "T2", want: out}},
		"the thief is first and waits":      {{use: "K", gives: "T1", want: good}, {use: "K", gives: "K2", want: good, after: 9 * time.Minute}, {use: "T1", want: out}, {use: "K2", want: out}},
		"the thief is second":               {{use: "K", gives: "K1", want: good}, {use: "K", gives: "T1", want: good, after: 5 * time.Minute}, {use: "K1", want: out}, {use: "T1", want: out}},
		"the thief keeps in step":           {{use: "K", gives: "K1", want: good}, {use: "K", gives: "T1", want: good, after: 10 * time.Second}, {use: "K1", gives: "K2", want: good, after: 10 * time.Minute}, {use: "T1", want: out, after: 10 * time.Second}, {use: "K2", want: out}},
		"in the same moment after a night":  {{use: "K", gives: "K1", want: good}, {use: "K", gives: "K2", want: good, after: 10 * time.Hour}, {use: "K", gives: "K3", want: good, after: time.Second}, {use: "K2", gives: "K4", want: good}, {use: "K4", gives: "K5", want: good}},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.provider.Set(func(p *idptest.Settings) { p.Rotates = true })
			app := desktoptest.App(t)
			held := map[string]string{"K": w.signedIn(desktoptest.NewClient(t), app)}
			for i, s := range steps {
				w.clock.pass(s.after)
				res := w.renew(i, app, held[s.use])
				require.Equal(t, s.want, res.Status, "step %d with %s: %s", i+1, s.use, res.Body)
				if s.want == good {
					held[s.gives] = credentialOf(t, res)
				}
			}
			if steps[len(steps)-1].want == out {
				assert.Zero(t, w.count(`SELECT count(*) FROM desktop_sessions`))
			}
		})
	}
}

// Many answers to one renewal end nothing, and no more than a few are given.
func TestOneRenewalGivesAFewCredentials_RealDB(t *testing.T) {
	w := newWorld(t)
	app := desktoptest.App(t)
	credential := w.signedIn(desktoptest.NewClient(t), app)
	var last string
	for range mostBeside {
		res := w.renew(0, app, credential)
		require.Equal(t, http.StatusOK, res.Status, res.Body)
		last = credentialOf(t, res)
	}
	ctx, stop := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer stop()
	_, _, err := w.replicas[0].svc.renewed(ctx, credential)
	require.Error(t, err)
	require.NotErrorIs(t, err, errRefused)
	assert.Equal(t, mostBeside, w.count(`SELECT cardinality(secrets) FROM desktop_sessions`))
	assert.Equal(t, http.StatusOK, w.renew(0, app, last).Status)
}

// A replica that stopped in the middle of a renewal leaves the next one to
// wait, and then to go on. A computer that is removed while the provider is
// asked stays removed.
func TestARenewalThatWasInterrupted_RealDB(t *testing.T) {
	w := newWorld(t)
	app := desktoptest.App(t)
	credential := w.signedIn(desktoptest.NewClient(t), app)
	x, err := w.replicas[0].svc.store.byFamily(t.Context(), hashed(strings.Split(credential, ".")[0]))
	require.NoError(t, err)
	now := w.clock.now()
	ok, err := w.replicas[0].svc.store.claim(t.Context(), x, "a replica that stopped", now, now.Add(claimTime))
	require.NoError(t, err)
	require.True(t, ok)
	ctx, stop := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer stop()
	_, _, err = w.replicas[1].svc.renewed(ctx, credential)
	require.Error(t, err)
	require.NotErrorIs(t, err, errRefused)
	w.clock.pass(claimTime)
	res := w.renew(1, app, credential)
	require.Equal(t, http.StatusOK, res.Status, res.Body)

	w.provider.Set(func(p *idptest.Settings) { p.Slow = 400 * time.Millisecond })
	done := make(chan desktoptest.Answer)
	go func() { done <- w.renew(0, app, credentialOf(t, res)) }()
	require.Eventually(t, func() bool { return w.count(`SELECT count(*) FROM desktop_sessions WHERE renewal <> ''`) == 1 }, 5*time.Second, 5*time.Millisecond)
	_, err = w.replicas[1].svc.Remove(t.Context(), x.ID, "ana@example.com")
	require.NoError(t, err)
	assert.Equal(t, http.StatusUnauthorized, (<-done).Status)
	assert.Zero(t, w.count(`SELECT count(*) FROM desktop_sessions`))
}

// A sign-in ends after a time without use, and after a time in all.
func TestASignInHasLimits_RealDB(t *testing.T) {
	const day = 24 * time.Hour
	w := newWorld(t)
	idle, busy := desktoptest.App(t), desktoptest.App(t)
	unused := w.signedIn(desktoptest.NewClient(t), idle)
	used := w.signedIn(desktoptest.NewClient(t), busy)
	for range 3 {
		w.clock.pass(29 * day)
		res := w.renew(0, busy, used)
		require.Equal(t, http.StatusOK, res.Status, res.Body)
		used = credentialOf(t, res)
	}
	devices, err := w.replicas[0].svc.Devices(t.Context(), "ana@example.com")
	require.NoError(t, err)
	assert.Len(t, devices, 1, "one that ended is not listed")
	assert.Equal(t, http.StatusUnauthorized, w.renew(0, idle, unused).Status)
	w.clock.pass(3 * day)
	assert.Equal(t, http.StatusUnauthorized, w.renew(0, busy, used).Status, "90 days")

	// The sweep deletes what nobody comes back for, and nothing else.
	w.signedIn(desktoptest.NewClient(t), idle)
	w.clock.pass(31 * day)
	stays := w.signedIn(desktoptest.NewClient(t), busy)
	require.Equal(t, SignInPage, desktoptest.NewClient(t).Follow(w.at(0, desktoptest.NewAttempt("left").Path()), nil))
	n, err := w.replicas[0].svc.Sweep(t.Context())
	require.NoError(t, err)
	assert.EqualValues(t, 1, n)
	w.clock.pass(signInTime + time.Second)
	n, err = w.replicas[1].svc.Sweep(t.Context())
	require.NoError(t, err)
	assert.EqualValues(t, 1, n, "the sign-in nobody finished")
	assert.Equal(t, http.StatusOK, w.renew(0, busy, stays).Status)
}

// A refresh token the key does not open any more counts as none.
func TestAKeyThatChanged_RealDB(t *testing.T) {
	w := newWorld(t)
	app := desktoptest.App(t)
	credential := w.signedIn(desktoptest.NewClient(t), app)
	for _, r := range w.replicas {
		r.svc.cfg.Seal = nil
	}
	res := w.renew(0, app, credential)
	require.Equal(t, http.StatusOK, res.Status, res.Body)
	assert.Zero(t, w.provider.Refreshes())
	w.clock.pass(sessionTTL + time.Second)
	assert.Equal(t, http.StatusUnauthorized, w.renew(0, app, credentialOf(t, res)).Status)
}

// A person the platform does not admit is refused on the next request of the
// app, as in a browser. Their computer is listed under the address the
// provider names.
func TestAPersonWithoutAccess_RealDB(t *testing.T) {
	w := newWorld(t)
	app := desktoptest.App(t)
	w.signedIn(desktoptest.NewClient(t), app)
	require.NotEmpty(t, w.me(0, app))
	for _, r := range w.replicas {
		r.auth.SetResolve(refusing)
	}
	assert.Empty(t, w.me(0, app))
	w.signedIn(desktoptest.NewClient(t), app)
	assert.Empty(t, w.me(0, app))
	assert.Equal(t, 2, w.count(`SELECT count(*) FROM desktop_sessions WHERE email = 'ana@example.com'`))
}
