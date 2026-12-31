package scripttest

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"

	"go.starlark.net/starlark"

	"github.com/txn2/mcp-data-platform/internal/jsonnum"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptnotify"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrec"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/internal/platform/starlarkconv"
	"github.com/txn2/mcp-data-platform/internal/runrefusal"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Contracts holds a declared answer to what its tool always answers
// (internal/toolanswer). checked is false when no contract covers the call.
type Contracts interface {
	Check(tool string, args, answer map[string]any) (checked bool, err error)
}

// Sampler gives an answer its tool's contract holds, to start a declared
// answer from (#3115, internal/toolanswer). A Contracts that is not one has no
// sample to give.
type Sampler interface {
	Sample(tool, action string) (map[string]any, error)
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
	// published is the asset of every publish a declared answer answered
	// (#3065): nothing looked for it, as the recorded one's was.
	published []string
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
		if name, _ := args["asset"].(string); a.fail == nil && tool == scriptnotify.Tool && args["action"] == scriptnotify.ActionPublish {
			d.published = append(d.published, name)
		}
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

// jsonMap is m as a recording decodes it, so a Starlark int and a recorded
// number compare equal, an integer past 2^53 included.
func jsonMap(m map[string]any) map[string]any {
	data, err := json.Marshal(m)
	if err != nil {
		return m
	}
	out, err := jsonnum.Unmarshal(data)
	if err != nil {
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
	if err := d.answerable(tool, times); err != nil {
		return nil, fmt.Errorf("in %s: %w", b.Name(), err)
	}
	_, isNone := answer.(starlark.NoneType)
	_, noFailure := failure.(starlark.NoneType)
	if isNone == noFailure {
		return nil, fmt.Errorf("in %s: declare an answer or an error=, one of the two", b.Name())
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
		if a.out, err = d.answerOf(tool, a.args, answer); err != nil {
			return nil, fmt.Errorf("in %s: %w", b.Name(), err)
		}
	}
	d.answers = append(d.answers, a)
	return starlark.None, nil
}

// answerable refuses a name no call is recorded under, and a times no answer
// is declared for.
func (d *declared) answerable(tool string, times int) error {
	if err := d.callable(tool); err != nil {
		return err
	}
	if times < 1 || times > maxTimes {
		return fmt.Errorf("times is how many calls the answer answers, 1 to %d", maxTimes)
	}
	return nil
}

// answerOf is testing.answer's answer as the call gets it, held to the tool's
// contract.
func (d *declared) answerOf(tool string, args map[string]any, answer starlark.Value) (map[string]any, error) {
	dict, ok := answer.(*starlark.Dict)
	if !ok {
		return nil, fmt.Errorf("answer is a dict, as the tool answers, not %s", answer.Type())
	}
	out, err := dictArg(dict)
	if err != nil {
		return nil, fmt.Errorf("answer: %w", err)
	}
	return out, d.hold(tool, args, out)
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
	if err := d.callable(tool); err != nil {
		return nil, fmt.Errorf("in %s: %w", b.Name(), err)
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

// sampleBuiltin is testing.sample(tool, action=""): an answer to that call
// that the tool's contract holds, every field the tool always answers set to
// the empty value of its type, for a test to change only what it reads and
// declare with testing.answer (#3115).
func (d *declared) sampleBuiltin(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var tool, action string
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "tool", &tool, "action?", &action); err != nil {
		return nil, err //nolint:wrapcheck // the interpreter's message names the builtin
	}
	s, ok := d.contracts.(Sampler)
	if !ok {
		return nil, fmt.Errorf("in %s: no tool declares its answers here, so there is no sample to start from", b.Name())
	}
	out, err := s.Sample(tool, action)
	if err != nil {
		if unknown := d.callable(tool); unknown != nil {
			return nil, fmt.Errorf("in %s: %w; %w", b.Name(), unknown, err)
		}
		return nil, fmt.Errorf("in %s: %w", b.Name(), err)
	}
	v, err := starlarkconv.ToStarlark(out)
	if err != nil {
		return nil, fmt.Errorf("in %s: %w", b.Name(), err)
	}
	return v, nil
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
			return err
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
// call=None, variables=None, environment=None, data=None, project_event=None):
// what run.params, run.state, run.call, run.data and run.project_event read for
// the rest of the test, in place of the recording's, what
// platform.remaining_ms() returns (#2004), and what platform.env and
// platform.environment read (#3077). call is the tool call a watch's run is
// handed (#2635), data the file version a data event's is started for (#2439)
// and project_event what happened in a project (#3740). params binds against defs, the script's declared
// parameters, as a run's values do (#3067).
func setRunBuiltin(in *scriptrun.TestInputs, defs []script.Param) *starlark.Builtin {
	return starlark.NewBuiltin("testing.set_run", func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var params, state, call, variables, data, happened *starlark.Dict
		remaining := starlark.Value(starlark.None)
		environment := starlark.Value(starlark.None)
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "params?", &params, "state?", &state, "remaining_ms?", &remaining,
			"call?", &call, "variables?", &variables, "environment?", &environment, "data?", &data, "project_event?", &happened); err != nil {
			return nil, err //nolint:wrapcheck // the interpreter's message names the builtin
		}
		set, err := setRunSettings(in, remaining, variables, environment)
		if err != nil {
			return nil, fmt.Errorf("in %s: %w", b.Name(), err)
		}
		gave := given{params: params, state: state, call: call, data: data, project: happened}
		if set && gave == (given{}) {
			return starlark.None, nil
		}
		if err := setInputs(in, defs, gave); err != nil {
			return nil, fmt.Errorf("in %s: %w", b.Name(), err)
		}
		in.Set = true
		return starlark.None, nil
	})
}

// setRunSettings sets what a test gave of remaining_ms, variables and
// environment, reporting whether it gave any.
func setRunSettings(in *scriptrun.TestInputs, remaining starlark.Value, variables *starlark.Dict, environment starlark.Value) (bool, error) {
	set := false
	if remaining != starlark.None {
		ms, err := milliseconds(remaining)
		if err != nil {
			return false, err
		}
		in.RemainingMS, set = &ms, true
	}
	if variables != nil {
		vars, err := variableValues(variables)
		if err != nil {
			return false, err
		}
		in.Variables, set = vars, true
	}
	if environment != starlark.None {
		name, ok := starlark.AsString(environment)
		if !ok {
			return false, fmt.Errorf("environment is the environment's name, as \"prod\", not %s", environment.Type())
		}
		in.Environment, set = &name, true
	}
	return set, nil
}

// variableValues is the variables a test set: names to text, as an
// application's variables are, the whole set replacing the run's.
func variableValues(d *starlark.Dict) (map[string]string, error) {
	out := make(map[string]string, d.Len())
	for _, item := range d.Items() {
		name, ok := starlark.AsString(item[0])
		if !ok {
			return nil, fmt.Errorf("variables: a variable's name is a string, not %s", item[0].Type())
		}
		value, ok := starlark.AsString(item[1])
		if !ok {
			return nil, fmt.Errorf("variables: %s is %s, not a string; a variable's value is text, as an application's variables are",
				name, item[1].Type())
		}
		out[name] = value
	}
	return out, nil
}

// milliseconds is the remaining_ms a test set.
func milliseconds(v starlark.Value) (int64, error) {
	n, ok := v.(starlark.Int)
	ms, exact := n.Int64()
	if !ok || !exact || ms < 0 {
		return 0, errors.New("remaining_ms is a whole number of milliseconds, 0 or more")
	}
	return ms, nil
}

// fieldData names a file's data on an output a test reads, and the file version
// a run is started for in what a test sets.
const fieldData = "data"

// given is what a test gave of a run's inputs, each nil when it gave none.
type given struct{ params, state, call, data, project *starlark.Dict }

// setInputs sets what a test gave of params, state, call, data and project_event;
// a nil one stays the recording's.
func setInputs(in *scriptrun.TestInputs, defs []script.Param, g given) (err error) {
	if g.params != nil {
		if in.Params, err = boundParams(defs, g.params); err != nil {
			return fmt.Errorf("params: %w", err)
		}
	}
	for _, one := range []struct {
		name string
		dict *starlark.Dict
		into *map[string]any
	}{{stateID, g.state, &in.State}, {"call", g.call, &in.Call}, {fieldData, g.data, &in.Data}, {"project_event", g.project, &in.ProjectEvent}} {
		if one.dict == nil {
			continue
		}
		if *one.into, err = dictArg(one.dict); err != nil {
			return fmt.Errorf("reading %s: %w", one.name, err)
		}
	}
	return nil
}

// boundParams is values as a run given them reads run.params: each coerced to
// its declared type, defaults applied, an omitted optional parameter its typed
// empty value, and a name the script does not declare refused. A required
// parameter the test leaves out, and one a run takes from its caller, stays
// missing, so a test sets only what its branch reads and reading it fails
// naming it.
func boundParams(defs []script.Param, values *starlark.Dict) (map[string]any, error) {
	given, err := dictArg(values)
	if err != nil {
		return nil, err
	}
	held := make([]script.Param, 0, len(defs))
	for _, p := range defs {
		if given[p.Name] != nil || (p.Bind == "" && (!p.Required || p.Default != nil)) {
			held = append(held, p)
		}
	}
	bound, err := script.BindParams(held, given)
	if errors.Is(err, script.ErrUnknownParam) {
		// Bound against every declared parameter, so the refusal lists them all.
		bound, err = script.BindParams(defs, given)
	}
	if err != nil {
		return nil, err
	}
	// As the run's row keeps them, so a number reads the same in both.
	return jsonMap(bound), nil
}

// dictArg is a Starlark dict as JSON decodes it.
func dictArg(d *starlark.Dict) (map[string]any, error) {
	if d == nil {
		return map[string]any{}, nil
	}
	v, err := starlarkconv.FromStarlark(d)
	if err != nil {
		return nil, err
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("keys are strings, as a tool's arguments are")
	}
	return jsonMap(m), nil
}
