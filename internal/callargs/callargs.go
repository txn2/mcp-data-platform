// Package callargs decides what the platform keeps of a call's arguments on an
// API connection whose keep_call_arguments is off (#3183), and is the one
// place that decides it. Everything that stores, logs or traces a call reads
// the decision made here: the audit row, the call record and its search index,
// a script run's recording and its stored error, a call held for approval or
// handed to a watch, an export's provenance, a call task, the spans and the
// server log.
//
// What is kept is an allowlist. The connection, the method and the catalog
// operation (its id and path template) are kept because the catalog declares
// them and no caller wrote them; the path's values, the query, the headers and
// the body are replaced with Marker, and an argument this package does not
// know is left out, its name included. When the setting cannot be read (a
// connection nobody serves, a deployment with no gateway wired) the arguments
// are not kept.
package callargs

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/cfgmap"
	"github.com/txn2/mcp-data-platform/internal/pathtemplate"
)

// Marker stands where an argument's value was not kept. It is the marker every
// other redaction in an audit row uses.
const Marker = "[REDACTED]"

// The tools that send a call to an API connection.
const (
	toolInvoke = "api_invoke_endpoint"
	toolExport = "api_export"
)

// The arguments those tools take, and the two a tool carrying another tool's
// call takes.
const (
	argConnection  = "connection"
	argOperationID = "operation_id"
	argSpec        = "spec"
	argMethod      = "method"
	argPath        = "path"
	argQuery       = "query_params"
	argTool        = "tool"
	argArguments   = "arguments"
	// argResult is a result handler_test is given for a transform to change.
	argResult = "result"
)

// withheldArgs are the arguments a caller's data travels in: each one sent is
// recorded as Marker.
var withheldArgs = []string{
	"path_params", argQuery, "headers", "body", "body_ref", "host", "select", "find", "pattern", "paginate", "decode",
}

// settingArgs say how the call is made. A number or a bool is kept; anything
// else sent there is not one, and is recorded as Marker.
var settingArgs = []string{
	"timeout_seconds", "async", "create_public_link", "on_truncation", "expect_rows", "expect_min_rows",
}

// exportArgs name what an export writes. They reach the asset or resource the
// export leaves behind, never the upstream.
var exportArgs = []string{"name", "description", "tags", "resource", "idempotency_key"}

// Target is what a gateway knows of a call from its own catalog.
type Target struct {
	// Keeps is the connection's keep_call_arguments; Served is false for a
	// connection the gateway does not serve, whose setting nobody can read.
	Keeps, Served bool
	// OperationID, Spec, Method and Template are the catalog's, empty for a
	// call no operation matches. Method is set whenever the gateway supports
	// the one the call named.
	OperationID, Spec, Method, Template string
}

// Address is how a call names what it calls.
type Address struct {
	Connection, OperationID, Spec, Method, Path string
}

// Gateway answers for the API connections it serves (apigateway.Toolkit).
type Gateway interface {
	CallTarget(ctx context.Context, a Address) Target
}

// Policy answers what is kept of one tool call: nil when its arguments are
// kept as they were sent. A nil Policy can read no connection's setting, so it
// keeps no API call's arguments.
type Policy func(ctx context.Context, tool string, args map[string]any) *Call

// New is the policy over the gateways list answers with, which is read on
// every call: connections are added and changed while the platform runs.
func New(list func() []Gateway) Policy {
	return func(ctx context.Context, tool string, args map[string]any) *Call {
		return of(ctx, list(), tool, args)
	}
}

// Among is the policy over the gateways among a registry's toolkits, read on
// every call. Over no registry it keeps no API call's arguments.
func Among[T any, R interface{ All() []T }](registry R) Policy {
	if any(registry) == nil {
		return nil
	}
	return New(func() []Gateway {
		var out []Gateway
		for _, tk := range registry.All() {
			if g, ok := any(tk).(Gateway); ok {
				out = append(out, g)
			}
		}
		return out
	})
}

// Of is the policy's answer for one call.
func (p Policy) Of(ctx context.Context, tool string, args map[string]any) *Call {
	if p == nil {
		return of(ctx, nil, tool, args)
	}
	return p(ctx, tool, args)
}

// Call is one call whose arguments are not kept.
type Call struct {
	// Connection is the API connection the call is on.
	Connection string
	// Operation is the catalog operation it addresses: its id, else
	// "METHOD template", else the method alone, else "".
	Operation string
	// Args is what is kept of the API call's arguments.
	Args map[string]any
	// Row is what is kept of the arguments of the tool that was called: Args,
	// or for a tool carrying an API call in its arguments (manage_approval's
	// submit, a handler's test) those arguments with Args in its place.
	Row map[string]any
}

// of decides for an API call, or for a call carrying one.
func of(ctx context.Context, gateways []Gateway, tool string, args map[string]any) *Call {
	if len(args) == 0 {
		return nil // it sent nothing, and a record of it says so
	}
	if Sends(tool) {
		c := decide(ctx, gateways, tool, args)
		if c != nil {
			c.Row = c.Args
		}
		return c
	}
	if held := cfgmap.String(args, argTool); Sends(held) {
		return carrying(ctx, gateways, held, args)
	}
	return nil
}

// carrying decides for a call to a tool that carries one of held, an API tool,
// in its arguments.
func carrying(ctx context.Context, gateways []Gateway, held string, args map[string]any) *Call {
	if args[argArguments] == nil {
		return nil
	}
	nested := nestedCall(args)
	c := decide(ctx, gateways, held, nested)
	if c == nil {
		return nil
	}
	c.Row = maps.Clone(args)
	c.Row[argArguments] = c.Args
	if sent(args[argResult]) {
		c.Row[argResult] = Marker
	}
	return c
}

// nestedCall is the arguments of the call args carries.
func nestedCall(args map[string]any) map[string]any {
	nested, _ := args[argArguments].(map[string]any)
	if text, ok := args[argArguments].(string); ok {
		// A client may send the object as a string of JSON.
		_ = json.Unmarshal([]byte(text), &nested)
	}
	if outer := cfgmap.String(args, argConnection); outer != "" && cfgmap.String(nested, argConnection) == "" {
		// manage_script's handler_test names the connection beside the call.
		nested = maps.Clone(nested)
		if nested == nil {
			nested = map[string]any{}
		}
		nested[argConnection] = outer
	}
	return nested
}

// Sends reports whether a tool sends a call to an API connection.
func Sends(tool string) bool { return tool == toolInvoke || tool == toolExport }

// Unreadable is a call whose arguments are not a JSON object: there is no
// connection to ask, so nothing of them is kept.
func Unreadable() *Call { return &Call{Args: map[string]any{}, Row: map[string]any{}} }

// decide is nil for a call on a connection that keeps its arguments.
func decide(ctx context.Context, gateways []Gateway, tool string, args map[string]any) *Call {
	a := Address{
		Connection: cfgmap.String(args, argConnection), OperationID: cfgmap.String(args, argOperationID),
		Spec: cfgmap.String(args, argSpec), Method: cfgmap.String(args, argMethod), Path: cfgmap.String(args, argPath),
	}
	var t Target
	for _, g := range gateways {
		if t = g.CallTarget(ctx, a); t.Served {
			break
		}
	}
	if t.Served && t.Keeps {
		return nil
	}
	return &Call{Connection: a.Connection, Operation: operation(t), Args: recorded(tool, t, a, args)}
}

// operation names what the call addressed.
func operation(t Target) string {
	if t.OperationID != "" {
		return t.OperationID
	}
	return strings.TrimSpace(t.Method + " " + t.Template)
}

// recorded is what is kept of args.
func recorded(tool string, t Target, a Address, args map[string]any) map[string]any {
	out := map[string]any{}
	if a.Connection != "" {
		out[argConnection] = a.Connection
	}
	keep := func(key, sent, known string) {
		switch {
		case known != "":
			out[key] = known
		case sent != "":
			out[key] = Marker
		}
	}
	keep(argOperationID, a.OperationID, t.OperationID)
	keep(argSpec, a.Spec, t.Spec)
	keep(argMethod, a.Method, t.Method)
	keep(argPath, a.Path, t.Template)
	if strings.Contains(a.Path, "?") {
		out[argQuery] = Marker
	}
	for _, k := range withheldArgs {
		if sent(args[k]) {
			out[k] = Marker
		}
	}
	for _, k := range settingArgs {
		if v := args[k]; sent(v) {
			out[k] = setting(v)
		}
	}
	if tool == toolExport {
		copyArgs(out, args, exportArgs)
	}
	return out
}

// copyArgs keeps the arguments named as they were sent.
func copyArgs(out, args map[string]any, names []string) {
	for _, k := range names {
		if v, ok := args[k]; ok {
			out[k] = v
		}
	}
}

// setting is a number or a bool as it was sent, and Marker for anything else.
func setting(v any) any {
	switch v.(type) {
	case bool, int, int64, float64, json.Number:
		return v
	}
	return Marker
}

// sent reports whether an argument carries anything: an empty object, list or
// string sent nothing, and a record of one says so by leaving it out.
func sent(v any) bool {
	switch v := v.(type) {
	case nil:
		return false
	case string:
		return v != ""
	case map[string]any:
		return len(v) > 0
	case []any:
		return len(v) > 0
	}
	return true
}

// statusRefused is the lowest HTTP status that is a failure.
const statusRefused = 400

// Failure is what is stored of a failed call in place of its message, which
// can repeat what was sent. status is the upstream's, 0 when it did not
// answer.
func (*Call) Failure(status int) string {
	if status >= statusRefused {
		return fmt.Sprintf("The upstream answered %d. Its message is not kept, because it can repeat what was sent.", status)
	}
	return "The call failed. Its message is not kept, because it can repeat what was sent."
}

// Answer is what a recording keeps of the call's answer. One the upstream
// refused is its status alone; a successful one is kept, since a replay
// answers with it, without the parts of it that repeat the request.
func (c *Call) Answer(out map[string]any) map[string]any {
	if out == nil {
		return nil
	}
	if status := Status(out); status >= statusRefused {
		kept := map[string]any{"error": c.Failure(status)}
		for _, k := range []string{"status", "upstream_status", "duration_ms", "retryable", "retry_after_seconds"} {
			if v, ok := out[k]; ok {
				kept[k] = v
			}
		}
		return kept
	}
	kept := maps.Clone(out)
	for _, k := range []string{"resolved_path", "export_arguments", "next_arguments"} {
		delete(kept, k)
	}
	return kept
}

// Status is the HTTP status an API tool's answer carries, 0 for none.
func Status(out map[string]any) int {
	for _, k := range []string{"upstream_status", "status"} {
		switch n := out[k].(type) {
		case float64:
			return int(n)
		case int64:
			return int(n)
		case int:
			return n
		}
	}
	return 0
}

// Matches reports whether a call with args, as a script writes them,
// addresses what the recorded call kept does: the same connection and the
// same operation. It is how a replay finds a call whose arguments were not
// kept, with no gateway to ask.
func Matches(kept, args map[string]any) bool {
	if cfgmap.String(kept, argConnection) != cfgmap.String(args, argConnection) {
		return false
	}
	if id := cfgmap.String(args, argOperationID); id != "" {
		known := cfgmap.String(kept, argOperationID)
		return known == id || known == Marker
	}
	if !strings.EqualFold(strings.TrimSpace(cfgmap.String(args, argMethod)), cfgmap.String(kept, argMethod)) {
		return false
	}
	template := cfgmap.String(kept, argPath)
	path := pathtemplate.StripQuery(cfgmap.String(args, argPath))
	if u, err := url.Parse(path); err == nil && u.Host != "" {
		path = u.EscapedPath()
	}
	if template == Marker || template == "" {
		return true
	}
	return path == template || pathtemplate.Match(path, template)
}

type ctxKey struct{}

// With marks ctx with a call whose arguments are not kept.
func With(ctx context.Context, c *Call) context.Context { return context.WithValue(ctx, ctxKey{}, c) }

// From is the call ctx marks, nil when its arguments are kept.
func From(ctx context.Context) *Call {
	c, _ := ctx.Value(ctxKey{}).(*Call)
	return c
}

// Path is how a log line or a stored sentence may name the path of the call
// ctx carries: the path itself when its arguments are kept, and otherwise the
// operation's template, or Marker when no operation matched.
func Path(ctx context.Context, path string) string { return From(ctx).Path(path) }

// Path is Path for a call already read from its context; a nil Call keeps it.
func (c *Call) Path(path string) string {
	if c == nil {
		return path
	}
	if template := cfgmap.String(c.Args, argPath); template != "" {
		return template
	}
	return Marker
}
