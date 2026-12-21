package scriptplan

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptplan/planbody"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/internal/scriptcallsite"
	"github.com/txn2/mcp-data-platform/internal/scripttoken"
	"github.com/txn2/mcp-data-platform/internal/toolwrite"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// caller is what a planned run's script calls through. A call to a tool goes
// on to the server, which asks the Pass about the ones that write; a
// statement on an application database never reaches it, so those are held
// here.
type caller struct {
	p    *Pass
	next scriptrun.Caller
}

// CallTool implements scriptrun.Caller.
func (c *caller) CallTool(ctx context.Context, name string, args map[string]any) (map[string]any, error) {
	if scriptsession.IsAppDBCall(name) {
		return c.p.database(ctx, c.next, name, args)
	}
	c.p.learn(ctx, c.next, name)
	out, err := c.next.CallTool(ctx, name, args)
	return out, c.p.finished(ctx, out, err)
}

// DeclaresReadOnly implements scriptrun.ReadOnlyDeclarer.
func (c *caller) DeclaresReadOnly(ctx context.Context, name string) (readOnly, known bool) {
	d, ok := c.next.(scriptrun.ReadOnlyDeclarer)
	if !ok {
		return false, false
	}
	return d.DeclaresReadOnly(ctx, name)
}

// learn asks once whether a tool the platform has no rule for says it only
// reads: one an MCP gateway proxies says so in its annotations.
func (p *Pass) learn(ctx context.Context, next scriptrun.Caller, name string) {
	p.mu.Lock()
	_, known := p.reads[name]
	p.mu.Unlock()
	d, ok := next.(scriptrun.ReadOnlyDeclarer)
	if known || !ok || toolwrite.Classified(name) {
		return
	}
	readOnly, _ := d.DeclaresReadOnly(ctx, name)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.reads[name] = readOnly
}

// finished settles the write a limited run was making by how it answered.
func (p *Pass) finished(ctx context.Context, out map[string]any, err error) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	e := p.pending
	p.pending = nil
	if e == nil || err != nil || !succeeded(out) {
		return err
	}
	p.sent.count(e)
	return p.mark(ctx, p.sent.at, p.sent.at)
}

// succeeded reports whether an answer says the upstream took the call: no
// status, or a 2xx.
func succeeded(out map[string]any) bool {
	status, ok := statusOf(out)
	return !ok || status >= http.StatusOK && status < http.StatusMultipleChoices
}

// statusOf is the upstream's HTTP status an answer carries.
func statusOf(out map[string]any) (int, bool) {
	for _, key := range []string{"upstream_status", keyStatus} {
		if s, ok := out[key].(float64); ok && s > 0 {
			return int(s), true
		}
	}
	return 0, false
}

// transaction is one the script has open on an application database.
type transaction struct {
	connection string
	readOnly   bool
}

// The argument names of an application database call.
const (
	argConnection  = "connection"
	argTransaction = "transaction"
)

// databaseWrite is how a call on an application database writes: a statement
// of its own, one in a transaction, or not at all.
func databaseWrite(name string, args map[string]any) (operation string, inTx bool) {
	switch name {
	case scriptsession.AppDBExecute:
		return "execute", false
	case scriptsession.AppDBBatch:
		return "batch", false
	case scriptsession.AppDBMaintain:
		return "maintain", false
	case scriptsession.AppDBTxExecute:
		return "execute", true
	case scriptsession.AppDBTxBatch:
		return "batch", true
	case scriptsession.AppDBCopyIn:
		id, _ := args[argTransaction].(string)
		return "copy_in", id != ""
	}
	return "", false
}

// database makes or holds one call on an application database.
func (p *Pass) database(ctx context.Context, next scriptrun.Caller, name string, args map[string]any) (map[string]any, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch name {
	case scriptsession.AppDBBegin:
		return p.beginTx(ctx, next, args)
	case scriptsession.AppDBCommit, scriptsession.AppDBRollback:
		return p.endTx(ctx, next, name, args)
	}
	operation, inTx := databaseWrite(name, args)
	if operation == "" || p.mode == sending {
		return next.CallTool(ctx, name, args)
	}
	e, err := p.statement(name, operation, args)
	if err != nil {
		return nil, err
	}
	switch p.mode {
	case holding:
		return p.holdStatement(ctx, next, e, args, inTx)
	case limited:
		return p.limitStatement(ctx, next, e, args, inTx)
	}
	out, err := next.CallTool(ctx, name, args)
	if err == nil {
		p.made++
	}
	return out, err
}

// statement is a database call as the plan records it.
func (p *Pass) statement(name, operation string, args map[string]any) (planbody.Effect, error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return planbody.Effect{}, fmt.Errorf("recording %s: %w", operation, err)
	}
	connection, _ := args[argConnection].(string)
	if id, _ := args[argTransaction].(string); id != "" {
		connection = p.txs[id].connection
	}
	items := 1
	for _, key := range []string{"rows", "statements"} {
		if list, ok := args[key].([]any); ok {
			items = len(list)
		}
	}
	return planbody.Effect{Kind: planbody.KindDatabase, Tool: name, Operation: operation, Connection: connection, Items: items, Args: raw}, nil
}

// holdStatement records a database write. In a run that is only measured one in
// a transaction is made, and its transaction rolled back, so what the script
// reads after it is what it wrote.
func (p *Pass) holdStatement(ctx context.Context, next scriptrun.Caller, e planbody.Effect, args map[string]any, inTx bool) (map[string]any, error) {
	resource, _ := args["resource"].(string)
	if !p.measuring() && (inTx || resource != "") {
		return nil, p.refuse("a planned run cannot hold " + e.Operation + " inside a transaction, or from a file")
	}
	p.keep(e, true)
	if inTx {
		return next.CallTool(ctx, e.Tool, args)
	}
	return plannedStatement(e.Tool, args), nil
}

// limitStatement makes a database write of a limited run, or holds it.
func (p *Pass) limitStatement(ctx context.Context, next scriptrun.Caller, e planbody.Effect, args map[string]any, inTx bool) (map[string]any, error) {
	if !p.admits(&e) {
		if msg := p.stop(true); msg != "" {
			return nil, errors.New(msg)
		}
		return p.holdStatement(ctx, next, e, args, inTx)
	}
	if err := p.begin(ctx, &e); err != nil {
		return nil, err
	}
	p.pending = nil
	out, err := next.CallTool(ctx, e.Tool, args)
	if err != nil {
		return out, err
	}
	return out, p.mark(ctx, p.sent.at, p.sent.at)
}

// beginTx opens a transaction. One that may write cannot be held a statement
// at a time, so a run held from partway refuses it.
func (p *Pass) beginTx(ctx context.Context, next scriptrun.Caller, args map[string]any) (map[string]any, error) {
	readOnly, _ := args["read_only"].(bool)
	if p.mode == holding && !p.measuring() && !readOnly {
		return nil, p.refuse("a planned run cannot open a transaction that may write; open it with read_only = True if it only reads")
	}
	out, err := next.CallTool(ctx, scriptsession.AppDBBegin, args)
	if id, ok := out[argTransaction].(string); ok && err == nil {
		connection, _ := args[argConnection].(string)
		p.txs[id] = transaction{connection: connection, readOnly: readOnly}
	}
	return out, err
}

// endTx ends a transaction. A held run's commit rolls back, answered as the
// commit it stands for.
func (p *Pass) endTx(ctx context.Context, next scriptrun.Caller, name string, args map[string]any) (map[string]any, error) {
	id, _ := args[argTransaction].(string)
	tx := p.txs[id]
	delete(p.txs, id)
	if name != scriptsession.AppDBCommit || p.mode != holding || tx.readOnly {
		return next.CallTool(ctx, name, args)
	}
	out, err := next.CallTool(ctx, scriptsession.AppDBRollback, args)
	if err != nil {
		return nil, err
	}
	if !p.measuring() {
		return nil, p.refuse("a planned run cannot commit a transaction it opened before its writes were held")
	}
	out["committed"] = true
	return out, nil
}

// openWrites says that a transaction that may have written is open, "" when
// none is: what it wrote cannot wait with the plan.
func (p *Pass) openWrites() string {
	for _, tx := range p.txs {
		if !tx.readOnly {
			return "a transaction is open on " + tx.connection + ", and what it holds cannot wait with the rest of the run's plan"
		}
	}
	return ""
}

// refuse says why a write cannot be held, and what to set. A script that has
// set it already ran past what was approved, and is told that instead.
func (p *Pass) refuse(msg string) error {
	if p.whole {
		return errors.New("the run reached what was approved, and what is left cannot wait for another approval: " + msg)
	}
	return errors.New(msg + ". " + planbody.HintAnswers)
}

// secrets is what a planned run's platform.secret_put and secret_delete go
// through. A plan never holds a secret: a run that is measured answers as if
// it had stored one, and any other that is held refuses to.
type secrets struct {
	p    *Pass
	next scripttoken.Caller
}

// CallTool implements scripttoken.Caller.
func (s *secrets) CallTool(ctx context.Context, name string, args map[string]any) (map[string]any, error) {
	if name != scripttoken.CapabilitySecretPut && name != scripttoken.CapabilitySecretDelete {
		return s.next.CallTool(ctx, name, args)
	}
	s.p.mu.Lock()
	defer s.p.mu.Unlock()
	e := planbody.Effect{Kind: planbody.KindOther, Operation: strings.TrimPrefix(name, platformPrefix), Items: 1}
	if s.p.mode == limited {
		if err := s.under(ctx, &e); err != nil {
			return nil, err
		}
	}
	if s.p.mode == holding {
		return s.hold(ctx, e, args)
	}
	out, err := s.next.CallTool(ctx, name, args)
	if err != nil {
		return nil, err
	}
	if s.p.mode == limited {
		return out, s.p.mark(ctx, s.p.sent.at, s.p.sent.at)
	}
	s.p.made++
	return out, nil
}

// under counts a secret change a limited run is about to make, or turns the
// run to holding at it.
func (s *secrets) under(ctx context.Context, e *planbody.Effect) error {
	if !s.p.admits(e) {
		if msg := s.p.stop(true); msg != "" {
			return errors.New(msg)
		}
		return nil
	}
	defer func() { s.p.pending = nil }()
	return s.p.begin(ctx, e)
}

const platformPrefix = "platform."

// hold answers a secret call that is not made, under the name the application's
// secret has.
func (s *secrets) hold(ctx context.Context, e planbody.Effect, args map[string]any) (map[string]any, error) {
	if !s.p.measuring() {
		return nil, s.p.refuse("a planned run cannot change a stored secret: a plan keeps none")
	}
	asked := map[string]any{}
	for _, key := range []string{"name", "for_person"} {
		if v, ok := args[key]; ok {
			asked[key] = v
		}
	}
	out, err := s.next.CallTool(ctx, scripttoken.CapabilitySecretExists, asked)
	if err != nil {
		return nil, err
	}
	s.p.keep(e, true)
	exists, _ := out["exists"].(bool)
	return map[string]any{
		"name": out["name"], "for_person": out["for_person"], "set": true, "deleted": exists, keyPlanned: true,
	}, nil
}

// exporter is what a planned run's files are written through.
type exporter struct {
	p    *Pass
	next scriptrun.Exporter
}

// Export implements scriptrun.Exporter.
func (x *exporter) Export(ctx context.Context, req scriptrun.ExportRequest) (*scriptrun.ExportResult, error) {
	hold := func() (planbody.Effect, error) { return planbody.FileOf(req) }
	delivered := !req.Destination.IsPortal() && !req.Destination.IsResource()
	return x.p.file(ctx, delivered, hold, func() (*scriptrun.ExportResult, error) { return x.next.Export(ctx, req) })
}

// PublishData implements scriptrun.Exporter.
func (x *exporter) PublishData(ctx context.Context, req scriptrun.PublishRequest) (*scriptrun.ExportResult, error) {
	hold := func() (planbody.Effect, error) { return planbody.RefreshOf(req) }
	return x.p.file(ctx, false, hold, func() (*scriptrun.ExportResult, error) { return x.next.PublishData(ctx, req) })
}

// RecordToolOutput implements scriptrun.ToolOutputRecorder.
func (x *exporter) RecordToolOutput(ctx context.Context, out script.RunOutput) {
	if rec, ok := x.next.(scriptrun.ToolOutputRecorder); ok {
		rec.RecordToolOutput(ctx, out)
	}
}

// file writes one file of the run, or holds it. One delivered to a bucket is
// tried either way: its delivery is a call, which asks the bucket's policies,
// and a run that is held is refused it there.
func (p *Pass) file(ctx context.Context, delivered bool, hold func() (planbody.Effect, error), write func() (*scriptrun.ExportResult, error)) (*scriptrun.ExportResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.mode == limited {
		if err := p.fileUnder(ctx, hold); err != nil {
			return nil, err
		}
	}
	if p.mode == holding {
		return p.fileHeld(ctx, delivered, hold, write)
	}
	out, err := p.writeFile(write)
	if d := p.delivery; d != nil {
		p.delivery = nil
		return p.holdFile(ctx, hold, d)
	}
	if err != nil {
		return nil, err
	}
	if p.mode == limited {
		return out, p.mark(ctx, p.sent.at, p.sent.at)
	}
	p.made++
	return out, nil
}

// fileUnder counts a file a limited run is about to write, or stops the run
// at it.
func (p *Pass) fileUnder(ctx context.Context, hold func() (planbody.Effect, error)) error {
	e, err := hold()
	if err != nil {
		return err
	}
	if !p.admits(&e) {
		if msg := p.stop(true); msg != "" {
			return errors.New(msg)
		}
		return nil
	}
	defer func() { p.pending = nil }()
	return p.begin(ctx, &e)
}

// fileHeld holds a file, once the policies on its delivery have been asked.
func (p *Pass) fileHeld(ctx context.Context, delivered bool, hold func() (planbody.Effect, error), write func() (*scriptrun.ExportResult, error)) (*scriptrun.ExportResult, error) {
	d := &delivery{kept: true}
	if delivered {
		if _, err := p.writeFile(write); p.delivery == nil {
			return nil, err
		}
		d, p.delivery = p.delivery, nil
	}
	return p.holdFile(ctx, hold, d)
}

// writeFile writes a file with p unlocked: delivering one to a bucket is a
// call of the run's own, which asks p about itself.
func (p *Pass) writeFile(write func() (*scriptrun.ExportResult, error)) (*scriptrun.ExportResult, error) {
	p.writing = true
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		p.writing = false
	}()
	return write()
}

// holdFile records a file and names it by a token until it is written, with
// what its delivery's policies said.
func (p *Pass) holdFile(ctx context.Context, hold func() (planbody.Effect, error), d *delivery) (*scriptrun.ExportResult, error) {
	e, err := hold()
	if err != nil {
		return nil, err
	}
	o := e.Output
	o.Token = p.tokens() + strconv.Itoa(len(p.effects)+1)
	e.Site, e.Runs, e.Forget = scriptcallsite.From(ctx), d.said.Runs, d.forget
	p.keep(e, d.kept)
	return o.Placeholder(), nil
}
