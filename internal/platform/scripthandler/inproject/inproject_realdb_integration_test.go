//go:build integration

package inproject

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents/projectrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scripthandler"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

const (
	priya = "priya@example.com"
	sam   = "sam@example.com"
	web   = "prj_web"
	shop  = "prj_shop"
)

// leads is who leads which project.
type leads map[string]string

func (l leads) Open(_ context.Context, a project.Actor, id, _, _ string) (*project.Opened, error) {
	if l[id] != a.Email {
		return nil, project.ErrNotFound
	}
	return &project.Opened{}, nil
}

func ref[T any](v T) *T { return &v }

// TestHandlersRealDB (#3740): who may keep one for which project, what a change
// keeps, and whose a handler is after it.
func TestHandlersRealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := t.Context()
	_, err := db.ExecContext(ctx, `INSERT INTO projects (id, name, status, created_by) VALUES ($1, 'Website', 'active', $3), ($2, 'Shop', 'active', $3)`, web, shop, priya)
	require.NoError(t, err)
	sc := &script.Script{Name: "tell", Source: "def main():\n    print(1)\n", OwnerEmail: sam, Enabled: true}
	require.NoError(t, scriptstore.New(db).Create(ctx, sc, script.Author{Email: sam}))
	who := leads{web: sam, shop: priya}
	h := &Handlers{Store: &projectrun.Store{DB: db}, Rules: &projectrun.Rules{
		Projects: who,
		Person:   func(email string, _ []string) project.Actor { return project.Actor{Email: email} },
		Known: func(_ context.Context, email string) ([]project.Actor, bool, error) {
			return []project.Actor{{Email: email}}, true, nil
		},
		Names: func(context.Context, []string) (map[string]string, error) {
			return map[string]string{sam: "Sam Ortiz"}, nil
		},
	}}
	may := func(string) error { return nil }
	as := func(email string, admin bool, r scripthandler.SetRequest) scripthandler.SetRequest {
		r.Script, r.Kind, r.Caller = sc, scripthandler.KindProject, scripthandler.Caller{Email: email, Roles: []string{"web"}, Admin: admin}
		return r
	}
	req := func(project string, events ...string) scripthandler.SetRequest {
		return scripthandler.SetRequest{Project: &project, Events: events}
	}

	for want, r := range map[string]scripthandler.SetRequest{
		"only a Lead of the project or an administrator":        as(sam, false, req(shop, "state")),
		"only an administrator can run an automation for every": as(sam, false, req("", "state")),
		"no project has that id":                                as(priya, true, req("prj_none", "state")),
		"project says where":                                    as(sam, false, scripthandler.SetRequest{Events: []string{"state"}}),
		`unknown event "opened"`:                                as(sam, false, req(web, "opened")),
		"say what runs it":                                      as(sam, false, req(web)),
		"a condition is about one of":                           as(sam, false, scripthandler.SetRequest{Project: ref(web), Events: []string{"state"}, OnlyWhen: &[]scripthandler.ProjectCondition{{What: "Title", Is: "x"}}}),
		scriptevents.ErrHandlerNotFound.Error():                 as(sam, false, scripthandler.SetRequest{Handler: "00000000-0000-0000-0000-000000000000"}),
	} {
		_, err := h.Set(ctx, r, may)
		require.ErrorContains(t, err, want)
	}
	_, missing := h.Set(ctx, as(sam, false, req("prj_none", "state")), may)
	_, notTheirs := h.Set(ctx, as(sam, false, req(shop, "state")), may)
	assert.Equal(t, missing.Error(), notTheirs.Error(), "a project that is not there and one they do not lead")
	stops := errors.New("the script needs a value")
	_, err = h.Set(ctx, as(sam, false, req(web, "state")), func(string) error { return stops })
	require.ErrorIs(t, err, stops)

	first := as(sam, false, req(web, "state", "created", "state"))
	first.SubProjects, first.OnlyWhen = ref(true), &[]scripthandler.ProjectCondition{{What: "state", Is: "Blocked"}}
	made, err := h.Set(ctx, first, may)
	require.NoError(t, err)
	assert.Equal(t, []string{"created", "state"}, made.Fields["events"], "each once, in one order")
	assert.Equal(t, "What happens in Website runs tell once for each call, with it on run.project_event.", made.Said)
	id, _ := made.Fields["handler"].(string)

	changed, err := h.Set(ctx, as(sam, false, scripthandler.SetRequest{Handler: id, OnlyWhen: &[]scripthandler.ProjectCondition{}}), may)
	require.NoError(t, err)
	assert.Equal(t, []any{web, true, []string{"created", "state"}, sam, true}, []any{
		changed.Fields["project"], changed.Fields["sub_projects"], changed.Fields["events"], changed.Fields["set_by"], changed.Enabled,
	}, "what is not sent is kept")
	assert.Empty(t, changed.Fields["only_when"])

	who[web] = priya
	_, err = h.Set(ctx, as(sam, false, scripthandler.SetRequest{Handler: id, Events: []string{"due"}}), may)
	require.ErrorIs(t, err, scripthandler.ErrNotAllowed, "a change is held to the rule adding one is")
	got, err := h.Get(ctx, sc, id)
	require.NoError(t, err)
	assert.Equal(t, "Sam Ortiz no longer leads this project. A Lead can add it again.", got.Fields["stopped"])
	require.NoError(t, h.Enable(ctx, id, false, scripthandler.Caller{Email: sam}), "turning it off is the owner's")
	require.ErrorIs(t, h.Enable(ctx, id, true, scripthandler.Caller{Email: sam}), scripthandler.ErrNotAllowed)
	require.NoError(t, h.Enable(ctx, id, true, scripthandler.Caller{Email: priya}))
	got, err = h.Get(ctx, sc, id)
	require.NoError(t, err)
	assert.Equal(t, []any{priya, true, nil}, []any{got.Fields["set_by"], got.Enabled, got.Fields["stopped"]}, "it is of who turned it on")
	require.NoError(t, h.Move(ctx, id, "dev", priya))

	every, err := h.Set(ctx, as(priya, true, scripthandler.SetRequest{Project: ref(""), SubProjects: ref(true), Events: []string{"linked"}, Enabled: ref(false)}), may)
	require.NoError(t, err)
	assert.Equal(t, []any{"", false, false}, []any{every.Fields["project"], every.Fields["sub_projects"], every.Enabled})
	assert.True(t, strings.HasPrefix(every.Said, "What happens in every project runs tell"), every.Said)

	require.NoError(t, h.Delete(ctx, id))
	for _, err := range []error{h.Delete(ctx, id), h.Enable(ctx, id, true, scripthandler.Caller{Email: priya}), h.Enable(ctx, id, false, scripthandler.Caller{Email: priya})} {
		require.ErrorIs(t, err, scriptevents.ErrHandlerNotFound)
	}
	_, err = h.Get(ctx, sc, id)
	require.ErrorIs(t, err, scriptevents.ErrHandlerNotFound)
	for range scripthandler.MaxPerKind - 1 {
		_, err = h.Set(ctx, as(priya, false, req(web, "state")), may)
		require.NoError(t, err)
	}
	_, err = h.Set(ctx, as(priya, false, req(web, "state")), may)
	require.ErrorContains(t, err, "the most a script may hold")
}
