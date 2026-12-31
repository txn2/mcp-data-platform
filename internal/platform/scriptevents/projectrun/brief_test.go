package projectrun

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
)

func TestBriefOf(t *testing.T) {
	web := &project.Ref{ID: "prj_1", Name: "Website"}
	for told, want := range map[string]*Brief{
		`null`:           nil,
		`{}`:             nil,
		`{"changes":[]}`: nil,
		`{"changes":7}`:  nil,
		`{"handler":"h","changes":[{"project":{"id":"prj_1","name":"Website"},"item":{"title":"Private words"}}]}`:                  {Changes: 1, Project: web},
		`{"changes":[{"project":{"id":"prj_1","name":"Website"}},{"project":{"id":"prj_1","name":"Website"}}]}`:                     {Changes: 2, Project: web},
		`{"changes":[{"project":{"id":"prj_1","name":"Website"}},{"project":{"id":"prj_2","name":"Shop"}},{"project":{"id":"x"}}]}`: {Changes: 3},
	} {
		var m map[string]any
		require.NoError(t, json.Unmarshal([]byte(told), &m))
		assert.Equal(t, want, BriefOf(m), told)
	}
}
