package portal

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/views"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

type fakeViews struct {
	caller views.Caller
	id     string
	limit  int
	offset int
	err    error
}

func (f *fakeViews) List(_ context.Context, c views.Caller) ([]views.View, error) {
	f.caller = c
	return []views.View{{ID: "v1", Name: "Finance", Permission: views.PermissionViewer}}, f.err
}

func (f *fakeViews) Run(_ context.Context, c views.Caller, id string, limit, offset int) (*views.View, *views.Result, error) {
	f.caller, f.id, f.limit, f.offset = c, id, limit, offset
	if f.err != nil {
		return nil, nil, f.err
	}
	return &views.View{ID: id, Name: "Finance"}, &views.Result{
		Assets: []portaldomain.Asset{{ID: "a1", Name: "Q4 revenue"}}, Total: 1, Limit: 50,
		Groups: portaldomain.AssetGroups{Statuses: []portaldomain.FacetCount{{Value: "deprecated", Count: 1}}, Tags: []portaldomain.FacetCount{}},
	}, nil
}

// Reach marks the caller external when it holds the external role, as the
// service does from the persona registry.
func (*fakeViews) Reach(c views.Caller) *portaldomain.Reach {
	r := *c.Reach
	r.External = slices.Contains(c.Roles, "dp_guest")
	return &r
}

func viewsCtx() context.Context {
	return middleware.WithPlatformContext(context.Background(), &middleware.PlatformContext{
		UserID: "u2", UserEmail: "bob@example.com", PersonaName: "finance", Roles: []string{"dp_finance"},
	})
}

func TestSetViewsNilLeavesActionsUnknown(t *testing.T) {
	tk := New(Config{Name: "test"})
	tk.SetViews(nil)
	res, _, err := tk.handleManageAsset(viewsCtx(), nil, manageAssetInput{Action: actionRunView, ViewID: "v1"})
	require.NoError(t, err)
	assert.True(t, res.IsError)
}

func TestListAndRunViews(t *testing.T) {
	fake := &fakeViews{}
	tk := New(Config{Name: "test"})
	tk.SetViews(fake)

	res, _, err := tk.handleManageAsset(viewsCtx(), nil, manageAssetInput{Action: actionListViews})
	require.NoError(t, err)
	require.False(t, res.IsError)
	assert.InDelta(t, 1, extractJSON(t, res)["total"], 0)
	assert.Equal(t, "u2", fake.caller.Reach.Owner.UserID)
	assert.Equal(t, "finance", fake.caller.Reach.Persona)
	assert.Equal(t, []string{"dp_finance"}, fake.caller.Roles, "the roles decide whether the caller is a guest")

	res, _, err = tk.handleManageAsset(viewsCtx(), nil, manageAssetInput{Action: actionRunView, ViewID: "v1", Limit: 10, Offset: 20})
	require.NoError(t, err)
	require.False(t, res.IsError)
	out := extractJSON(t, res)
	assert.Equal(t, "v1", fake.id)
	assert.Equal(t, 10, fake.limit)
	assert.Equal(t, 20, fake.offset)
	assert.Len(t, out["data"], 1)
	assert.Contains(t, out, "groups")
	assert.Equal(t, "u2", fake.caller.Reach.Owner.UserID, "the view runs for the caller")

	res, _, err = tk.handleManageAsset(viewsCtx(), nil, manageAssetInput{Action: actionRunView})
	require.NoError(t, err)
	assert.True(t, res.IsError, "run_view needs view_id")

	fake.err = views.ErrNotFound
	res, _, err = tk.handleManageAsset(viewsCtx(), nil, manageAssetInput{Action: actionRunView, ViewID: "v9"})
	require.NoError(t, err)
	assert.True(t, res.IsError)
	fake.err = errors.New("boom")
	res, _, err = tk.handleManageAsset(viewsCtx(), nil, manageAssetInput{Action: actionRunView, ViewID: "v1"})
	require.NoError(t, err)
	assert.True(t, res.IsError)
	res, _, err = tk.handleManageAsset(viewsCtx(), nil, manageAssetInput{Action: actionListViews})
	require.NoError(t, err)
	assert.True(t, res.IsError)
}

// A call carrying no person (a managed-script run) opens no view.
func TestViewActionsNeedAPerson(t *testing.T) {
	tk := New(Config{Name: "test"})
	tk.SetViews(&fakeViews{})
	for _, action := range []string{actionListViews, actionRunView} {
		res, _, err := tk.handleManageAsset(context.Background(), nil, manageAssetInput{Action: action, ViewID: "v1"})
		require.NoError(t, err)
		assert.True(t, res.IsError, action)
	}
}
