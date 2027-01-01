package live

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestATestAlertIsNotAnsweredForAReplicaThatHearsNothing: "the app is open nowhere"
// is said only by a replica that asked the others.
func TestATestAlertIsNotAnsweredForAReplicaThatHearsNothing(t *testing.T) {
	was := answersWithin
	answersWithin = 50 * time.Millisecond
	t.Cleanup(func() { answersWithin = was })
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	h := New(db, "")
	mock.ExpectExec("pg_notify").WillReturnResult(sqlmock.NewResult(0, 0))
	_, err = h.TestAlert(t.Context(), "dana@example.com")
	require.ErrorIs(t, err, ErrNotHeard)
	assert.Empty(t, h.tests)

	h.tests["other"] = &test{person: "dana@example.com"}
	_, err = h.TestAlert(t.Context(), "dana@example.com")
	require.ErrorIs(t, err, ErrTesting)
}

// TestATestAlertReachesTheOpenApps: each of them is asked, a page in a browser is
// not, and one computer with two streams is named once.
func TestATestAlertReachesTheOpenApps(t *testing.T) {
	w := newWorld(t)
	first, second := w.open(t, "dana@example.com", "s1", "app=1"), w.open(t, "dana@example.com", "s2", "app=1")
	browser, sam := w.open(t, "dana@example.com", "s3", ""), w.open(t, "sam@example.com", "s4", "app=1")
	asked := &test{person: "dana@example.com"}
	w.hub.mu.Lock()
	w.hub.tests["n1"] = asked
	w.hub.mu.Unlock()
	w.hub.told(change{To: "dana@example.com", Test: "n1"})
	first.want(Event{Kind: KindTest, ID: "n1"})
	second.want(Event{Kind: KindTest, ID: "n1"})
	browser.quiet()
	sam.quiet()
	w.hub.told(change{Heard: "n1", By: "a Mac"})
	w.hub.told(change{Heard: "n1"})
	w.hub.told(change{Heard: "of somebody else", By: "a PC"})
	w.hub.mu.Lock()
	defer w.hub.mu.Unlock()
	assert.True(t, asked.heard)
	assert.Equal(t, []string{"a Mac"}, asked.by)
}

// TestWhatReplicasSayIsNeverSentOn: an Event has a kind and an id, and nothing a
// change holds beside them.
func TestWhatReplicasSayIsNeverSentOn(t *testing.T) {
	b, err := json.Marshal(Event{Kind: "k", ID: "i"})
	require.NoError(t, err)
	assert.JSONEq(t, `{"kind":"k","id":"i"}`, string(b))
}
