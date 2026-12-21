package producedby

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestARunIsHeldToAVersion(t *testing.T) {
	ctx := context.Background()
	assert.Empty(t, RunID(ctx))
	var none *Run
	none.Hold(TargetAsset, "a", HeldVersion{Version: 1})
	none.Wrote(TargetAsset, "a", HeldVersion{Version: 1})
	_, ok := none.Held(TargetAsset, "a")
	assert.False(t, ok)
	assert.True(t, none.Reads(TargetAsset, "a", 9), "outside a run nothing is held")

	run := &Run{ID: "sr_1"}
	ctx = InRun(ctx, run)
	assert.Equal(t, "sr_1", RunID(ctx))
	run.Wrote(TargetAsset, "a", HeldVersion{Version: 3})
	_, ok = RunOf(ctx).Held(TargetAsset, "a")
	assert.False(t, ok, "a file the run only writes is not held")

	run.Hold(TargetAsset, "a", HeldVersion{Version: 6, Key: "six"})
	at, ok := RunOf(ctx).Held(TargetAsset, "a")
	assert.True(t, ok)
	assert.Equal(t, "six", at.Key)
	assert.True(t, run.Reads(TargetAsset, "a", 5))
	assert.False(t, run.Reads(TargetAsset, "a", 7))
	assert.True(t, run.Reads(TargetResource, "a", 7), "another kind's file of the same id is another file")

	run.Wrote(TargetAsset, "a", HeldVersion{Version: 8, Key: "eight"})
	at, _ = run.Held(TargetAsset, "a")
	assert.Equal(t, 8, at.Version, "it reads back what it wrote")
	assert.True(t, run.Reads(TargetAsset, "a", 8))
	assert.False(t, run.Reads(TargetAsset, "a", 7), "and still not what somebody else wrote in between")

	stored := AsStored(ctx)
	assert.True(t, RunOf(stored).Reads(TargetAsset, "a", 7), "what is stored is read whole")
	assert.Equal(t, "sr_1", RunID(stored))
	assert.False(t, run.Reads(TargetAsset, "a", 7), "and the run itself is still held")
	assert.Nil(t, RunOf(AsStored(context.Background())))
}

func TestTheProducerAndTheRunAreSetApart(t *testing.T) {
	who, run := Producer{Kind: KindScript, ID: "s1", Label: "sync"}, &Run{ID: "sr_1"}
	for name, ctx := range map[string]context.Context{
		"the producer first": InRun(With(context.Background(), who), run),
		"the run first":      With(InRun(context.Background(), run), who),
	} {
		t.Run(name, func(t *testing.T) {
			got, ok := From(ctx)
			assert.True(t, ok)
			assert.Equal(t, who, got)
			assert.Same(t, run, RunOf(ctx))
		})
	}
	assert.False(t, Has(InRun(context.Background(), run)), "a run alone names no producer")
}
