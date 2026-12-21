package scriptplan

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptplan/planbody"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/scriptcallsite"
	"github.com/txn2/mcp-data-platform/internal/storedfile"
)

// The recorded effects are sent by a script of the platform's own, so each is
// paced, waited for and stopped as any script's call is. toolSend makes one,
// and toolCheck fails the run when its last answer was not a success.
const (
	toolSend  = "plan_send"
	toolCheck = "plan_check"

	senderSource = `def main():
    for n in range(run.params["first"], run.params["last"] + 1):
        platform.call("` + toolSend + `", {"n": n})
        platform.call("` + toolCheck + `", {"n": n})
`
)

// sendState is how far a run has got through what it is to send.
type sendState struct {
	// at counts the effects begun, and calls those to connections that were
	// taken, with the items they carried.
	at, calls, items int
	// stopped is a policy the approval did not answer holding the next one.
	stopped bool
	// failure is what went wrong with the last.
	failure string
	// reason is the call it stopped at and why, for the request.
	reason  string
	names   planbody.Names
	exports []scriptrun.ExportRecord
}

// count counts e as sent when it was a call to a connection.
func (s *sendState) count(e *planbody.Effect) {
	if e.Kind == planbody.KindCall {
		s.calls++
		s.items += e.Items
	}
}

// sender answers the sending script's two calls.
type sender struct {
	p    *Pass
	last map[string]any
}

// CallTool implements scriptrun.Caller.
func (s *sender) CallTool(ctx context.Context, name string, args map[string]any) (map[string]any, error) {
	n, ok := args["n"].(int64)
	if !ok || n < 1 || int(n) > len(s.p.effects) {
		return nil, errors.New("there is no such call in the plan")
	}
	e := &s.p.effects[n-1]
	if name == toolCheck {
		return s.check(ctx, int(n), e)
	}
	s.p.mu.Lock()
	s.p.sent.at = int(n)
	err := s.p.mark(ctx, int(n), int(n)-1)
	s.p.mu.Unlock()
	if err != nil {
		return nil, err
	}
	out, err := s.p.make(ctx, e)
	if err != nil {
		s.p.sent.failure = err.Error()
		return nil, err
	}
	s.last = out
	return withoutBody(out), nil
}

// check settles the n-th effect by the answer it was finally given.
func (s *sender) check(ctx context.Context, n int, e *planbody.Effect) (map[string]any, error) {
	if !succeeded(s.last) {
		status, _ := statusOf(s.last)
		s.p.sent.failure = fmt.Sprintf("the upstream answered %d", status)
		return nil, errors.New(s.p.sent.failure)
	}
	s.p.mu.Lock()
	defer s.p.mu.Unlock()
	s.p.sent.count(e)
	return map[string]any{"sent": n}, s.p.mark(ctx, n, n)
}

// withoutBody is an answer less its content, which nothing reads: its status,
// and whether to wait and ask again.
func withoutBody(out map[string]any) map[string]any {
	kept := maps.Clone(out)
	for k, v := range kept {
		switch v.(type) {
		case map[string]any, []any, string:
			delete(kept, k)
		}
	}
	return kept
}

// make makes one recorded effect.
func (p *Pass) make(ctx context.Context, e *planbody.Effect) (map[string]any, error) {
	if e.Output != nil {
		return p.putFile(ctx, e.Output)
	}
	args, err := e.Arguments(p.sent.names)
	if err != nil {
		return nil, err
	}
	ctx = scriptcallsite.With(ctx, e.Site)
	if len(e.Files) > 0 {
		scriptcallsite.Answered(ctx, map[string]any{storedfile.MetaVersions: e.Files})
	}
	out, err := p.session.CallTool(ctx, e.Tool, args)
	if err != nil {
		return nil, err
	}
	if rec, ok := p.writer.(scriptrun.ToolOutputRecorder); ok {
		if file, wrote := e.Wrote(args, out); wrote {
			rec.RecordToolOutput(ctx, file)
		}
	}
	return out, nil
}

// putFile writes one recorded file.
func (p *Pass) putFile(ctx context.Context, o *planbody.Output) (map[string]any, error) {
	var res *scriptrun.ExportResult
	var err error
	p.setWriting(true)
	defer p.setWriting(false)
	if o.Refresh {
		var req scriptrun.PublishRequest
		if req, err = o.Publish(); err == nil {
			res, err = p.writer.PublishData(ctx, req)
		}
	} else {
		res, err = p.writer.Export(ctx, o.Export())
	}
	if err != nil {
		return nil, err
	}
	p.sent.names.Written(o, res)
	p.sent.exports = append(p.sent.exports, o.Record(res))
	return map[string]any{}, nil
}

func (p *Pass) setWriting(on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.writing = on
}

// sendFrom sends the plan's effects from the first-th on, in order, and stops
// at the first that fails.
func (p *Pass) sendFrom(ctx context.Context, opts scriptrun.Options, first int) (*scriptrun.Result, error) {
	p.mu.Lock()
	p.mode = sending
	p.sent.at, p.sent.names = first-1, planbody.Names{}
	p.mu.Unlock()
	last := int64(len(p.effects))
	opts.Source, opts.Params = senderSource, map[string]any{"first": int64(first), "last": last}
	opts.Caller, opts.Exporter, opts.OnCall = &sender{p: p}, nil, nil
	opts.Handler, opts.Event, opts.Call, opts.Data = nil, nil, nil, nil
	res, err := scriptrun.Run(ctx, opts)
	if err == nil {
		p.logf(&opts, "Sent %s.", p.sentText())
		if opts.Live != nil {
			res.Log, res.LogTruncated = opts.Live.Log()
		}
		return res, nil
	}
	p.release(p.sent.at)
	if p.sent.stopped {
		return res, nil
	}
	return res, p.sendError(err)
}

// sentText counts what was sent: "3 of 5 calls".
func (p *Pass) sentText() string {
	of, _ := p.total().Calls()
	return fmt.Sprintf("%d of %s", p.sent.calls, approval.Count(of, "call"))
}

// total counts everything the run is to send.
func (p *Pass) total() planbody.Tally {
	if p.approved != nil {
		return p.approved.Row.Limits.Groups
	}
	t := planbody.Payload{Effects: p.effects}
	return t.Tally()
}

// sendError says which effect stopped a send, and what had gone out.
func (p *Pass) sendError(err error) error {
	at := min(max(p.sent.at, 1), len(p.effects))
	why := p.sent.failure
	if why == "" {
		why = err.Error()
	}
	p.sent.reason = fmt.Sprintf("call %d of %d, %s, failed: %s", at, len(p.effects), p.effects[at-1].Title(), why)
	return &stoppedError{err: err, msg: fmt.Sprintf(
		"C%s. %s were sent. The rest were not, and nothing is sent again on its own.", p.sent.reason[1:], p.sentText())}
}

// stoppedError is a send that stopped partway: msg in place of the sending
// script's own traceback.
type stoppedError struct {
	err error
	msg string
}

func (e *stoppedError) Error() string { return e.msg }

func (e *stoppedError) Unwrap() error { return e.err }

// logf adds a line to the run's log.
func (*Pass) logf(opts *scriptrun.Options, format string, args ...any) {
	if opts.Live != nil {
		opts.Live.Print(logsan.SanitizeForLog(fmt.Sprintf(format, args...)))
	}
}

// mark records how far an approved plan has been sent. A run that measured
// itself under every limit sends from memory and has no row to mark.
func (p *Pass) mark(ctx context.Context, sending, sent int) error {
	if p.approved == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeTimeout)
	defer cancel()
	return p.m.plans.Mark(ctx, p.approved.Request.ID, sending, sent)
}

// storeTimeout bounds a write that has to land whether or not the run is
// being stopped.
const storeTimeout = 10 * time.Second
