package scriptres

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
)

// asked is one host call a member made, answered by answer.
type asked struct {
	tool    string
	payload map[string]any
	answer  map[string]any
	err     error
}

func (a *asked) invoke(_ *starlark.Builtin, tool string, payload map[string]any) (map[string]any, error) {
	a.tool, a.payload = tool, payload
	return a.answer, a.err
}

func list(texts ...starlark.Value) *starlark.List { return starlark.NewList(texts) }

// TestRequireApproved is platform.require_approved as a script calls it
// (#2439): the question it asks and the version number it hands back.
func TestRequireApproved(t *testing.T) {
	var log []string
	call := func(a *asked, args starlark.Tuple, kwargs ...starlark.Tuple) (starlark.Value, error) {
		b := starlark.NewBuiltin(CapabilityRequireApproved, RequireApproved(a.invoke, func(s string) { log = append(log, s) }))
		return starlark.Call(&starlark.Thread{}, b, args, kwargs)
	}
	ref := starlark.Tuple{starlark.String("mcp:resource:r1")}
	approvers := func(v starlark.Value) starlark.Tuple { return starlark.Tuple{starlark.String("approvers"), v} }

	a := &asked{answer: map[string]any{scriptsession.KeyVersion: 7}}
	got, err := call(a, ref, approvers(list(starlark.String("dana@example.com"), starlark.String("operations"))))
	require.NoError(t, err)
	assert.Equal(t, starlark.MakeInt(7), got)
	assert.Equal(t, scriptsession.ApprovalRequire, a.tool)
	assert.Equal(t, map[string]any{scriptsession.KeyFile: "mcp:resource:r1", scriptsession.KeyApprovers: []any{"dana@example.com", "operations"}}, a.payload)
	assert.Empty(t, log)

	for _, none := range []starlark.Value{starlark.None, list()} {
		_, err = call(a, ref, approvers(none))
		require.NoError(t, err)
		assert.Equal(t, map[string]any{scriptsession.KeyFile: "mcp:resource:r1"}, a.payload, "naming nobody leaves it to the handler")
	}
	for name, version := range map[string]any{"int64": int64(7), "a recording's number": 7.0} {
		got, err = call(&asked{answer: map[string]any{scriptsession.KeyVersion: version}}, ref)
		require.NoError(t, err, name)
		assert.Equal(t, starlark.MakeInt(7), got, name)
	}

	_, err = call(&asked{answer: map[string]any{scriptsession.KeyVersion: 7, scriptsession.KeyNote: "a saved run would stop here"}}, ref)
	require.NoError(t, err)
	assert.Equal(t, []string{"platform.require_approved: a saved run would stop here"}, log)

	_, err = call(a, nil)
	require.ErrorContains(t, err, "in platform.require_approved")
	_, err = call(a, ref, approvers(list(starlark.MakeInt(4))))
	require.ErrorContains(t, err, "each a string; got int")
	_, err = call(&asked{answer: map[string]any{}}, ref)
	require.ErrorContains(t, err, "names no version")
	stopped := errors.New("the run waits")
	_, err = call(&asked{err: stopped}, ref)
	require.ErrorIs(t, err, stopped, "what stops the run is read from the error")
}

// TestRead_AVersion reads one version of a file (#2439).
func TestRead_AVersion(t *testing.T) {
	a := &asked{answer: map[string]any{"uri": "mcp://x/a.csv", "content": "eA==", "size": 1}}
	b := starlark.NewBuiltin(CapabilityRead, Read(a.invoke))
	ref := starlark.Tuple{starlark.String("mcp:resource:r1")}
	read := func(v starlark.Value) error {
		if _, err := starlark.Call(&starlark.Thread{}, b, ref, []starlark.Tuple{{starlark.String("version"), v}}); err != nil {
			return fmt.Errorf("reading version %s: %w", v, err)
		}
		return nil
	}
	require.NoError(t, read(starlark.MakeInt(6)))
	assert.Equal(t, map[string]any{"resource": "mcp:resource:r1", scriptsession.KeyVersion: 6}, a.payload)
	require.NoError(t, read(starlark.None))
	assert.Equal(t, map[string]any{"resource": "mcp:resource:r1"}, a.payload)
	for _, bad := range []starlark.Value{starlark.MakeInt(0), starlark.MakeInt(-1), starlark.String("6")} {
		require.ErrorContains(t, read(bad), "version is a version number of the file", bad.String())
	}
}
