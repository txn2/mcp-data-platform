package scriptdraft

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// #3198: a loop's writes are one entry with a count, in the order each kind
// of call was first made.
func TestWrites_GroupsEachCallOnce(t *testing.T) {
	create := scriptrun.WriteRecord{Tool: "manage_resource", Call: "manage_resource action=create"}
	remove := scriptrun.WriteRecord{Tool: "manage_resource", Call: "manage_resource action=delete"}
	result := &scriptrun.Result{}
	for i := range 50 {
		result.Writes = append(result.Writes, create)
		if i < 2 {
			result.Writes = append(result.Writes, remove)
		}
	}
	want := []WriteCount{
		{Tool: "manage_resource", Call: create.Call, Count: 50},
		{Tool: "manage_resource", Call: remove.Call, Count: 2},
	}
	out := Report(&script.Script{ID: "s", Name: "loop"}, &Outcome{RunID: "r", AllowWrites: true, Result: result})
	assert.Equal(t, want, out["writes"])
	assert.Equal(t, 52, out["writes_total"])
	assert.Contains(t, out["message"], "The 52 calls listed under writes persisted for real")

	// A draft that failed part way reports what it wrote before that.
	failed := Report(&script.Script{ID: "s", Name: "loop"}, &Outcome{RunID: "r", AllowWrites: true, Err: errors.New("30th refused"), Result: &scriptrun.Result{Writes: result.Writes[:31]}})
	assert.Equal(t, []WriteCount{{Tool: create.Tool, Call: create.Call, Count: 29}, {Tool: remove.Tool, Call: remove.Call, Count: 2}}, failed["writes"])
	assert.Equal(t, 31, failed["writes_total"])
	assert.Equal(t, "30th refused", failed["error"])
}

func TestWrites_NoneIsAnEmptyList(t *testing.T) {
	for _, o := range []*Outcome{nil, {}, {Result: &scriptrun.Result{}}} {
		grouped, total := o.Writes()
		assert.Equal(t, []WriteCount{}, grouped)
		assert.Zero(t, total)
	}
}
