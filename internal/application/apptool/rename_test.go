package apptool

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/apprename"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/releasepolicy"
)

// renames renames in the test store, which holds applications by name.
type renames struct{ s *store }

func (r renames) Rename(_ context.Context, id, from, to string) error {
	a := r.s.apps[from]
	if a == nil || a.ID != id {
		return &appsvc.RefusedError{Msg: "renamed meanwhile"}
	}
	if r.s.apps[to] != nil {
		return application.ErrNameTaken
	}
	delete(r.s.apps, from)
	a.Name = to
	r.s.apps[to] = a
	return nil
}

func (r renames) Holder(_ context.Context, name string) (string, error) {
	if r.s.apps[name] != nil {
		return "application", nil
	}
	return "", nil
}

type queue struct{ filed []approval.SubmitRename }

func (*queue) RenameApproved(context.Context, string, string, string) bool { return false }

func (q *queue) SubmitRename(_ context.Context, _ approval.Actor, in approval.SubmitRename) (*approval.Request, error) {
	q.filed = append(q.filed, in)
	return &approval.Request{ID: "apr_7"}, nil
}

// TestTool_UpdateRenameTo is #2875 through the protocol: update rename_to
// renames keeping the id and the description, the result says what moved, a
// taken name is refused, and an application with an environment that
// requires approval waits on a person, filed in Approvals when the client
// cannot ask.
func TestTool_UpdateRenameTo(t *testing.T) {
	st := &store{apps: map[string]*application.Application{}}
	svc := &appsvc.Service{Store: st, Scripts: scripts{}}
	q := &queue{}
	tool := &Tool{Service: svc, Renamer: &apprename.Renamer{Apps: svc, Store: renames{s: st}, Approvals: q}}
	owner := session(t, tool, pcFor("jane@example.com", false))

	text, isErr := call(t, owner, map[string]any{"command": "create", "name": "shop-dev", "description": "the shop"})
	require.False(t, isErr, text)
	text, isErr = call(t, owner, map[string]any{"command": "create", "name": "intake"})
	require.False(t, isErr, text)

	text, isErr = call(t, owner, map[string]any{"command": "update", "application": "shop-dev", "rename_to": "intake"})
	assert.True(t, isErr)
	assert.Contains(t, text, "an application named intake exists")

	text, isErr = call(t, owner, map[string]any{"command": "update", "application": "shop-dev", "rename_to": "shop"})
	require.False(t, isErr, text)
	var done apprename.Result
	require.NoError(t, json.Unmarshal([]byte(text), &done))
	assert.Equal(t, "app_shop-dev", done.Application.ID)
	assert.Equal(t, "shop", done.Application.Name)
	assert.Equal(t, "the shop", done.Application.Description)
	assert.Equal(t, "shop-dev", done.RenamedFrom)

	text, isErr = call(t, owner, map[string]any{"command": "update", "application": "shop", "rename_to": "store", "description": "renamed and described"})
	require.False(t, isErr, text)
	assert.Contains(t, text, "renamed and described", "the record's other fields are written after the rename")

	st.apps["store"].Environments = []application.Environment{{Name: "dev"}, {Name: "prod", WhoMayRelease: releasepolicy.People}}
	text, isErr = call(t, owner, map[string]any{"command": "update", "application": "store", "rename_to": "storefront", "reason": "clearer"})
	assert.True(t, isErr)
	assert.Contains(t, text, "APPROVAL_REQUIRED: not done. An agent asks to rename application store to storefront.")
	assert.Contains(t, text, "apr_7")
	require.Len(t, q.filed, 1)
	assert.Equal(t, "clearer", q.filed[0].Reason)
	assert.NotNil(t, st.apps["store"], "nothing renamed")
}

func TestTool_UpdateOwnerLeavesTheDescription(t *testing.T) {
	st := &store{apps: map[string]*application.Application{}}
	tool := &Tool{Service: &appsvc.Service{Store: st, Scripts: scripts{}}}
	owner := session(t, tool, pcFor("jane@example.com", false))
	adm := session(t, tool, pcFor("admin@example.com", true))
	text, isErr := call(t, owner, map[string]any{"command": "create", "name": "shop", "description": "the shop"})
	require.False(t, isErr, text)
	text, isErr = call(t, adm, map[string]any{"command": "update", "application": "shop", "owner_email": "joe@example.com"})
	require.False(t, isErr, text)
	assert.Equal(t, "the shop", st.apps["shop"].Description, "an update naming no description leaves it")

	text, isErr = call(t, owner, map[string]any{"command": "update", "application": "shop", "rename_to": "store"})
	assert.True(t, isErr)
	assert.Contains(t, text, "cannot rename")
}
