package projectrun

import (
	"encoding/json"

	"github.com/txn2/mcp-data-platform/internal/project"
)

// Brief is what started a run, for the run's page: how many changes, and the
// project they were in, nil for changes in several.
type Brief struct {
	Changes int          `json:"changes" example:"3"`
	Project *project.Ref `json:"project,omitempty"`
}

// BriefOf is what a run was told, in brief, nil for a run started otherwise.
func BriefOf(told map[string]any) *Brief {
	raw, err := json.Marshal(told[KeyChanges])
	if told == nil || err != nil {
		return nil
	}
	var changes []struct {
		Project project.Ref `json:"project"`
	}
	if json.Unmarshal(raw, &changes) != nil || len(changes) == 0 {
		return nil
	}
	out := &Brief{Changes: len(changes), Project: &changes[0].Project}
	for _, c := range changes {
		if c.Project.ID != out.Project.ID {
			out.Project = nil
			break
		}
	}
	return out
}
