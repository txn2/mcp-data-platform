package lastuse

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestOneWriteAMinuteForEachName(t *testing.T) {
	var n Noter
	start := time.Now()
	for _, tc := range []struct {
		name string
		at   time.Time
		want bool
	}{
		{"a", start, true},
		{"a", start.Add(59 * time.Second), false},
		{"b", start.Add(59 * time.Second), true},
		{"a", start.Add(time.Minute), true},
	} {
		if got := n.due(tc.name, tc.at); got != tc.want {
			t.Fatalf("%s at %s: due %v, want %v", tc.name, tc.at.Sub(start), got, tc.want)
		}
	}
}

func TestAWriteOutlivesTheRequestAndAFailureIsTriedAgain(t *testing.T) {
	var n Noter
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got := make(chan error, 1)
	n.Note(ctx, "a", func(ctx context.Context) error {
		got <- ctx.Err()
		return errors.New("down")
	})
	if err := <-got; err != nil {
		t.Fatalf("the write ended with the request: %v", err)
	}
	again := make(chan struct{}, 1)
	for {
		n.Note(ctx, "a", func(context.Context) error { again <- struct{}{}; return nil })
		select {
		case <-again:
			return
		case <-time.After(time.Millisecond):
		}
	}
}

func TestNamesNotUsedLatelyAreForgotten(t *testing.T) {
	n := Noter{at: map[string]time.Time{}}
	now := time.Now()
	for i := range maxNames {
		n.at[string(rune(i+1000))] = now.Add(-time.Hour)
	}
	n.due("new", now)
	if len(n.at) != 1 {
		t.Fatalf("%d names are kept", len(n.at))
	}
}
