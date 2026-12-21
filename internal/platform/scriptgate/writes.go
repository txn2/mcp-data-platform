package scriptgate

import (
	"context"
	"errors"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/internal/scripttoken"
	"github.com/txn2/mcp-data-platform/internal/toolwrite"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// wrote follows what one execution of a script writes, so the gate can refuse
// a question asked too late: the approval runs the script again from its
// start, and what it wrote before asking would be written twice.
type wrote struct {
	p *Pass
	// what the script wrote first, "" while it has written nothing.
	what string
	// unknown are the tools it called that no rule names, asked about only
	// when the gate is.
	unknown map[string]bool
}

// over is opts with the script's calls, files and secrets passing through w.
func (w *wrote) over(opts scriptrun.Options) scriptrun.Options {
	opts.Caller = &caller{w: w, next: opts.Caller}
	if opts.Exporter != nil {
		opts.Exporter = &exporter{w: w, next: opts.Exporter}
	}
	if opts.Tokens != nil {
		opts.Tokens = &secrets{w: w, next: opts.Tokens}
	}
	return opts
}

// note records a write, by the first one the script made.
func (w *wrote) note(what string) {
	if w.what == "" {
		w.what = what
	}
}

// tooLate refuses a question asked after a write.
func (w *wrote) tooLate(ctx context.Context, next scriptrun.Caller) error {
	if !w.p.watched {
		return errors.New("call platform.require_approved by its name")
	}
	declares, ok := next.(scriptrun.ReadOnlyDeclarer)
	for name := range w.unknown {
		readOnly := false
		if ok {
			readOnly, _ = declares.DeclaresReadOnly(ctx, name)
		}
		if !readOnly {
			w.note(name)
		}
	}
	if w.what == "" {
		return nil
	}
	return fmt.Errorf("the script had already written something (%s) when it asked. An approval runs the script again from its start, "+
		"and it would be written twice: ask before the first write", w.what)
}

// caller is what a run's script calls through.
type caller struct {
	w    *wrote
	next scriptrun.Caller
}

// CallTool implements scriptrun.Caller.
func (c *caller) CallTool(ctx context.Context, name string, args map[string]any) (map[string]any, error) {
	switch {
	case name == scriptsession.ApprovalRequire:
		if err := c.w.tooLate(ctx, c.next); err != nil {
			return nil, err
		}
	case c.w.p.watched && c.w.what == "":
		c.look(name, args)
	}
	return c.next.CallTool(ctx, name, args)
}

// look notes a call that writes.
func (c *caller) look(name string, args map[string]any) {
	switch d := c.w.p.m.cfg.Classifier.Classify(name, args); {
	case !d.Writes:
	case d.Declared || toolwrite.Classified(name):
		c.w.note(d.Call)
	default:
		c.w.unknown[name] = true
	}
}

// DeclaresReadOnly implements scriptrun.ReadOnlyDeclarer.
func (c *caller) DeclaresReadOnly(ctx context.Context, name string) (readOnly, known bool) {
	d, ok := c.next.(scriptrun.ReadOnlyDeclarer)
	if !ok {
		return false, false
	}
	return d.DeclaresReadOnly(ctx, name)
}

// exporter is what a run's files are written through.
type exporter struct {
	w    *wrote
	next scriptrun.Exporter
}

// Export implements scriptrun.Exporter.
func (x *exporter) Export(ctx context.Context, req scriptrun.ExportRequest) (*scriptrun.ExportResult, error) {
	x.w.note("the file " + req.Name)
	return x.next.Export(ctx, req)
}

// PublishData implements scriptrun.Exporter.
func (x *exporter) PublishData(ctx context.Context, req scriptrun.PublishRequest) (*scriptrun.ExportResult, error) {
	x.w.note("the data of " + req.Name)
	return x.next.PublishData(ctx, req)
}

// RecordToolOutput implements scriptrun.ToolOutputRecorder.
func (x *exporter) RecordToolOutput(ctx context.Context, out script.RunOutput) {
	if rec, ok := x.next.(scriptrun.ToolOutputRecorder); ok {
		rec.RecordToolOutput(ctx, out)
	}
}

// secrets is what a run's secret_put and secret_delete go through.
type secrets struct {
	w    *wrote
	next scripttoken.Caller
}

// CallTool implements scripttoken.Caller.
func (s *secrets) CallTool(ctx context.Context, name string, args map[string]any) (map[string]any, error) {
	if name == scripttoken.CapabilitySecretPut || name == scripttoken.CapabilitySecretDelete {
		s.w.note("a stored secret")
	}
	return s.next.CallTool(ctx, name, args)
}
