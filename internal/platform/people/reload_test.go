package people

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReloader_LoadsAndReloadsOnNotify(t *testing.T) {
	m := newMemory(Entry{Email: "dana@example.com"})
	r := NewResolver(m)
	rl := NewReloader(r, "")
	require.NoError(t, rl.Start(context.Background()))
	t.Cleanup(func() { _ = rl.Stop(context.Background()) })
	assert.False(t, r.NoAccess("dana@example.com"), "loaded at start")

	m.mu.Lock()
	m.people["dana@example.com"].NoAccess = true
	m.mu.Unlock()
	rl.Notify()
	rl.Notify() // a second wake while one is pending is dropped, not blocked
	assert.Eventually(t, func() bool { return r.NoAccess("dana@example.com") }, 5*time.Second, 10*time.Millisecond)
}

func TestReloader_FailedFirstLoadRefusesEveryone(t *testing.T) {
	m := newMemory(Entry{Email: "dana@example.com"})
	m.fail = errDown
	r := NewResolver(m)
	rl := NewReloader(r, "")
	require.NoError(t, rl.Start(context.Background()))
	assert.True(t, r.NoAccess("dana@example.com"))
	require.NoError(t, rl.Stop(context.Background()))
	require.NoError(t, rl.Stop(context.Background()), "a second stop is a no-op")
}

func TestReloader_NilAndStopBeforeStart(t *testing.T) {
	var nilReloader *Reloader
	require.NoError(t, nilReloader.Start(context.Background()))
	require.NoError(t, nilReloader.Stop(context.Background()))
	require.NoError(t, NewReloader(NewResolver(newMemory()), "").Stop(context.Background()))
}

func TestOnLoad_ToldOfTheHeldSnapshotAndEveryLoad(t *testing.T) {
	var nilResolver *Resolver
	nilResolver.OnLoad(func(Snapshot) { t.Fatal("a nil resolver tells nobody") })

	r := NewResolver(&fakeLoader{snap: Snapshot{Combine: "all"}})
	var got []string
	r.OnLoad(func(s Snapshot) { got = append(got, s.Combine) })
	assert.Empty(t, got, "nothing is held before the first load")
	require.NoError(t, r.Reload(context.Background()))
	r.OnLoad(func(s Snapshot) { got = append(got, "again:"+s.Combine) })
	assert.Equal(t, []string{"all", "again:all"}, got)
	assert.Equal(t, "all", r.Snapshot().Combine)
}
