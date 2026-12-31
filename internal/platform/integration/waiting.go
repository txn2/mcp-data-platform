package integration

import "time"

// How an item the script answers pending for is asked about again (#3746).
const (
	// AskAgainFirst is how long after the first such answer the script is
	// asked again. Each next wait is as long as the item has waited so far, up
	// to the operation's timer.
	AskAgainFirst = time.Minute
	// WaitingLimit is how long an item may wait before it is shown as a
	// problem.
	WaitingLimit = time.Hour
)

// waiting reports whether the script's last answer was that the item is not
// ready yet. An item it has not answered for is pending and not waiting.
func (it *StoredItem) waiting() bool {
	return it.Status == StatusPending && it.PendingSince != nil
}

// since is when the item began waiting, nil while it does not, and overdue
// whether that is longer ago than WaitingLimit.
func (it *StoredItem) since(now time.Time) (at *time.Time, overdue bool) {
	if !it.waiting() {
		return nil, false
	}
	return it.PendingSince, now.Sub(*it.PendingSince) > WaitingLimit
}

// askAgainAt is when the script is asked again because an item waits, ok false
// when none does. Every run asks about every item, so the wait runs from the
// end of the last one, whatever it answered: a script that leaves a waiting
// item out of its answer is asked no more often than one that repeats it.
func askAgainAt(stored []StoredItem, b *Binding) (at time.Time, ok bool) {
	if b.LastFinishedAt == nil {
		return time.Time{}, false
	}
	most := time.Duration(b.IntervalSeconds) * time.Second
	wait := most
	for i := range stored {
		if it := &stored[i]; it.waiting() && !it.Removing {
			ok = true
			wait = min(wait, max(b.LastFinishedAt.Sub(*it.PendingSince), AskAgainFirst))
		}
	}
	return b.LastFinishedAt.Add(wait), ok
}
