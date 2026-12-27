package projectwire

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// updatingPages records the one update it is asked for and answers err.
type updatingPages struct {
	knowledgepage.Store
	id     string
	update knowledgepage.Update
	scoped string
	err    error
}

func (u *updatingPages) Update(ctx context.Context, id string, up knowledgepage.Update) error {
	u.id, u.update, u.scoped = id, up, authorizedFor(ctx)
	return u.err
}

// TestPageStoreUpdate: an update_page write is the store's Update scoped to
// the project, held to the version read, and a moved page is the project's
// own refusal (#3128).
func TestPageStoreUpdate(t *testing.T) {
	f := &updatingPages{}
	s := pageStore{store: f}
	require.NoError(t, s.Update(context.Background(), "prj_1", project.PageWrite{PageID: "kp_1", Body: new("new body"), Base: 4, By: "priya@example.com"}))
	assert.Equal(t, "kp_1", f.id)
	assert.Equal(t, "prj_1", f.scoped)
	require.NotNil(t, f.update.Body)
	assert.Equal(t, "new body", *f.update.Body)
	assert.Equal(t, 4, f.update.BaseVersion)
	assert.Equal(t, "priya@example.com", f.update.UpdatedBy)

	f.err = knowledgepage.ErrVersionMoved
	require.ErrorIs(t, s.Update(context.Background(), "prj_1", project.PageWrite{PageID: "kp_1", Body: new("x"), Base: 4, By: "p"}), project.ErrPageMoved)
	down := errors.New("down")
	f.err = down
	require.ErrorIs(t, s.Update(context.Background(), "prj_1", project.PageWrite{PageID: "kp_1", Body: new("x"), Base: 4, By: "p"}), down)
}
