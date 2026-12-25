package auditredact

import (
	"context"
	"slices"
	"sync"
	"testing"
)

func TestACallListsEachSecretItSentOnce(t *testing.T) {
	ctx, names := WithSecretNames(context.Background())
	var wg sync.WaitGroup
	for _, n := range []string{"b", "a", "b", "a"} {
		wg.Go(func() { NoteSecret(ctx, n) })
	}
	wg.Wait()
	if got := names.List(); !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("got %v", got)
	}
}

func TestAnotherCallAndNoCallAddNothing(t *testing.T) {
	outer, first := WithSecretNames(context.Background())
	inner, second := WithSecretNames(outer)
	NoteSecret(inner, "x")
	NoteSecret(context.Background(), "y")
	if len(first.List()) != 0 || !slices.Equal(second.List(), []string{"x"}) {
		t.Fatalf("outer %v, inner %v", first.List(), second.List())
	}
	if (*SecretNames)(nil).List() != nil {
		t.Fatal("no collector lists nothing")
	}
}
