// Package scriptbase64 is the base64 a managed script is given, as a Starlark
// module (#2944): a file read as bytes is sent on through a tool that takes
// binary content as base64. Pure, so a library has it too and a recorded run
// replays with nothing recorded for it.
package scriptbase64

import (
	"encoding/base64"
	"fmt"
	"strings"

	"go.starlark.net/starlark"
	"go.starlark.net/starlarkstruct"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptguard"
)

// Name is the global the module is bound to.
const Name = "base64"

// BytesPerStep is how much data one interpreter step pays for.
const BytesPerStep = 1024

// Module is the base64 module the engine predeclares.
var Module = &starlarkstruct.Module{Name: Name, Members: starlark.StringDict{
	"encode": starlark.NewBuiltin(Name+".encode", encode),
	"decode": starlark.NewBuiltin(Name+".decode", decode),
}}

// pay charges the steps n bytes cost and asks the run's memory budget for the
// size bytes the call is about to build, text and its copy.
func pay(thread *starlark.Thread, b *starlark.Builtin, n, size int) error {
	thread.Steps += uint64(n/BytesPerStep) + 1 // #nosec G115 -- a length, never negative
	if err := scriptguard.Reserve(thread, 2*int64(size), b.Name()); err != nil {
		return err //nolint:wrapcheck // it names the call and is read by type
	}
	return nil
}

// encode is base64.encode(data, urlsafe=False, pad=True).
func encode(thread *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var data starlark.Value
	urlsafe, pad := false, true
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "data", &data, "urlsafe?", &urlsafe, "pad?", &pad); err != nil {
		return nil, fmt.Errorf("in %s: %w", b.Name(), err)
	}
	var raw string
	switch v := data.(type) {
	case starlark.String:
		raw = string(v)
	case starlark.Bytes:
		raw = string(v)
	default:
		return nil, fmt.Errorf("in %s: data must be bytes or a string, not %s", b.Name(), data.Type())
	}
	enc := base64.StdEncoding
	if urlsafe {
		enc = base64.URLEncoding
	}
	if !pad {
		enc = enc.WithPadding(base64.NoPadding)
	}
	if err := pay(thread, b, len(raw), enc.EncodedLen(len(raw))); err != nil {
		return nil, err
	}
	return starlark.String(enc.EncodeToString([]byte(raw))), nil
}

// decode is base64.decode(text): the standard or the URL-safe alphabet, padded
// or not. Line breaks are skipped, as mail and PEM wrap base64.
func decode(thread *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var text string
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "text", &text); err != nil {
		return nil, fmt.Errorf("in %s: %w", b.Name(), err)
	}
	if err := pay(thread, b, len(text), len(text)); err != nil {
		return nil, err
	}
	urlsafe := strings.ContainsAny(text, "-_")
	if urlsafe && strings.ContainsAny(text, "+/") {
		return nil, fmt.Errorf("in %s: the text mixes the standard alphabet (+ and /) with the URL-safe one (- and _)", b.Name())
	}
	enc := base64.StdEncoding
	if urlsafe {
		enc = base64.URLEncoding
	}
	if !strings.Contains(text, "=") {
		enc = enc.WithPadding(base64.NoPadding)
	}
	out, err := enc.DecodeString(text)
	if err != nil {
		// The error names an offset, never the text.
		return nil, fmt.Errorf("in %s: the text is not valid base64: %w", b.Name(), err)
	}
	return starlark.Bytes(out), nil
}
