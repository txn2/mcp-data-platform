// Package scriptscan is platform.scan (#3032): a script asks the deployment's
// file scanner whether a file is infected.
//
// The answer is a verdict, the signature an infected file matched, and why a
// scan ended in an error. A scan never fails the script: whatever kept it from
// a verdict is the verdict error, so a script that takes only "clean" refuses
// everything else.
//
// A recording keeps which file was scanned by its size and sha256, or by the
// resource's reference, and never its bytes.
package scriptscan

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.starlark.net/starlark"

	"github.com/txn2/mcp-data-platform/internal/filescan"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/internal/platform/starlarkconv"
)

// Capability is the member's name.
const Capability = "platform.scan"

// The keys of an answer, and of the call as a recording keeps it.
const (
	keyVerdict   = "verdict"
	keySignature = "signature"
	keyMessage   = "message"
	keyResource  = "resource"
	keyContent   = "content"
)

// Scanner scans a file. *filescan.Scanner is one.
type Scanner interface {
	Scan(ctx context.Context, source string, data []byte) filescan.Result
}

// Caller makes one call of the run's: to the platform in a run, to the
// recording or a declared answer in a test.
type Caller interface {
	CallTool(ctx context.Context, name string, args map[string]any) (map[string]any, error)
}

// Host is the member as a run binds it.
type Host struct {
	// Ctx is the run's context.
	Ctx context.Context //nolint:containedctx // the run's lifetime, which the member reads
	// Testing is a test or a replay: the answer is Calls'.
	Testing bool
	// Calls answers a test's scan, and reads a resource as the run in a run.
	Calls Caller
	// Scanner scans a run's files; nil is a deployment with no scanner set.
	Scanner Scanner
	// Record records a run's scan and its answer, nil when nothing records.
	Record func(tool string, args, out map[string]any, err error)
}

// Scan is platform.scan(content) and platform.scan(resource=ref): a dict of
// verdict, signature and message.
func (h Host) Scan(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var (
		content  starlark.Value
		resource string
	)
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "content?", &content, "resource?", &resource); err != nil {
		return nil, inMember(b, err)
	}
	resource = strings.TrimSpace(resource)
	if content == starlark.None {
		content = nil
	}
	if (content == nil) == (resource == "") {
		return nil, fmt.Errorf("in %s: pass the file's content, or resource= with a managed resource's reference, and not both", b.Name())
	}
	data, err := contentBytes(content)
	if err != nil {
		return nil, inMember(b, err)
	}
	out, err := h.answer(resource, data)
	if err != nil {
		return nil, inMember(b, err)
	}
	v, err := starlarkconv.ResultToStarlark(out)
	if err != nil {
		return nil, inMember(b, err)
	}
	return v, nil
}

// inMember names the member a failure is of.
func inMember(b *starlark.Builtin, err error) error { return fmt.Errorf("in %s: %w", b.Name(), err) }

// contentBytes is the file a script passed: bytes, such as a request's body or
// a base64 value decoded, or text.
func contentBytes(v starlark.Value) ([]byte, error) {
	switch t := v.(type) {
	case nil:
		return nil, nil
	case starlark.Bytes:
		return []byte(t), nil
	case starlark.String:
		return []byte(t), nil
	}
	return nil, fmt.Errorf("content is a file's bytes or text, not a %s", v.Type())
}

// answer is the scan's answer: the recording's in a test, the scanner's in a
// run.
func (h Host) answer(resource string, data []byte) (map[string]any, error) {
	kept := recorded(resource, data)
	if h.Testing {
		if h.Calls == nil {
			return nil, errors.New("this test has no answer to give it")
		}
		out, err := h.Calls.CallTool(h.Ctx, Capability, kept)
		if err != nil {
			return nil, err //nolint:wrapcheck // the recording's answer, named by the binding
		}
		return declared(out)
	}
	out := answerOf(h.verdict(resource, data))
	if h.Record != nil {
		h.Record(Capability, kept, out, nil)
	}
	return out, nil
}

// verdict reads the resource when one is named, as the run, and scans. A resource
// that cannot be read is not clean: it is the verdict error.
func (h Host) verdict(resource string, data []byte) filescan.Result {
	if resource != "" {
		read, err := h.read(resource)
		if err != nil {
			return filescan.Result{Verdict: filescan.VerdictError, Message: err.Error()}
		}
		data = read
	}
	if h.Scanner == nil {
		return (*filescan.Scanner)(nil).Scan(h.Ctx, filescan.SourceScript, data)
	}
	return h.Scanner.Scan(h.Ctx, filescan.SourceScript, data)
}

// read is a managed resource's bytes, read the way platform.read_resource
// reads them and kept out of the recording.
func (h Host) read(resource string) ([]byte, error) {
	if h.Calls == nil {
		return nil, errors.New("resources cannot be read here")
	}
	out, err := h.Calls.CallTool(h.Ctx, scriptsession.ResourceRead, map[string]any{keyResource: resource})
	if err != nil {
		return nil, err //nolint:wrapcheck // the read names the resource
	}
	encoded, ok := out[keyContent].(string)
	if !ok {
		return nil, errors.New("the resource's content could not be read")
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, errors.New("the resource's content could not be read")
	}
	return data, nil
}

// recorded is a scan's arguments as a recording keeps them and a test's
// declared answer matches them.
func recorded(resource string, data []byte) map[string]any {
	if resource != "" {
		return map[string]any{keyResource: resource}
	}
	sum := sha256.Sum256(data)
	return map[string]any{"size": len(data), "sha256": hex.EncodeToString(sum[:])}
}

func answerOf(r filescan.Result) map[string]any {
	return map[string]any{keyVerdict: r.Verdict, keySignature: r.Signature, keyMessage: r.Message}
}

// verdicts is every verdict a scan answers.
var verdicts = []string{filescan.VerdictClean, filescan.VerdictInfected, filescan.VerdictError} //nolint:gochecknoglobals // a closed set

// declared is the answer a test gave, with the keys it left out empty. One no
// scan gives is refused, so a test cannot pass on it.
func declared(out map[string]any) (map[string]any, error) {
	verdict, _ := out[keyVerdict].(string)
	if !slices.Contains(verdicts, verdict) {
		return nil, fmt.Errorf("the answer declared for it has no verdict of %s", strings.Join(verdicts, ", "))
	}
	signature, _ := out[keySignature].(string)
	message, _ := out[keyMessage].(string)
	return answerOf(filescan.Result{Verdict: verdict, Signature: signature, Message: message}), nil
}
