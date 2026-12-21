package scripttest

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"go.starlark.net/starlark"
	"go.starlark.net/starlarkstruct"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptlive"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrec"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/platform/starlarkconv"
	"github.com/txn2/mcp-data-platform/internal/platform/tooloutput"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// toolNotify is the tool platform.notify and platform.publish issue.
const toolNotify = "notify"

// produced is what one test's execution has produced so far: the outputs it
// wrote or previewed, the state it staged, and, through the replay and the
// live report, the calls it made and the value it returned.
type produced struct {
	// notRun says the test was refused its database (#2937).
	notRun    bool
	exports   []scriptrun.ExportRequest
	publishes []scriptrun.PublishRequest
	state     *script.StateWrite
	// checkpoint is the last platform.checkpoint the execution made (#2003).
	checkpoint *script.StateWrite
	replay     *scriptrec.Replay
	live       *scriptlive.Live
	declared   *declared
	// steps counts the steps the execution spent (#3010).
	steps stepCount
	// reads records what the test reads of testing.outputs(); nil for an
	// execution whose reads count for nothing.
	reads *reads
	// asserts is how many assertions the test made, and failures how many of
	// them were assert.fails catching the failure it expected.
	asserts  int
	failures int
}

// observe is the scriptrun.TestHooks.Observe of one test.
func (p *produced) observe(v any) {
	switch v := v.(type) {
	case scriptrun.ExportRequest:
		p.export(v)
	case scriptrun.PublishRequest:
		p.publishes = append(p.publishes, v)
	case *script.StateWrite:
		if v.Checkpoint {
			p.checkpoint = v
		} else {
			p.state = v
		}
	}
}

// export keeps one output. The pages of an appended output are one output,
// their rows in the order they were written; the whole written when the run
// ends is those pages again, and is not kept twice. A copy_out's output is
// kept with its row count and no rows: its bytes are in no recording.
func (p *produced) export(req scriptrun.ExportRequest) {
	if req.Spooled != nil && !req.Spooled.Copied() {
		return
	}
	if req.Append {
		for i := range p.exports {
			if p.exports[i].Append && p.exports[i].Name == req.Name && p.exports[i].Destination.Name == req.Destination.Name {
				p.exports[i].Rows = append(slices.Clone(p.exports[i].Rows), req.Rows...)
				return
			}
		}
	}
	p.exports = append(p.exports, req)
}

// unknownPublished is every name the execution published that nothing looked
// for: its answer was declared, and it is neither an output the execution or
// the recorded run wrote nor an asset's id or address (#3065).
func (p *produced) unknownPublished(rec *scriptrec.Recording) []string {
	known := p.knownNames(rec)
	var unknown []string
	for _, name := range p.declared.published {
		if _, err := uuid.Parse(name); err == nil || known[name] || strings.Contains(name, "/") {
			continue
		}
		known[name] = true
		unknown = append(unknown, name)
	}
	return unknown
}

// knownNames is every output the execution or the recorded run wrote, and
// every asset the recorded run published.
func (p *produced) knownNames(rec *scriptrec.Recording) map[string]bool {
	known := map[string]bool{}
	for _, e := range p.exports {
		if e.Destination.IsPortal() {
			known[e.Name] = true
		}
	}
	for _, d := range p.publishes {
		known[d.Name] = true
	}
	for _, m := range p.replay.Made() {
		if out, ok := tooloutput.Of(m.Tool, m.Args, m.Out); ok {
			known[out.Name] = true
		}
	}
	for _, c := range rec.Calls {
		known[c.OutputName()] = true
		if name, _ := c.Args["asset"].(string); c.Tool == toolNotify && c.Error == "" {
			known[name] = true // the recorded run published it
		}
	}
	return known
}

// nothing reports whether the execution produced no output at all: nothing
// written, refreshed, staged, returned, posted, or sent through a tool other
// than the query tool.
func (p *produced) nothing() bool {
	posted := false
	for _, m := range p.replay.Made() {
		posted = posted || m.Tool != scriptrun.ToolQuery
	}
	return len(p.exports) == 0 && len(p.publishes) == 0 && p.state == nil && len(p.live.Result()) == 0 && !posted
}

// value is testing.outputs(): what the test's execution produced, as a struct
// a test asserts on. Nothing it holds was written anywhere. What the test
// reads of it is recorded in p.reads (#1952).
func (p *produced) value() (starlark.Value, error) {
	exports := make([]starlark.Value, 0, len(p.exports))
	for _, req := range p.exports {
		v, err := p.exportValue(req)
		if err != nil {
			return nil, err
		}
		exports = append(exports, v)
	}
	publishes := make([]starlark.Value, 0, len(p.publishes))
	for _, req := range p.publishes {
		data, err := starlarkconv.ToStarlark(req.Data)
		if err != nil {
			return nil, fmt.Errorf("converting published data %q: %w", req.Name, err)
		}
		id := publishID(req.Name)
		publishes = append(publishes, &watched{
			typ:    "publish",
			fields: starlark.StringDict{"name": starlark.String(req.Name), fieldData: data},
			onAttr: func(name string) {
				if name == fieldData {
					p.reads.mark(id)
				}
			},
		})
	}
	calls, notifies, err := p.calls()
	if err != nil {
		return nil, err
	}
	state, discarded, err := p.stateValues()
	if err != nil {
		return nil, err
	}
	checkpoint, err := writeValue(p.checkpoint, "checkpoint")
	if err != nil {
		return nil, err
	}
	result, err := p.resultValue()
	if err != nil {
		return nil, err
	}
	logText, _ := p.live.Log()
	return &watched{typ: "outputs", fields: starlark.StringDict{
		"exports":         starlark.NewList(exports),
		"publishes":       starlark.NewList(publishes),
		"notifies":        starlark.NewList(notifies),
		"calls":           starlark.NewList(calls),
		"state":           state,
		"state_discarded": discarded,
		"checkpoint":      checkpoint,
		"result":          result,
		"log":             starlark.String(logText),
	}, onAttr: func(name string) {
		switch name {
		case "state", "state_discarded", "checkpoint":
			p.reads.mark(stateID)
		case "result":
			p.reads.mark(resultID)
		}
	}}, nil
}

// calls is every tool call the execution made, and the notify calls among
// them as their arguments. A notification's arguments are read as the
// notification, whichever of the two the test reads them through.
func (p *produced) calls() (calls, notifies []starlark.Value, err error) {
	made := p.replay.Made()
	ids := p.notifyIDs()
	calls = make([]starlark.Value, 0, len(made))
	notifies = []starlark.Value{}
	for i, m := range made {
		args, err := starlarkconv.ToStarlark(m.Args)
		if err != nil {
			return nil, nil, fmt.Errorf("converting the arguments of %s: %w", m.Tool, err)
		}
		if d, ok := args.(*starlark.Dict); ok && m.Tool == toolNotify {
			// A notify that failed sent nothing, so reading it reads no output.
			ref, sent := ids[i]
			args = newTracked(d, "notify", func(string) {
				if sent {
					p.reads.mark(ref.id)
				}
			})
			notifies = append(notifies, args)
		}
		calls = append(calls, starlarkstruct.FromStringDict(starlarkstruct.Default, starlark.StringDict{
			"tool": starlark.String(m.Tool), "args": args, "error": starlark.String(m.Error),
			"declared": starlark.Bool(m.Declared),
		}))
	}
	return calls, notifies, nil
}

// stateValues are what testing.outputs() reports of the save_state the
// execution staged: as state when the run it stands for would save it, and as
// state_discarded when the run failed, which a platform run's store discards
// (#2002). A test asserting a failed run's state then fails unless it asserts
// the discard, instead of passing on a state no real run ever writes.
func (p *produced) stateValues() (state, discarded starlark.Value, err error) {
	v, err := writeValue(p.state, "staged state")
	if err != nil {
		return nil, nil, err
	}
	if p.failures > 0 {
		return starlark.None, v, nil
	}
	return v, starlark.None, nil
}

// writeValue is a staged state write as the test reads it, None for none.
func writeValue(w *script.StateWrite, what string) (starlark.Value, error) {
	if w == nil {
		return starlark.None, nil
	}
	v, err := starlarkconv.ToStarlark(w.Value)
	if err != nil {
		return nil, fmt.Errorf("converting the %s: %w", what, err)
	}
	return v, nil
}

func (p *produced) resultValue() (starlark.Value, error) {
	raw := p.live.Result()
	if len(raw) == 0 {
		return starlark.None, nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, fmt.Errorf("reading platform.result: %w", err)
	}
	out, err := starlarkconv.ToStarlark(v)
	if err != nil {
		return nil, fmt.Errorf("converting platform.result: %w", err)
	}
	return out, nil
}

// exportValue is one output as a test reads it: each row says which of its
// columns the test read, and the output its body or, when it has no rows, that
// the test read it at all.
func (p *produced) exportValue(req scriptrun.ExportRequest) (starlark.Value, error) {
	rows, err := p.rowsValue(req)
	if err != nil {
		return nil, err
	}
	columns := make([]starlark.Value, 0, len(req.Columns))
	for _, c := range req.Columns {
		columns = append(columns, starlark.String(c))
	}
	var body starlark.Value = starlark.None
	if req.Body != nil {
		body = starlark.String(*req.Body)
	}
	id := exportID(req.Name)
	// The library a "resources" output is filed in (#2080), "" elsewhere.
	var scope, scopeID string
	if req.Destination.IsResource() {
		scope, scopeID = req.Library.RecordScope()
	}
	return &watched{typ: "export", fields: starlark.StringDict{
		"scope":       starlark.String(scope),
		"scope_id":    starlark.String(scopeID),
		"name":        starlark.String(req.Name),
		"format":      starlark.String(req.Format),
		"destination": starlark.String(req.Destination.Name),
		"key":         starlark.String(req.Key),
		"columns":     starlark.NewList(columns),
		"rows":        rows,
		"row_count":   starlark.MakeInt(req.RowCount()),
		"body":        body,
	}, onAttr: func(string) { p.reads.mark(id) }}, nil
}

// rowsValue is an output's rows, each marking the column a test reads.
func (p *produced) rowsValue(req scriptrun.ExportRequest) (starlark.Value, error) {
	items := make([]starlark.Value, 0, len(req.Rows))
	for _, row := range req.Rows {
		v, err := starlarkconv.ToStarlark(row)
		if err != nil {
			return nil, fmt.Errorf("converting the rows of output %q: %w", req.Name, err)
		}
		if d, ok := v.(*starlark.Dict); ok {
			name := req.Name
			v = newTracked(d, "row", func(column string) {
				if column != "" {
					p.reads.mark(columnID(name, column))
				}
			})
		}
		items = append(items, v)
	}
	return starlark.NewList(items), nil
}
