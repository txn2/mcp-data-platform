package origin

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// Copies share their sets of functions, so adding to one leaves the other.
func TestAddLeavesACopyAsItWas(t *testing.T) {
	first := One("op:1").Via("clean")
	kept := first.Clone()
	first.Add(One("op:1").Via("sum"))
	first.Add(One("param:day"))
	assert.Equal(t, Set{"op:1": {"clean": true, "sum": true}, "param:day": {}}, first)
	assert.Equal(t, Set{"op:1": {"clean": true}}, kept)

	first.Add(kept)
	assert.Len(t, first["op:1"], 2, "nothing new changes nothing")
}

func TestMergeJoinsBothBranches(t *testing.T) {
	before := Env{"rows": One("op:1")}
	after := before.Clone()
	after["rows"].Add(One("op:2"))
	after["day"] = One("param:day")
	before.Merge(after)
	assert.Equal(t, Env{"rows": {"op:1": {}, "op:2": {}}, "day": {"param:day": {}}}, before)
	before["day"].Add(One("state"))
	assert.Len(t, after["day"], 1)
}
