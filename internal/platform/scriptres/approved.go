package scriptres

import (
	"fmt"

	"go.starlark.net/starlark"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
)

// CapabilityRequireApproved is the member a script asks whether the version of
// a file it is about to read has been approved with (#2439).
const CapabilityRequireApproved = "platform.require_approved"

// RequireApproved is platform.require_approved(ref, approvers=[...]): the
// number of the approved version of the resource or asset ref names, which is
// the one the run reads from there on. Without an approval it does not return:
// a run stops, files the request, and waits. note writes to the run's log,
// which is where a draft that goes on regardless says so.
func RequireApproved(invoke Invoke, note func(string)) func(*starlark.Thread, *starlark.Builtin, starlark.Tuple, []starlark.Tuple) (starlark.Value, error) {
	return func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var (
			ref   string
			named *starlark.List
		)
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "ref", &ref, "approvers??", &named); err != nil {
			return nil, fmt.Errorf("in %s: %w", b.Name(), err)
		}
		payload := map[string]any{scriptsession.KeyFile: ref}
		if named != nil && named.Len() > 0 {
			approvers, err := texts(named)
			if err != nil {
				return nil, fmt.Errorf("in %s: %w", b.Name(), err)
			}
			payload[scriptsession.KeyApprovers] = approvers
		}
		out, err := invoke(b, scriptsession.ApprovalRequire, payload)
		if err != nil {
			return nil, fmt.Errorf("in %s: %w", b.Name(), err)
		}
		if line, _ := out[scriptsession.KeyNote].(string); line != "" {
			note(b.Name() + ": " + line)
		}
		switch n := out[scriptsession.KeyVersion].(type) {
		case int:
			return starlark.MakeInt(n), nil
		case int64:
			return starlark.MakeInt64(n), nil
		case float64: // an answer read back from a recording, or written in a test
			return starlark.MakeInt64(int64(n)), nil
		}
		return nil, fmt.Errorf("in %s: the answer names no version", b.Name())
	}
}

// texts is a list of strings.
func texts(list *starlark.List) ([]any, error) {
	out := make([]any, 0, list.Len())
	for v := range list.Elements() {
		s, ok := starlark.AsString(v)
		if !ok {
			return nil, fmt.Errorf("approvers are email addresses and persona names, each a string; got %s", v.Type())
		}
		out = append(out, s)
	}
	return out, nil
}
