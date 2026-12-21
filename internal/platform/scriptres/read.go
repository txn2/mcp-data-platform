package scriptres

import (
	"fmt"

	"go.starlark.net/starlark"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptfile"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
)

// CapabilityRead is the member a script reads a managed resource's bytes with
// (#2616).
const CapabilityRead = "platform.read_resource"

// Invoke issues one host call through the run's call path: the write
// barrier, the call, and the recording of its answer.
type Invoke func(b *starlark.Builtin, tool string, payload map[string]any) (map[string]any, error)

// Read is platform.read_resource(resource, version=None): the managed resource an address
// (mcp://...) or a reference (mcp:resource:<id>) names, read under the run's
// identity, as a scriptfile.File: its bytes, its text, their sha256 in hex, its content
// type, its size, its filename and its address. A resource outside what the run's
// identity may read is refused, as the platform's bucket is to every S3 tool.
// version reads one version of it in place of the newest (#2439).
func Read(invoke Invoke) func(*starlark.Thread, *starlark.Builtin, starlark.Tuple, []starlark.Tuple) (starlark.Value, error) {
	return func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var (
			ref     string
			version starlark.Value = starlark.None
		)
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "resource", &ref, "version?", &version); err != nil {
			return nil, fmt.Errorf("in %s: %w", b.Name(), err)
		}
		payload := map[string]any{"resource": ref}
		if version != starlark.None {
			n, err := starlark.AsInt32(version)
			if err != nil || n < 1 {
				return nil, fmt.Errorf("in %s: version is a version number of the file, 1 or more, or None for its newest; got %s", b.Name(), version)
			}
			payload[scriptsession.KeyVersion] = n
		}
		out, err := invoke(b, scriptsession.ResourceRead, payload)
		if err != nil {
			return nil, fmt.Errorf("in %s: %w", b.Name(), err)
		}
		file, err := scriptfile.Of(out)
		if err != nil {
			return nil, fmt.Errorf("in %s: %w", b.Name(), err)
		}
		return file, nil
	}
}
