package projectrun

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
)

// leads opens a project for its Lead, and fails for everybody with err.
type leads struct {
	of  map[string]string
	err error
}

func (l *leads) Open(_ context.Context, a project.Actor, id, role, _ string) (*project.Opened, error) {
	switch who, there := l.of[id]; {
	case l.err != nil:
		return nil, l.err
	case role != project.RoleLead || !there:
		return nil, project.ErrNotFound
	case who != a.Email:
		return nil, project.ErrNotAllowed
	}
	return &project.Opened{}, nil
}

// TestRules: a Lead and an administrator, and nobody else, asked by the roles
// the directory has for them now, and for a key it does not know by those it had.
func TestRules(t *testing.T) {
	ctx := t.Context()
	l := &leads{of: map[string]string{"prj_1": "dana@example.com"}}
	directory := map[string][]project.Actor{
		"dana@example.com": {{Email: "dana@example.com"}},
		"root@example.com": {{Email: "root@example.com"}, {Email: "root@example.com", Admin: true}},
		"omar@example.com": {{Email: "omar@example.com"}},
	}
	r := &Rules{
		Projects: l,
		Person: func(email string, roles []string) project.Actor {
			return project.Actor{Email: email, Admin: len(roles) == 1 && roles[0] == "admin"}
		},
		Known: func(_ context.Context, email string) ([]project.Actor, bool, error) {
			who, ok := directory[email]
			return who, ok, nil
		},
		Names: func(context.Context, []string) (map[string]string, error) {
			return map[string]string{"omar@example.com": "Omar Diaz"}, nil
		},
	}
	assert.Nil(t, Installed())
	Install(r)
	t.Cleanup(func() { Install(nil) })
	assert.Same(t, r, Installed())

	for _, c := range []struct {
		who         project.Actor
		in, comment string
		want        bool
	}{
		{project.Actor{Email: "dana@example.com"}, "prj_1", "its Lead", true},
		{project.Actor{Email: "omar@example.com"}, "prj_1", "somebody else", false},
		{project.Actor{Email: "dana@example.com"}, "prj_2", "a project that is not there", false},
		{project.Actor{Email: "dana@example.com"}, "", "every project", false},
		{project.Actor{Email: "root@example.com", Admin: true}, "", "every project, for an administrator", true},
		{project.Actor{}, "prj_1", "nobody", false},
	} {
		ok, err := r.Allows(ctx, c.who, c.in)
		require.NoError(t, err)
		assert.Equal(t, c.want, ok, c.comment)
	}

	for _, c := range []struct {
		h    Handler
		want string
	}{
		{Handler{Project: "prj_1", Enabled: true, SetBy: "dana@example.com"}, ""},
		{Handler{Project: "prj_1", Enabled: true, SetBy: "omar@example.com", SetRoles: []string{"admin"}}, "Omar Diaz no longer leads this project. A Lead can add it again."},
		{Handler{Project: "prj_1", SetBy: "omar@example.com"}, ""},
		{Handler{Project: "prj_1", Stopped: "kept"}, "kept"},
		{Handler{Enabled: true, SetBy: "root@example.com"}, ""},
		{Handler{Enabled: true, SetBy: "key@example.com", SetRoles: []string{"admin"}}, ""},
		{Handler{Enabled: true, SetBy: "key@example.com", SetRoles: []string{"web"}}, "key@example.com is no longer an administrator. An administrator can add it again."},
	} {
		said, err := r.Stopped(ctx, &c.h)
		require.NoError(t, err)
		assert.Equal(t, c.want, said, "%+v", c.h)
	}

	l.err = assert.AnError
	_, err := r.Allows(ctx, project.Actor{Email: "dana@example.com"}, "prj_1")
	require.ErrorIs(t, err, assert.AnError)
	_, err = r.Stopped(ctx, &Handler{Project: "prj_1", Enabled: true, SetBy: "dana@example.com"})
	require.ErrorIs(t, err, assert.AnError, "a failure is no reason to stop a handler")
	r.Known = func(context.Context, string) ([]project.Actor, bool, error) { return nil, false, assert.AnError }
	_, err = r.Stopped(ctx, &Handler{Enabled: true, SetBy: "root@example.com"})
	require.ErrorIs(t, err, assert.AnError)
}
