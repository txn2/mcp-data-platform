package holding

import (
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/waitson"
)

var now = time.Date(2026, 5, 20, 9, 0, 0, 0, time.UTC)

func ago(days int) time.Time { return now.AddDate(0, 0, -days) }

// may is a rule that lets these people answer.
func may(people ...string) func(string) bool {
	return func(email string) bool { return slices.Contains(people, email) }
}

var reading = Reading{Now: now, Show: 5}

func request(s State, people ...string) Asked {
	return Asked{On: waitson.InQueue(), Since: ago(1), Group: waitson.Administrators, State: s, May: may(people...)}
}

func TestOn_TakenAndHanded(t *testing.T) {
	taken := request(State{Seq: 1, Holder: "bea@example.com", Why: ChangeTaken, By: "bea@example.com", At: ago(0)}, "ann@example.com", "bea@example.com")
	at := ago(0)
	mine := reading.On("bea@example.com", taken)
	assert.Equal(t, waitson.On{People: []string{"bea@example.com"}, Why: waitson.Taken, By: "bea@example.com", At: &at}, mine, "it is theirs and in no queue")
	others := reading.On("ann@example.com", taken)
	assert.Equal(t, waitson.Administrators, others.Queue, "the others keep it in the group")
	assert.Equal(t, []string{"bea@example.com"}, others.People, "with who has it")

	handed := request(State{Seq: 2, Holder: "ann@example.com", Why: ChangeHanded, By: "bea@example.com", At: ago(0)}, "ann@example.com", "bea@example.com")
	assert.Equal(t, waitson.Handed, reading.On("bea@example.com", handed).Why)
	assert.Empty(t, reading.On("ann@example.com", handed).Queue)
}

// TestOn_NobodyHasIt: put back, and as soon as its holder may no longer answer
// it, the request is the group's, whoever the rules asked first.
func TestOn_NobodyHasIt(t *testing.T) {
	for name, s := range map[string]State{
		"put back":           {Seq: 2, Why: ChangePutBack, By: "bea@example.com", At: ago(0)},
		"may no longer":      {Seq: 1, Holder: "gone@example.com", Why: ChangeTaken, By: "gone@example.com", At: ago(9)},
		"handed, may no lon": {Seq: 3, Holder: "gone@example.com", Why: ChangeHanded, By: "bea@example.com", At: ago(9)},
	} {
		a := request(s, "ann@example.com", "bea@example.com")
		a.On = waitson.ByName(waitson.Owner, "site", "ann@example.com")
		assert.Equal(t, waitson.InQueue(), reading.On("ann@example.com", a), name)
		assert.Empty(t, a.HeldBy(), name)
	}
}

// TestOn_LeftTooLong: what waits on a person by name is in the group for the
// others once it waited the period, counted from when it became theirs.
func TestOn_LeftTooLong(t *testing.T) {
	byName := request(State{}, "ann@example.com", "bea@example.com")
	byName.On = waitson.ByName(waitson.Owner, "site", "ann@example.com")
	byName.Since = ago(4)
	assert.Empty(t, reading.On("bea@example.com", byName).Queue, "4 days of 5")
	byName.Since = ago(5)
	late := reading.On("bea@example.com", byName)
	assert.Equal(t, waitson.Administrators, late.Queue)
	assert.Equal(t, 5, late.Days)
	assert.Zero(t, reading.On("ann@example.com", byName).Days, "their own list does not count the days")
	assert.Empty(t, reading.On("ann@example.com", byName).Queue)
	assert.Zero(t, Reading{Now: now}.On("bea@example.com", byName).Days, "0 is never")

	since := request(State{Seq: 1, Holder: "ann@example.com", Why: ChangeHanded, By: "bea@example.com", At: ago(1)}, "ann@example.com", "bea@example.com")
	since.Since = ago(30)
	assert.Zero(t, reading.On("bea@example.com", since).Days, "theirs since yesterday")
}

func TestReminded(t *testing.T) {
	byName := request(State{Reminded: map[string]time.Time{"ann@example.com": now.Add(-23 * time.Hour)}}, "ann@example.com", "bea@example.com")
	byName.On = waitson.ByName(waitson.Named, "", "Ann@example.com")
	got := reading.On("bea@example.com", byName).RemindedAt
	require.NotNil(t, got)
	assert.Equal(t, now.Add(-23*time.Hour), *got)
	assert.Nil(t, reading.On("ann@example.com", byName).RemindedAt)
	byName.State.Reminded["ann@example.com"] = now.Add(-Every)
	assert.Nil(t, reading.On("bea@example.com", byName).RemindedAt, "they can be reminded again")
}

// TestTold: a person who may not see who works here is told their own address
// at most, however the request came to wait on somebody.
func TestTold(t *testing.T) {
	at := now
	on := waitson.On{People: []string{"ann@example.com"}, Why: waitson.Handed, By: "bea@example.com", At: &at, Days: 7, RemindedAt: &at, Queue: waitson.Administrators}
	assert.Equal(t, waitson.On{People: []string{}, Why: waitson.Handed, Queue: waitson.Administrators}, on.Told("client@example.org"))
	assert.Equal(t, []string{"ann@example.com"}, on.Told("ann@example.com").People)
}
