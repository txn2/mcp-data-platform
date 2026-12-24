package libscope

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCheckExists(t *testing.T) {
	ctx := context.Background()
	assert.NoError(t, CheckExists(ctx, Project, "prj_1"), "nothing installed looks nothing up")
	InstallProjects(func(_ context.Context, id string) (bool, error) {
		if id == "broken" {
			return false, errors.New("down")
		}
		return id == "prj_1", nil
	})
	t.Cleanup(func() { InstallProjects(nil) })
	assert.NoError(t, CheckExists(ctx, Project, "prj_1"))
	assert.NoError(t, CheckExists(ctx, Persona, "nobody"), "only a project is looked up")
	assert.ErrorContains(t, CheckExists(ctx, Project, "prj_2"), `there is no project "prj_2"`)
	assert.ErrorIs(t, CheckExists(ctx, Project, "prj_2"), ErrNoProject)
	assert.ErrorContains(t, CheckExists(ctx, Project, "broken"), "down")
}
