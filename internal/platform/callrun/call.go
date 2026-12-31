package callrun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/callargs"
	"github.com/txn2/mcp-data-platform/internal/calltransform"
	"github.com/txn2/mcp-data-platform/internal/cfgmap"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/pathtemplate"
	"github.com/txn2/mcp-data-platform/internal/platform/callhandler"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// apiKind is the toolkit kind whose calls name a catalog operation.
const apiKind = "api"

// The fields several answers about a handler's run share.
const (
	fieldID     = "id"
	fieldScript = "script"
)

// BuildCall is what a handler is matched against and given for a tool call:
// its tool, connection and operation, its arguments as the caller sent them
// (a stored secret still a placeholder), its body read as the value it holds
// whether sent as an object or a string of JSON, a query in its path with
// query_params, and who calls.
func (e *Evaluator) BuildCall(ctx context.Context, pc *middleware.PlatformContext, tool string, args map[string]any) *callhandler.Call {
	c := &callhandler.Call{
		Tool: tool, Connection: pc.Connection, Operation: tool, Arguments: args,
		PathParams: map[string]string{}, Query: map[string]any{},
		User: pc.UserEmail, Persona: pc.PersonaName, Time: e.clock().UTC(),
	}
	c.Body = bodyOf(args["body"])
	if q, ok := args["query_params"].(map[string]any); ok {
		c.Query = q
	}
	if pc.ToolkitKind == apiKind {
		c.Query = withQueryInPath(c.Query, args)
	}
	if sql, ok := args["sql"].(string); ok {
		c.SQL = sql
	}
	e.applyShape(ctx, c, pc, args)
	return c
}

// withQueryInPath adds the query a call wrote after its path (#3728) to its
// query_params, so a handler that decides on a parameter reads it wherever the
// caller put it. A value from the path is text, or a list of text.
func withQueryInPath(query, args map[string]any) map[string]any {
	inPath := pathtemplate.QueryValues(pathtemplate.ReadAddress(cfgmap.String(args, "path")).Query)
	if len(inPath) == 0 {
		return query
	}
	maps.Copy(inPath, query)
	return inPath
}

// applyShape reads an api call's operation, method, path and path
// parameters onto c.
func (e *Evaluator) applyShape(ctx context.Context, c *callhandler.Call, pc *middleware.PlatformContext, args map[string]any) {
	if pc.ToolkitKind != apiKind || e.Shapes == nil {
		return
	}
	s := e.Shapes(apiKind)
	if s == nil {
		return
	}
	shape := s.CallShape(ctx, pc.Connection, args)
	c.Method, c.Path = shape.Method, shape.Path
	if shape.Operation != "" {
		c.Operation = shape.Operation
	}
	if len(shape.Params) > 0 {
		c.PathParams = shape.Params
	}
}

// bodyOf is a body as the value it holds: a string of JSON is decoded, so the
// two forms the body admits are matched and counted alike.
func bodyOf(v any) any {
	s, ok := v.(string)
	if !ok {
		return v
	}
	var decoded any
	if json.Unmarshal([]byte(s), &decoded) == nil {
		return decoded
	}
	return s
}

// kindOf is the toolkit kind a tool belongs to, as far as the test panel
// needs it: the api tools name an operation.
func kindOf(tool string) string {
	if strings.HasPrefix(tool, "api_") {
		return apiKind
	}
	return ""
}

// HeldRequest is the request manage_approval submit files for a call the
// person was told is held: the policies are asked again, without counting,
// so the request names what held it and the platform's reading of the call.
// A call no policy holds is refused: it runs as it is, or no approval would
// change that it is refused.
func (e *Evaluator) HeldRequest(ctx context.Context, held approval.HeldCall) (approval.CallRequest, error) {
	tool, args := held.Tool, held.Arguments
	connection, _ := args["connection"].(string)
	if connection == "" || tool == "" {
		return approval.CallRequest{}, errors.New("name the tool and give the call's arguments, its connection among them, as the call was made")
	}
	pc := &middleware.PlatformContext{Connection: connection, UserEmail: held.User, PersonaName: held.Persona, ToolkitKind: kindOf(tool)}
	c := e.BuildCall(ctx, pc, tool, maps.Clone(args))
	v := e.Decide(ctx, c, "", true)
	switch v.Outcome {
	case VerdictRuns:
		return approval.CallRequest{}, fmt.Errorf("this call is not held: no policy on %s asks for approval, so make the call", connection)
	case VerdictDenied:
		return approval.CallRequest{}, fmt.Errorf("this call is refused by %s (%s); an approval does not change a refusal", v.Handler, v.Reason)
	}
	return RequestFor(stored(ctx, c), v, held.Calls, held.Reason), nil
}

// Statement puts a script's application database statement through the
// handlers (scriptsession.AppDBHandlers): the policies on its connection
// decide it, without anyone to ask, so a hold refuses it naming what holds
// it; a transform covering the run refuses a statement using a column it
// protects and changes the rows it returns. A statement no handler covers
// has no transformer.
func (e *Evaluator) Statement(ctx context.Context, st callhandler.Statement) (calltransform.Transformer, error) {
	if e == nil || e.Index == nil || !e.Index.Any(st.Connection) {
		return nil, nil //nolint:nilnil // no handler on the connection: no transformer, and nothing refused
	}
	ctx, queued := withNotices(ctx)
	defer e.flush(ctx, queued)
	c := &callhandler.Call{
		Tool: st.Tool, Connection: st.Connection, Operation: st.Tool, SQL: st.SQL, User: st.User, Persona: st.Persona,
		Arguments: map[string]any{"connection": st.Connection, "sql": st.SQL}, PathParams: map[string]string{},
		Query: map[string]any{}, Time: e.clock().UTC(),
	}
	v := e.Decide(ctx, c, uuid.NewString(), false)
	switch v.Outcome {
	case VerdictDenied:
		msg := fmt.Sprintf("POLICY_DENIED: %s is refused by %s: %s", describeCall(c), v.Handler, v.Reason)
		return nil, errors.New(msg)
	case VerdictHeld:
		msg := fmt.Sprintf("APPROVAL_REQUIRED: %s; a script's statement is not asked about, so it is refused", heldMessage(c, v))
		return nil, errors.New(msg)
	}
	transforms := e.Index.Match(c, callhandler.KindTransform)
	if len(transforms) == 0 {
		return nil, nil //nolint:nilnil // no transform covers the statement: no transformer, and nothing refused
	}
	if res := e.protect(ctx, c, transforms); res != nil {
		return nil, errors.New(firstText(res))
	}
	return &transformer{e: e, call: c, transforms: transforms, record: func([]audit.HandlerRun) {}}, nil
}

// stored is c as it may be stored: c itself, and on a connection that does not
// keep what callers send (#3183) its operation, with no value the caller sent.
// A policy or a transform reads the whole call while it decides it; a request
// filed for a held call, a watch's run and a handler's failure are stored.
func stored(ctx context.Context, c *callhandler.Call) *callhandler.Call {
	call := callargs.From(ctx)
	if call == nil {
		return c
	}
	kept := *c
	kept.Arguments, kept.Path, kept.SQL = call.Args, call.Path(c.Path), ""
	kept.PathParams, kept.Query = map[string]string{}, map[string]any{}
	kept.Body = call.Args["body"]
	return &kept
}

// storedMap is CallMap of the stored call. How many items the body carried and
// whether the call writes are read from the call itself: neither is a value
// the caller sent.
func storedMap(ctx context.Context, c *callhandler.Call, h *callhandler.Handler) map[string]any {
	kept := stored(ctx, c)
	if kept == c {
		return CallMap(c, h)
	}
	kept.Items, kept.Write = callhandler.ItemCount(c.Body, h.ItemsPath), h.IsWrite(c)
	return CallMap(kept, nil)
}

// storedError is what a handler's failure is stored with. An error of a script
// given the whole call can quote it, a missing key by its name.
func storedError(ctx context.Context, err error) string {
	if call := callargs.From(ctx); call != nil {
		return call.Failure(0)
	}
	return err.Error()
}

// APIOperations is what the api gateway answers about a call on one of its
// connections, read from its arguments without sending it
// (apigateway.Toolkit).
type APIOperations interface {
	OperationKey(ctx context.Context, connection, method, path, operationID string) string
	ResolveOperationRequest(ctx context.Context, connection, operationID, spec string, pathParams map[string]string) (method, path string, ok bool)
	OperationTemplate(ctx context.Context, connection, method, path string) string
	CallPath(ctx context.Context, connection, written string) string
}

// APIShapes reads an api call's shape through the gateway (#2436): the
// catalog operation (its id, else "METHOD template", else ""), the method,
// the path with an operation_id's parameters filled in, and the path's
// parameters by name. It is what a tool-call handler is matched against and
// given, before any stored secret is filled.
type APIShapes struct{ API APIOperations }

// Shapes reads what an api call addresses (APIShapes).
type Shapes interface {
	CallShape(ctx context.Context, connection string, args map[string]any) Shape
}

// Shape is what an api call addresses: its catalog operation, method, path
// and path parameters.
type Shape struct {
	Operation, Method, Path string
	Params                  map[string]string
}

// CallShape is the call's operation, method, path and path parameters. The path
// is the one the call is sent to, read as the persona's route rules read it
// (CallPath), so a handler is not passed by another spelling of it.
func (s APIShapes) CallShape(ctx context.Context, connection string, args map[string]any) Shape {
	method := strings.ToUpper(strings.TrimSpace(cfgmap.String(args, "method")))
	path := cfgmap.String(args, "path")
	if opID := cfgmap.String(args, "operation_id"); opID != "" {
		given := cfgmap.StringMap(args, "path_params")
		if m, p, ok := s.API.ResolveOperationRequest(ctx, connection, opID, cfgmap.String(args, "spec"), given); ok {
			method, path = m, p
		}
		return Shape{Operation: s.API.OperationKey(ctx, connection, "", "", opID), Method: method, Path: s.API.CallPath(ctx, connection, path), Params: given}
	}
	path = s.API.CallPath(ctx, connection, path)
	out := Shape{Method: method, Path: path, Params: map[string]string{}}
	for _, at := range append([]string{path}, pathtemplate.Readings(path)...) {
		if out.Operation = s.API.OperationKey(ctx, connection, method, at, ""); out.Operation == "" {
			continue
		}
		if tpl := s.API.OperationTemplate(ctx, connection, method, at); tpl != "" {
			out.Params = pathtemplate.Params(tpl, at)
		}
		break
	}
	return out
}

// Persons says who would make a tested call (#3464).
type Persons interface {
	// PersonaOf is the persona a person's calls are made under now, and false
	// for an address nobody has.
	PersonaOf(ctx context.Context, email string) (persona string, known bool, err error)
	// HasPersona reports whether there is a persona of this name.
	HasPersona(ctx context.Context, name string) bool
}

// SetPersons has a tested call made under the persona its person holds. It is
// set once, before the first test.
func (e *Evaluator) SetPersons(p Persons) {
	if e != nil {
		e.persons.Store(&p)
	}
}

// Test is the test panel's answer for a call (#2436): every handler on the
// connection that would apply, in the order they run, what each would do,
// and the outcome the real call would get. The upstream is never called and
// no count or allowance is spent; a handler's own reads run.
func (e *Evaluator) Test(ctx context.Context, req callhandler.TestRequest) (map[string]any, error) {
	at, err := e.timeOf(req)
	if err != nil {
		return nil, err
	}
	persona, known, err := e.caller(ctx, req)
	if err != nil {
		return nil, err
	}
	args := maps.Clone(req.Arguments)
	if args == nil {
		args = map[string]any{}
	}
	args["connection"] = req.Connection
	pc := &middleware.PlatformContext{Connection: req.Connection, UserEmail: strings.ToLower(req.User), PersonaName: persona, ToolkitKind: kindOf(req.Tool)}
	c := e.BuildCall(ctx, pc, req.Tool, args)
	c.Time = at
	v := e.Decide(ctx, c, "", true)
	runs := runsOf(v.Runs)
	for _, r := range runs {
		r["says"] = saying(v, r)
		if id, _ := r[fieldID].(string); v.Errors[id] != "" {
			r["error"] = v.Errors[id]
		}
	}
	out := map[string]any{
		"outcome": v.Outcome, "handlers": runs, "not_applying": e.notApplying(ctx, c),
		"operation": c.Operation, "persona": persona, "person_known": known,
	}
	switch v.Outcome {
	case VerdictDenied:
		out["reason"], out["denied_by"] = v.Reason, v.Handler
	case VerdictHeld:
		out["approvers"], out["message"] = v.Approvers, heldMessage(c, v)
	case VerdictRuns:
		e.testAfter(ctx, c, req.Result, out)
	}
	return out, nil
}

// timeOf is when a tested call is made: now, unless it names a time. A call
// without a connection or a tool is refused.
func (e *Evaluator) timeOf(req callhandler.TestRequest) (time.Time, error) {
	if req.Connection == "" {
		return time.Time{}, errors.New("name the connection the call would be made on")
	}
	if req.Tool == "" {
		return time.Time{}, errors.New("name the tool the call would be made with")
	}
	if req.At == "" {
		return e.clock().UTC(), nil
	}
	at, err := time.Parse(time.RFC3339, req.At)
	if err != nil {
		return time.Time{}, fmt.Errorf("at %q is not an RFC 3339 time", req.At)
	}
	return at.UTC(), nil
}

// caller is the persona a tested call is made under: the one asked for, or the
// one its person holds. known is false for an address nobody has.
func (e *Evaluator) caller(ctx context.Context, req callhandler.TestRequest) (persona string, known bool, err error) {
	p := e.persons.Load()
	if p == nil {
		return req.Persona, true, nil
	}
	known = true
	if req.User != "" {
		if persona, known, err = (*p).PersonaOf(ctx, req.User); err != nil {
			return "", false, fmt.Errorf("reading the persona of the person: %w", err)
		}
	}
	if req.Persona == "" {
		return persona, known, nil
	}
	if !(*p).HasPersona(ctx, req.Persona) {
		return "", false, fmt.Errorf("there is no persona %q", req.Persona)
	}
	return req.Persona, known, nil
}

// saying is what one policy said of a tested call: its reason for a refusal,
// its summary for a hold.
func saying(v Verdict, run map[string]any) string {
	if v.Outcome == VerdictDenied && run[fieldScript] == v.Handler {
		return v.Reason
	}
	for _, ask := range v.Asks {
		if ask.ID == run[fieldID] {
			return ask.Summary
		}
	}
	return ""
}

// notApplying are the handlers on the call's connection that do not match
// it, each by its script, kind and operations and with why, so the test panel
// says why a handler the administrator expected did not run. One that is
// turned off is among them.
func (e *Evaluator) notApplying(ctx context.Context, c *callhandler.Call) []map[string]any {
	out := []map[string]any{}
	for _, h := range e.onConnection(ctx, c.Connection) {
		why := h.Misses(c)
		if why.Reason == "" {
			continue
		}
		row := map[string]any{
			fieldID: h.ID, "kind": h.Kind, fieldScript: e.scriptName(ctx, h), "operations": h.Operations,
			"why": why.Reason, "personas": h.Personas, "users": h.Users,
		}
		if why.Condition != nil {
			row["condition"] = why.Condition
		}
		out = append(out, row)
	}
	return out
}

// onConnection is every handler on a connection, the ones turned off too when
// the store can list them.
func (e *Evaluator) onConnection(ctx context.Context, connection string) []callhandler.Handler {
	store, ok := e.Store.(interface {
		All(ctx context.Context) ([]callhandler.Handler, error)
	})
	if !ok {
		return e.Index.On(connection)
	}
	all, err := store.All(ctx)
	if err != nil {
		slog.WarnContext(ctx, "call handlers: reading all handlers for a test failed", "error", logsan.SanitizeForLog(err.Error()))
		return e.Index.On(connection)
	}
	out := []callhandler.Handler{}
	for _, h := range all {
		if callhandler.ConnectionMatches(h.Connection, connection) {
			out = append(out, h)
		}
	}
	return out
}

// testAfter adds what the transforms and watches would do to a call that
// runs, and refuses one that uses a column a transform protects.
func (e *Evaluator) testAfter(ctx context.Context, c *callhandler.Call, result any, out map[string]any) {
	transforms := e.Index.Match(c, callhandler.KindTransform)
	if err := e.protected(ctx, c, transforms); err != nil {
		out["outcome"], out["reason"], out["protected_column"] = VerdictDenied, err.Error(), true
		return
	}
	if len(transforms) > 0 {
		out["transforms"] = len(transforms)
		if m, ok := result.(map[string]any); ok {
			got, runs, err := e.Transform(ctx, c, transforms, m, true)
			prior, _ := out["handlers"].([]map[string]any)
			out["handlers"] = append(prior, runsOf(runs)...)
			if err != nil {
				out["transform_error"] = err.Error()
			} else {
				out["result"] = got
			}
		}
	}
	if watches := e.Index.Match(c, callhandler.KindWatch); len(watches) > 0 {
		names := make([]map[string]any, len(watches))
		for i, h := range watches {
			names[i] = map[string]any{fieldID: h.ID, fieldScript: e.scriptName(ctx, h)}
		}
		out["watches"], out["watched_by"] = len(watches), names
	}
}

func runsOf(runs []audit.HandlerRun) []map[string]any {
	out := make([]map[string]any, 0, len(runs))
	for _, r := range runs {
		out = append(out, map[string]any{fieldID: r.ID, "kind": r.Kind, fieldScript: r.Script, "outcome": r.Outcome, "ms": r.MS})
	}
	return out
}
