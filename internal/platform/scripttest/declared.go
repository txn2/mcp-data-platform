package scripttest

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"

	"go.starlark.net/starlark"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptrec"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/internal/platform/starlarkconv"
	"github.com/txn2/mcp-data-platform/internal/runrefusal"
)

// Contracts holds a declared answer to what its tool always answers
// (internal/toolanswer). checked is false when no contract covers the call.
type Contracts interface {
	Check(tool string, args, answer map[string]any) (checked bool, err error)
}

// declared is the answers one test declared with testing.answer (#1953). It
// is consulted before the recording, in the order the answers were declared,
// and each answers as many calls as it was declared for (times=, #2116): the
// first answer with calls left for the call's tool whose arguments are all
// among the call's.
type declared struct {
	answers   []declaredAnswer
	contracts Contracts
	// known is the calls no run may make that an answer is taken for all the
	// same (Request.RunRefused).
	known map[string]int
	// alter, when set, is applied to the rows of every answer declared, as
	// the altered-rows check applies it to a recording's query results.
	alter func([]any) []any
	// rows is true once an answer carrying rows was declared: data the
	// altered-rows check holds the test to reading.
	rows bool
	// unchecked is the tools an answer was declared for that declare no
	// answer contract, in the order first declared.
	unchecked []string
}

type declaredAnswer struct {
	tool string
	args map[string]any
	out  map[string]any
	fail error
	// left is how many more calls the answer answers.
	left int
}

// maxTimes bounds times=: a flow a test drives a thousand times over is not
// one a test should describe call by call.
const maxTimes = 1000

// Answer implements scriptrec.Answerer.
func (d *declared) Answer(tool string, args map[string]any) (scriptrec.Answered, bool) {
	for i := range d.answers {
		a := &d.answers[i]
		if a.left == 0 || a.tool != tool || !within(a.args, args) {
			continue
		}
		a.left--
		return scriptrec.Answered{Out: a.out, Fail: a.fail}, true
	}
	return scriptrec.Answered{}, false
}

// within reports whether every key of want is in got with an equal value, as
// the two read after a JSON round trip.
func within(want, got map[string]any) bool {
	norm := jsonMap(got)
	for k, v := range jsonMap(want) {
		gv, ok := norm[k]
		if !ok || !reflect.DeepEqual(v, gv) {
			return false
		}
	}
	return true
}

// jsonMap is m as JSON decodes it, so a Starlark int and a recorded float64
// compare equal.
func jsonMap(m map[string]any) map[string]any {
	data, err := json.Marshal(m)
	if err != nil {
		return m
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		return m
	}
	return out
}

// answerBuiltin is testing.answer(tool, args, answer=None, error=None,
// times=1): the answer the next times calls to tool whose arguments include
// every key and value of args get, or with error= the failure they get
// instead. error= is the failure's text, or the structuredContent.error
// envelope a tool classifies its failure with (#2032), so a script's branch
// on a temporary failure can be tested.
func (d *declared) answerBuiltin(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var (
		tool     string
		callArgs *starlark.Dict
		answer   starlark.Value = starlark.None
		failure  starlark.Value = starlark.None
		times                   = 1
	)
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "tool", &tool, "args", &callArgs,
		"answer?", &answer, "error?", &failure, "times?", &times); err != nil {
		return nil, err //nolint:wrapcheck // the interpreter's message names the builtin
	}
	_, isNone := answer.(starlark.NoneType)
	_, noFailure := failure.(starlark.NoneType)
	if isNone == noFailure {
		return nil, fmt.Errorf("in %s: declare an answer or an error=, one of the two", b.Name())
	}
	if times < 1 || times > maxTimes {
		return nil, fmt.Errorf("in %s: times is how many calls the answer answers, 1 to %d", b.Name(), maxTimes)
	}
	a := declaredAnswer{tool: tool, left: times}
	var err error
	if !noFailure {
		refusal, err := declaredFailure(failure)
		if err != nil {
			return nil, fmt.Errorf("in %s: error: %w", b.Name(), err)
		}
		a.fail = refusal
	}
	if a.args, err = dictArg(callArgs); err != nil {
		return nil, fmt.Errorf("in %s: args: %w", b.Name(), err)
	}
	if !isNone {
		dict, ok := answer.(*starlark.Dict)
		if !ok {
			return nil, fmt.Errorf("in %s: answer is a dict, as the tool answers, not %s", b.Name(), answer.Type())
		}
		if a.out, err = dictArg(dict); err != nil {
			return nil, fmt.Errorf("in %s: answer: %w", b.Name(), err)
		}
		if err := d.hold(tool, a.args, a.out); err != nil {
			return nil, fmt.Errorf("in %s: %w", b.Name(), err)
		}
	}
	d.answers = append(d.answers, a)
	return starlark.None, nil
}

// answersBuiltin is testing.answers(tool, args, answers): successive calls to
// tool whose arguments include args get the answers in order, one each
// (#2116) -- a job polled until its third answer says it is done. Each is
// held to the tool's contract as testing.answer's is.
func (d *declared) answersBuiltin(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var (
		tool     string
		callArgs *starlark.Dict
		answers  *starlark.List
	)
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "tool", &tool, "args", &callArgs, "answers", &answers); err != nil {
		return nil, err //nolint:wrapcheck // the interpreter's message names the builtin
	}
	if answers.Len() == 0 || answers.Len() > maxTimes {
		return nil, fmt.Errorf("in %s: answers is a list of 1 to %d answers, one per call", b.Name(), maxTimes)
	}
	matched, err := dictArg(callArgs)
	if err != nil {
		return nil, fmt.Errorf("in %s: args: %w", b.Name(), err)
	}
	declaredNow := make([]declaredAnswer, 0, answers.Len())
	for i := range answers.Len() {
		dict, ok := answers.Index(i).(*starlark.Dict)
		if !ok {
			return nil, fmt.Errorf("in %s: answers[%d] is a dict, as the tool answers, not %s", b.Name(), i, answers.Index(i).Type())
		}
		out, err := dictArg(dict)
		if err != nil {
			return nil, fmt.Errorf("in %s: answers[%d]: %w", b.Name(), i, err)
		}
		if err := d.hold(tool, matched, out); err != nil {
			return nil, fmt.Errorf("in %s: answers[%d]: %w", b.Name(), i, err)
		}
		declaredNow = append(declaredNow, declaredAnswer{tool: tool, args: matched, out: out, left: 1})
	}
	d.answers = append(d.answers, declaredNow...)
	return starlark.None, nil
}

// declaredFailure is the failure testing.answer's error= declares, as the
// session caller returns it: a text is the platform's generic tool failure, and
// an envelope is the tool's own, its message the text the script reads.
func declaredFailure(v starlark.Value) (*scriptsession.RefusalError, error) {
	if text, ok := starlark.AsString(v); ok {
		if text == "" {
			return nil, errors.New("is the failure's text or its envelope, not empty")
		}
		return scriptsession.NewRefusal(text, map[string]any{"code": "tool_error", "category": "tool_error", "message": text}), nil
	}
	dict, ok := v.(*starlark.Dict)
	if !ok {
		return nil, fmt.Errorf("is the failure's text or its envelope dict, not %s", v.Type())
	}
	env, err := dictArg(dict)
	if err != nil {
		return nil, err
	}
	if _, ok := env["code"].(string); !ok {
		env["code"] = "tool_error"
	}
	if _, ok := env["retryable"]; ok {
		if _, isBool := env["retryable"].(bool); !isBool {
			return nil, errors.New("retryable is True or False")
		}
	}
	text, _ := env["message"].(string)
	if text == "" {
		text = "the tool failed"
		env["message"] = text
	}
	return scriptsession.NewRefusal(text, env), nil
}

// hold refuses an answer to a call no run may make (#2961), checks one
// declared answer against its tool's contract and applies the
// altered-rows check's alteration to its rows.
func (d *declared) hold(tool string, args, out map[string]any) error {
	if why := runrefusal.Reason(tool, args); why != "" {
		if _, ok := d.known[runrefusal.Named(why)]; !ok {
			return fmt.Errorf("no run may make this call, so it never answers this: %s Declare its failure with error= instead", why)
		}
	}
	checked := false
	if d.contracts != nil {
		var err error
		if checked, err = d.contracts.Check(tool, args, out); err != nil {
			return err //nolint:wrapcheck // the contract names the tool and the field
		}
	}
	if !checked && !slices.Contains(d.unchecked, tool) {
		d.unchecked = append(d.unchecked, tool)
	}
	rows, ok := out["rows"].([]any)
	if !ok || len(rows) == 0 {
		return nil
	}
	d.rows = true
	if d.alter != nil {
		out["rows"] = d.alter(rows)
	}
	return nil
}

// setRunBuiltin is testing.set_run(params=None, state=None, remaining_ms=None,
// call=None): what run.params, run.state and run.call read for the rest of the
// test, in place of the recording's, and what platform.remaining_ms() returns
// (#2004). call is the tool call a watch's run is handed (#2635).
func setRunBuiltin(in *scriptrun.TestInputs) *starlark.Builtin {
	return starlark.NewBuiltin("testing.set_run", func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var params, state, call *starlark.Dict
		remaining := starlark.Value(starlark.None)
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "params?", &params, "state?", &state, "remaining_ms?", &remaining, "call?", &call); err != nil {
			return nil, err //nolint:wrapcheck // the interpreter's message names the builtin
		}
		if remaining != starlark.None {
			n, ok := remaining.(starlark.Int)
			ms, exact := n.Int64()
			if !ok || !exact || ms < 0 {
				return nil, fmt.Errorf("in %s: remaining_ms is a whole number of milliseconds, 0 or more", b.Name())
			}
			in.RemainingMS = &ms
			if params == nil && state == nil && call == nil {
				return starlark.None, nil
			}
		}
		var err error
		if params != nil {
			if in.Params, err = dictArg(params); err != nil {
				return nil, fmt.Errorf("in %s: params: %w", b.Name(), err)
			}
		}
		if state != nil {
			if in.State, err = dictArg(state); err != nil {
				return nil, fmt.Errorf("in %s: state: %w", b.Name(), err)
			}
		}
		if call != nil {
			if in.Call, err = dictArg(call); err != nil {
				return nil, fmt.Errorf("in %s: call: %w", b.Name(), err)
			}
		}
		in.Set = true
		return starlark.None, nil
	})
}

// dictArg is a Starlark dict as JSON decodes it.
func dictArg(d *starlark.Dict) (map[string]any, error) {
	if d == nil {
		return map[string]any{}, nil
	}
	v, err := starlarkconv.FromStarlark(d)
	if err != nil {
		return nil, err //nolint:wrapcheck // the conversion names the value
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("keys are strings, as a tool's arguments are")
	}
	return jsonMap(m), nil
}
