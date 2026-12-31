package scripthandler

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

type fakeProjectHandler struct {
	InProject
	scriptID string
}

// fakeProjects keeps project handlers in memory. err fails every call.
type fakeProjects struct {
	w     *world
	byID  map[string]*fakeProjectHandler
	moved string
	err   error
}

func withProjects(t *testing.T, p Projects) {
	t.Helper()
	HaveProjects(p)
	t.Cleanup(func() { projects.Store(nil) })
}

func (f *fakeProjects) Set(_ context.Context, req SetRequest, runs func(string) error) (*InProject, error) {
	if f.err != nil {
		return nil, f.err
	}
	if err := runs(req.Environment); err != nil {
		return nil, err
	}
	id := req.Handler
	if id == "" {
		id = f.w.next("ph")
	}
	on := req.Enabled == nil || *req.Enabled
	f.byID[id] = &fakeProjectHandler{
		scriptID: req.Script.ID,
		Fields:   map[string]any{"handler": id, "enabled": on}, Environment: req.Environment, Enabled: on, Said: "Saved.",
	}
	return &f.byID[id].InProject, nil
}

func (f *fakeProjects) Get(_ context.Context, _ *script.Script, id string) (*InProject, error) {
	if h := f.byID[id]; h != nil && f.err == nil {
		return &h.InProject, nil
	}
	if f.err != nil {
		return nil, f.err
	}
	return nil, scriptevents.ErrHandlerNotFound
}

func (f *fakeProjects) Enable(_ context.Context, id string, enabled bool, _ Caller) error {
	if f.err == nil {
		f.byID[id].Fields["enabled"], f.byID[id].Enabled = enabled, enabled
	}
	return f.err
}

func (f *fakeProjects) Move(_ context.Context, _, environment, _ string) error {
	f.moved = environment
	return f.err
}

func (f *fakeProjects) Delete(_ context.Context, id string) error {
	delete(f.byID, id)
	return f.err
}

// TestAProjectHandler (#3740): the commands of every kind work on one, and a
// deployment without projects refuses each.
func TestAProjectHandler(t *testing.T) {
	w := newWorld()
	sc := w.add("s1", "tell", "jane@example.com", mainSource)
	svc, ctx := w.service(), t.Context()
	where := "prj_1"
	set := SetRequest{Script: sc, Kind: KindProject, Project: &where, Events: []string{"state"}, Caller: jane}

	_, err := svc.Set(ctx, set)
	require.ErrorIs(t, err, ErrInvalid)
	assert.ErrorContains(t, err, "this deployment has no projects")
	_, err = svc.describeProject(ctx, Handler{ID: "ph_1", Kind: KindProject}, sc)
	require.ErrorIs(t, err, ErrInvalid)
	require.ErrorIs(t, inProject(func(Projects) error { return nil }), ErrInvalid)

	p := w.projects
	withProjects(t, p)
	off := false
	set.Enabled = &off
	out, err := svc.Set(ctx, set)
	require.NoError(t, err)
	id, _ := out["handler"].(string)
	assert.Equal(t, "Saved. It is off, and starts nothing until it is turned on with handler_enable.", out["message"])

	got, err := svc.Get(ctx, id, jane)
	require.NoError(t, err)
	assert.Equal(t, false, got["enabled"])
	_, err = svc.Enable(ctx, id, true, jane)
	require.NoError(t, err)
	assert.Equal(t, true, p.byID[id].Fields["enabled"])
	_, err = svc.Get(ctx, id, bob)
	require.Error(t, err, "another person's")

	p.err = errDown
	_, err = svc.Set(ctx, set)
	require.ErrorIs(t, err, ErrStore)
	_, err = svc.Enable(ctx, id, false, jane)
	require.ErrorIs(t, err, ErrStore)
	_, err = svc.describeProject(ctx, Handler{ID: id, Kind: KindProject}, sc)
	require.ErrorIs(t, err, ErrStore)
	p.err = nil

	set.Environment = "dev"
	_, err = svc.Set(ctx, set)
	assert.ErrorContains(t, err, `environment "dev"`, "a script no application holds")
	_, err = svc.Delete(ctx, id, jane)
	require.NoError(t, err)
	assert.Empty(t, p.byID)
}
