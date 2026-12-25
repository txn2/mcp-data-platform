package capacity

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/pkg/portal/s3adapter"
)

// A bucket where nothing fits keeps the first files and counts all of them,
// and what a reclaim deleted is in neither.
func TestFindings(t *testing.T) {
	f := findings{}
	for i := range KeptFiles + 5 {
		f.addUnused("p", "exports", s3adapter.WalkedObject{Key: string(rune('a' + i)), Size: 1})
		f.addMissing("p", "exports", string(rune('a'+i)))
	}
	one := f[usageKey{"p", "exports"}]
	assert.Len(t, one.UnusedFiles, KeptFiles)
	assert.Len(t, one.MissingFiles, KeptFiles)
	assert.Equal(t, int64(KeptFiles+5), one.Missing)
	f.deleted(map[usageKey]map[string]bool{{"p", "exports"}: {"a": true, "b": true}})
	assert.Equal(t, int64(KeptFiles+3), one.Unused)
	assert.Equal(t, "c", one.UnusedFiles[0].Key)
	assert.Nil(t, one.UnusedFiles[0].Saved)
}
