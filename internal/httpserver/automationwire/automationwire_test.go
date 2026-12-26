package automationwire

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/httpserver/scripthttp"
	"github.com/txn2/mcp-data-platform/internal/platform/scripthandler"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	"github.com/txn2/mcp-data-platform/pkg/script"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

type kit struct {
	registry.Toolkit
	name, conn string
}

func (k kit) Name() string       { return k.name }
func (k kit) Connection() string { return k.conn }

type many struct {
	kit
	conns []string
}

func (m many) ListConnections() []toolkit.ConnectionDetail {
	out := make([]toolkit.ConnectionDetail, 0, len(m.conns))
	for _, c := range m.conns {
		out = append(out, toolkit.ConnectionDetail{Name: c})
	}
	return out
}

type kits []registry.Toolkit

func (k kits) All() []registry.Toolkit { return k }

func TestServes(t *testing.T) {
	all := kits{kit{name: "wh", conn: "warehouse"}, many{name: "api", conns: []string{"crm", "billing"}}}
	for name, want := range map[string]bool{"wh": true, "warehouse": true, "billing": true, "gone": false} {
		assert.Equal(t, want, serves(all, name), name)
	}
}

type scripts struct {
	script.Store
	held *script.Script
	err  error
}

func (s scripts) GetByID(context.Context, string) (*script.Script, error) { return s.held, s.err }

type versions struct {
	script.VersionStore
	held map[int]*script.Version
}

func (v versions) GetVersion(_ context.Context, _ string, n int) (*script.Version, error) {
	return v.held[n], nil
}

// A run again starts the version that runs now, or says why none can.
func TestCurrent(t *testing.T) {
	sc := script.Script{ID: "s1", Name: "daily", Status: script.StatusActive, Enabled: true, Version: 3}
	ask := func(change func(*script.Script), held map[int]*script.Version, err error) (*script.Version, string, error) {
		one := sc
		change(&one)
		return current(scripthttp.Deps{Scripts: scripts{held: &one, err: err}, Versions: versions{held: held}, Handlers: &scripthandler.Service{}})(t.Context(), "s1")
	}
	same := func(*script.Script) {}
	v, refusal, err := ask(same, map[int]*script.Version{3: {Version: 3}}, nil)
	require.NoError(t, err)
	assert.Empty(t, refusal)
	assert.Equal(t, 3, v.Version)

	_, refusal, err = ask(func(s *script.Script) { s.Enabled = false }, nil, nil)
	require.NoError(t, err)
	assert.NotEmpty(t, refusal, "one that is off")

	_, _, err = ask(same, nil, nil)
	require.ErrorIs(t, err, script.ErrNotFound)
	_, _, err = ask(same, nil, errors.New("down"))
	require.ErrorContains(t, err, "down")

	_, refusal, err = current(scripthttp.Deps{Scripts: scripts{}})(t.Context(), "s1")
	require.NoError(t, err)
	assert.Equal(t, "This automation was deleted.", refusal)
}

// Nobody signed in is nobody to every page.
func TestCaller(t *testing.T) {
	var who *scripthttp.PortalIdentity
	c := caller{func(*http.Request) *scripthttp.PortalIdentity { return who }}
	assert.Empty(t, c.address(nil))
	assert.Nil(t, c.list(nil))
	assert.Nil(t, c.runs(nil))
	assert.Nil(t, c.schedules(nil))
	assert.Nil(t, c.creator(nil))
	who = &scripthttp.PortalIdentity{UserID: "u1", Email: "Dana@example.com", IsAdmin: true}
	assert.Equal(t, who.Owner(), c.address(nil))
	assert.True(t, c.list(nil).Admin && c.runs(nil).Admin && c.schedules(nil).Admin)
	assert.Equal(t, "u1", c.creator(nil).Subject)
}
