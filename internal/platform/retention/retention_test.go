package retention

import (
	"context"
	"errors"
	"regexp"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/portalpurge"
)

func TestDays(t *testing.T) {
	assert.Equal(t, 30, Days(0, 30), "unset takes the default")
	assert.Equal(t, 0, Days(-1, 30), "negative disables")
	assert.Equal(t, 7, Days(7, 30))
}

func TestSweepConstructorsDisabled(t *testing.T) {
	assert.Nil(t, MemoryArchived(nil, 0))
	assert.Nil(t, OrphanedProducers(nil, 0))
	assert.Nil(t, PortalDeleted(nil, 30, nil))
	assert.Nil(t, PortalDeleted(portalpurge.NewPurger(nil, nil, ""), 0, nil))
	assert.Len(t, SupersededGraphQL(nil), 1)
}

var (
	lockQ   = regexp.QuoteMeta("SELECT pg_try_advisory_lock($1)")
	unlockQ = regexp.QuoteMeta("SELECT pg_advisory_unlock($1)")
)

// RunOnce takes each sweep's lock, runs it, and releases the lock; a sweep
// another replica holds is skipped; a failing sweep does not stop the next.
func TestRunOnce(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	var ran []string
	sweep := func(name string, key int64, err error) Sweep {
		return Sweep{Name: name, LockKey: key, Run: func(context.Context) (int64, error) {
			ran = append(ran, name)
			return 3, err
		}}
	}
	mock.ExpectQuery(lockQ).WithArgs(int64(1)).WillReturnRows(sqlmock.NewRows([]string{"l"}).AddRow(true))
	mock.ExpectExec(unlockQ).WithArgs(int64(1)).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(lockQ).WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"l"}).AddRow(false))
	mock.ExpectQuery(lockQ).WithArgs(int64(4)).WillReturnError(errors.New("down"))
	mock.ExpectQuery(lockQ).WithArgs(int64(3)).WillReturnRows(sqlmock.NewRows([]string{"l"}).AddRow(true))
	// An unlock that failed ends the lock session, so it comes last: the
	// mock's one connection goes with it.
	mock.ExpectExec(unlockQ).WithArgs(int64(3)).WillReturnError(errors.New("gone"))

	err = New(db, 0, sweep("first", 1, nil), sweep("held", 2, nil), sweep("unlockable", 4, nil), sweep("failing", 3, errors.New("boom"))).
		RunOnce(context.Background())
	require.ErrorContains(t, err, "boom", "a failing sweep is reported")
	require.ErrorContains(t, err, "down", "a lock that could not be taken is reported")

	assert.Equal(t, []string{"first", "failing"}, ran)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestRunOnceStopsOnACanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ran := false
	db, _, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	New(db, 0, Sweep{Run: func(context.Context) (int64, error) { ran = true; return 0, nil }}).RunOnce(ctx)
	assert.False(t, ran)
}

// Start runs the first pass at once; Close stops the loop and is safe to call
// twice and on a loop that never started.
func TestStartAndClose(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	mock.ExpectQuery(lockQ).WillReturnRows(sqlmock.NewRows([]string{"l"}).AddRow(true))
	mock.ExpectExec(unlockQ).WillReturnResult(sqlmock.NewResult(0, 0))

	done := make(chan struct{})
	loop := New(db, time.Hour, Sweep{Name: "s", LockKey: 9, Run: func(context.Context) (int64, error) {
		close(done)
		return 0, nil
	}})
	loop.Start()
	loop.Start() // a second call does nothing
	<-done
	require.NoError(t, loop.Close())
	require.NoError(t, loop.Close())
	assert.NoError(t, mock.ExpectationsWereMet())

	require.NoError(t, New(nil, 0).Close())
	New(nil, 0, Sweep{}).Start() // no database: nothing starts
}

// waitRun waits for a sweep to report it ran, failing the test if it does not
// within the bound, which is far shorter than the loop's interval.
func waitRun(t *testing.T, ran <-chan string, want string) {
	t.Helper()
	select {
	case got := <-ran:
		assert.Equal(t, want, got)
	case <-time.After(10 * time.Second):
		t.Fatalf("sweep %s did not run in the first pass", want)
	}
}

// lockedSweep expects one lock and unlock of key, in any order beside the
// other sweeps', and reports name on ran when it runs.
func lockedSweep(mock sqlmock.Sqlmock, name string, key int64, ran chan<- string) Sweep {
	mock.ExpectQuery(lockQ).WithArgs(key).WillReturnRows(sqlmock.NewRows([]string{"l"}).AddRow(true))
	mock.ExpectExec(unlockQ).WithArgs(key).WillReturnResult(sqlmock.NewResult(0, 0))
	return Sweep{Name: name, LockKey: key, Run: func(context.Context) (int64, error) {
		ran <- name
		return 0, nil
	}}
}

// A sweep added after the first pass has read the sweeps runs at once, not a
// whole interval later (#2757): the HTTP layer adds the collection item sweep
// after the platform started the loop.
func TestAddAfterTheFirstPassRunsTheSweepAtOnce(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	mock.MatchExpectationsInOrder(false)
	ran := make(chan string, 2)

	built, added := lockedSweep(mock, "built", 11, ran), lockedSweep(mock, "added", 12, ran)
	loop := New(db, time.Hour, built)
	loop.Start()
	waitRun(t, ran, "built")

	loop.Add(added)
	waitRun(t, ran, "added")
	require.NoError(t, loop.Close())
	assert.NoError(t, mock.ExpectationsWereMet())
}

// A sweep added before the first pass reads the sweeps runs in that pass,
// once: Add does not run it a second time beside it.
func TestAddBeforeTheFirstPassRunsInIt(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	ran := make(chan string, 4)

	loop := New(db, time.Hour, lockedSweep(mock, "built", 21, ran))
	loop.Add(lockedSweep(mock, "added", 22, ran))
	loop.Start()
	waitRun(t, ran, "built")
	waitRun(t, ran, "added")
	require.NoError(t, loop.Close())
	assert.Empty(t, ran, "each sweep ran once")
	assert.NoError(t, mock.ExpectationsWereMet())
}

// A loop Start found empty starts when its first sweep is added; a sweep added
// to a closed loop never runs.
func TestAddStartsAnEmptyLoopAndNotAClosedOne(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	ran := make(chan string, 2)

	first := lockedSweep(mock, "first", 31, ran)
	loop := New(db, time.Hour)
	loop.Start()
	loop.Add() // nothing to add: still waiting
	loop.Add(first)
	waitRun(t, ran, "first")
	require.NoError(t, loop.Close())

	loop.Add(Sweep{Name: "late", LockKey: 32, Run: func(context.Context) (int64, error) {
		ran <- "late"
		return 0, nil
	}})
	loop.Start() // a closed loop does not start again
	require.NoError(t, loop.Close())
	assert.Empty(t, ran, "a sweep added after Close does not run")
	assert.NoError(t, mock.ExpectationsWereMet())

	empty := New(db, time.Hour)
	empty.Add(Sweep{Name: "unstarted", Run: func(context.Context) (int64, error) { ran <- "unstarted"; return 0, nil }})
	require.NoError(t, empty.Close())
	assert.Empty(t, ran, "a loop nobody started does not run what is added")
}

// The sweeps run their statement with the cutoff and report the rows removed.
func TestSweepStatements(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	mock.ExpectExec(regexp.QuoteMeta(archivedMemoryQuery)).WithArgs(sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 2))
	n, err := MemoryArchived(db, 90)[0].Run(context.Background())
	require.NoError(t, err)
	assert.Equal(t, int64(2), n)

	mock.ExpectExec(regexp.QuoteMeta(orphanedProducersQuery)).WithArgs(sqlmock.AnyArg()).WillReturnError(errors.New("down"))
	_, err = OrphanedProducers(db, 90)[0].Run(context.Background())
	require.Error(t, err)

	mock.ExpectExec(regexp.QuoteMeta(supersededGraphQLQuery)).WillReturnResult(sqlmock.NewResult(0, 5))
	n, err = SupersededGraphQL(db)[0].Run(context.Background())
	require.NoError(t, err)
	assert.Equal(t, int64(5), n)

	// A call task carries its own expiry, so the sweep takes no cutoff (#2009).
	mock.ExpectExec(regexp.QuoteMeta(expiredCallTasksQuery)).WithoutArgs().WillReturnResult(sqlmock.NewResult(0, 3))
	n, err = ExpiredCallTasks(db)[0].Run(context.Background())
	require.NoError(t, err)
	assert.Equal(t, int64(3), n)

	// A failed endpoint request is kept seven days, and an answered bot check
	// challenge until it expires (#2172, #2173).
	mock.ExpectExec(regexp.QuoteMeta("DELETE FROM script_endpoint_failures")).WithArgs(sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 4))
	n, err = EndpointFailures(db)[0].Run(context.Background())
	require.NoError(t, err)
	assert.Equal(t, int64(4), n)
	// The counts of refused requests are kept 30 days (#2208).
	mock.ExpectExec(regexp.QuoteMeta("DELETE FROM script_endpoint_refusals")).WithArgs(sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 2))
	n, err = EndpointRefusals(db)[0].Run(context.Background())
	require.NoError(t, err)
	assert.Equal(t, int64(2), n)
	mock.ExpectExec(regexp.QuoteMeta("DELETE FROM bot_check_answers")).WithArgs(sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 6))
	n, err = BotCheckAnswers(db)[0].Run(context.Background())
	require.NoError(t, err)
	assert.Equal(t, int64(6), n)
	// A single-use script token's use is kept until the token expires (#2175).
	mock.ExpectExec(regexp.QuoteMeta("DELETE FROM script_token_uses")).WithArgs(sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 2))
	n, err = ScriptTokenUses(db)[0].Run(context.Background())
	require.NoError(t, err)
	assert.Equal(t, int64(2), n)
	// A session's feedback prompt record is kept a day (#2885): its calls,
	// then the prompts it was given.
	mock.ExpectExec(regexp.QuoteMeta("DELETE FROM feedback_prompt_calls")).WithArgs(sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 4))
	mock.ExpectExec(regexp.QuoteMeta("DELETE FROM feedback_prompt_given")).WithArgs(sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
	sweeps := FeedbackPrompts(db)
	assert.Equal(t, lockFeedbackPrompts, sweeps[0].LockKey)
	n, err = sweeps[0].Run(context.Background())
	require.NoError(t, err)
	assert.Equal(t, int64(5), n)
	mock.ExpectExec(regexp.QuoteMeta("DELETE FROM feedback_prompt_calls")).WillReturnError(errors.New("boom"))
	_, err = sweeps[0].Run(context.Background())
	require.Error(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// The portal sweep reports every row the purge removed.
func TestPortalDeletedSweep(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	empty := func() *sqlmock.Rows { return sqlmock.NewRows([]string{"id"}) }
	mock.ExpectQuery("FROM portal_assets a").WillReturnRows(empty())
	mock.ExpectQuery("FROM portal_collections").WillReturnRows(empty())
	mock.ExpectExec("DELETE FROM portal_views").WillReturnResult(sqlmock.NewResult(0, 4))
	mock.ExpectExec("DELETE FROM portal_threads").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("DELETE FROM portal_knowledge_pages").WillReturnResult(sqlmock.NewResult(0, 2))

	var said map[string]int
	n, err := PortalDeleted(portalpurge.NewPurger(db, nil, "b"), 30, func(_ context.Context, removed map[string]int) { said = removed })[0].Run(context.Background())
	require.NoError(t, err)
	assert.Equal(t, int64(7), n)
	assert.Equal(t, map[string]int{"assets": 0, "collections": 0, "views": 4, "threads": 1, "knowledge_pages": 2}, said)
	assert.NoError(t, mock.ExpectationsWereMet())
}

type fileTrash int64

func (f fileTrash) Sweep(context.Context, time.Time) (int64, error) { return int64(f), nil }

// The sweep of files says how many it removed, and runs without a listener.
func TestFilesDeletedSweep(t *testing.T) {
	assert.Nil(t, FilesDeleted(fileTrash(2), 0, nil))
	var said map[string]int
	for _, cleaned := range []Cleaned{nil, func(_ context.Context, removed map[string]int) { said = removed }} {
		n, err := FilesDeleted(fileTrash(2), 30, cleaned)[0].Run(context.Background())
		require.NoError(t, err)
		assert.Equal(t, int64(2), n)
	}
	assert.Equal(t, map[string]int{"files": 2}, said)
}

// Assemble builds the sweeps the configuration turns on.
func TestAssemble(t *testing.T) {
	assert.Nil(t, Assemble(Config{}), "no database, no loop")
	db, _, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	all := Assemble(Config{DB: db, Portal: true, DeletedDays: 30, ArchivedDays: 90, ProducerDays: 90})
	assert.Len(t, all.sweeps, 12, "no portal bucket: no bucket pass; the sources pass still runs")
	assert.Equal(t, DefaultInterval, all.interval)

	withBucket := Assemble(Config{DB: db, Portal: true, Bucket: "portal", DeletedDays: 30, ArchivedDays: 90, ProducerDays: 90})
	names := make([]string, 0, len(withBucket.sweeps))
	for _, s := range withBucket.sweeps {
		names = append(names, s.Name)
	}
	assert.Equal(t, []string{"asset_bucket", "asset_sources", "portal_deleted", "memory_archived", "orphaned_producers", "graphql_superseded_embeddings", "call_tasks", "endpoint_failures", "endpoint_refusals", "form_sends", "bot_check_answers", "script_token_uses", "feedback_prompts"}, names,
		"the bucket pass runs ahead of the purge (#1931)")

	portalOff := Assemble(Config{DB: db, ArchivedDays: 90, Every: time.Minute})
	assert.Len(t, portalOff.sweeps, 9, "memory, GraphQL, call tasks, endpoint failures and refusals, form sendings, bot check answers, token uses and feedback prompts; the portal is off and producer retention is 0")
	assert.Equal(t, time.Minute, portalOff.interval)
}

// The bucket pass names the portal bucket on rows naming none and reports no
// removals to the loop (#1931).
func TestAssetBucket(t *testing.T) {
	assert.Nil(t, AssetBucket(nil, ""), "no portal bucket, no pass")
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	mock.ExpectExec(regexp.QuoteMeta("UPDATE portal_assets SET s3_bucket = $1")).WithArgs("portal").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE portal_asset_versions SET s3_bucket = $1")).WithArgs("portal").WillReturnResult(sqlmock.NewResult(0, 1))
	sweeps := AssetBucket(db, "portal")
	require.Len(t, sweeps, 1)
	n, err := sweeps[0].Run(context.Background())
	require.NoError(t, err)
	assert.Zero(t, n)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// The sources pass derives the sources of assets whose mark is behind and
// reports how many it read (#2505).
func TestAssetSources(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	mock.ExpectQuery("FROM portal_assets a").WillReturnRows(sqlmock.NewRows([]string{"id", "captures"}).AddRow("a1", []byte(`[]`)))
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO portal_asset_sources_indexed").WithArgs("a1", 0).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	sweeps := AssetSources(db)
	require.Len(t, sweeps, 1)
	assert.Equal(t, lockAssetSources, sweeps[0].LockKey)
	n, err := sweeps[0].Run(context.Background())
	require.NoError(t, err)
	assert.Equal(t, int64(1), n)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// Files nobody posted are deleted under a lock of their own (#3595).
func TestDiscussionUploads(t *testing.T) {
	assert.Nil(t, DiscussionUploads(nil))
	sweeps := DiscussionUploads(func(context.Context) (int64, error) { return 3, nil })
	require.Len(t, sweeps, 1)
	assert.Equal(t, lockDiscussionUploads, sweeps[0].LockKey)
	n, err := sweeps[0].Run(context.Background())
	require.NoError(t, err)
	assert.EqualValues(t, 3, n)
}

// A sweep added after the loop was built runs on the next pass (#2752).
func TestAddAndCollectionItems(t *testing.T) {
	assert.Nil(t, CollectionItems(nil))
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	ran := false
	l := New(db, 0)
	l.Add(CollectionItems(func(context.Context) (int64, error) { ran = true; return 2, nil })...)
	mock.ExpectQuery(lockQ).WithArgs(lockCollectionItems).WillReturnRows(sqlmock.NewRows([]string{"l"}).AddRow(true))
	mock.ExpectExec(unlockQ).WithArgs(lockCollectionItems).WillReturnResult(sqlmock.NewResult(0, 0))
	require.NoError(t, l.RunOnce(context.Background()))
	assert.True(t, ran)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestChats(t *testing.T) {
	assert.Empty(t, Chats(30, 90, nil))
	for name, c := range map[string]struct{ deleted, kept int }{"neither": {0, -1}, "what was deleted": {30, 0}, "both": {30, 90}} {
		var deleted, written time.Time
		sweeps := Chats(c.deleted, c.kept, func(_ context.Context, d, w time.Time) (int64, error) {
			deleted, written = d, w
			return 7, nil
		})
		require.Len(t, sweeps, 1, name)
		n, err := sweeps[0].Run(t.Context())
		require.NoError(t, err, name)
		assert.Equal(t, int64(7), n, name)
		for days, at := range map[int]time.Time{c.deleted: deleted, c.kept: written} {
			if days <= 0 {
				assert.Zero(t, at, name)
				continue
			}
			assert.WithinDuration(t, time.Now().AddDate(0, 0, -days), at, 2*time.Hour, name)
		}
	}
}
