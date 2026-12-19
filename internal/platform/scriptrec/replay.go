package scriptrec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/jsonnum"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
)

// Replay answers an execution's host calls from a recording, and never reaches
// an upstream: it is the scriptrun.Caller a test and a regression replay run
// with. Calls with the same key are answered in the order the run made them.
type Replay struct {
	rec  *Recording
	byID map[string][]int
	used map[string]int
	made []Made
	// byTool and lenient answer a call the recording holds no answer for
	// with the next unused answer the same tool gave, when the recording was
	// altered on purpose and its later calls' arguments moved with it.
	byTool  map[string][]int
	usedAt  map[int]bool
	lenient bool
	// answers is consulted before the recording: a test's declared answers
	// (#1953).
	answers Answerer
	// reads, when set, reports whether a call only reads; a test's replay
	// answers such a call whose recorded answers are used up with its last
	// one (#3078), counted in repeated in the order first repeated.
	reads    func(tool string, args map[string]any) bool
	repeated []Repeated
	// refused is every failure the recording answered a call with.
	refused []refusedCall
}

// refusedCall is a failure a replay gave back from the recording (#3185): the
// call's name, "" for an output's write, the text the recorded run was given,
// and its envelope's message, which on_error="return" hands the script.
type refusedCall struct{ name, text, message string }

// Repeated is a call a test's replay answered again with its last recorded
// answer, and how many times it did (#3078).
type Repeated struct {
	Call  string
	Times int
	// Held is how many answers the recording holds for the call.
	Held int
}

// Answerer answers a tool call before the recording is consulted. ok is false
// when it holds no answer for the call.
type Answerer interface {
	Answer(tool string, args map[string]any) (answer Answered, ok bool)
}

// Answered is an Answerer's answer to one call: the tool's result, or Fail,
// the failure as the session caller would return it.
type Answered struct {
	Out  map[string]any
	Fail error
}

// Made is one tool call an execution made against a Replay, with what it was
// answered. Declared is true when a test's declared answer answered it.
type Made struct {
	Tool     string
	Args     map[string]any
	Out      map[string]any
	Error    string
	Declared bool
}

// MissingError is a call the recording holds no answer for. Its text names
// the call, which is what the author reads to know what the recording lacks.
type MissingError struct {
	Call string
	// Held is how many answers the recording holds for the call, and so how
	// many times it could be made.
	Held int
	// ByOrder says why no call answers, when the connection's calls are
	// recorded without their arguments and so matched by their order (#3183).
	ByOrder string
}

func (e *MissingError) Error() string {
	if e.ByOrder != "" {
		return e.ByOrder
	}
	if e.Held == 0 {
		return "the recording holds no answer for " + e.Call +
			"; declare the answer it gets with testing.answer(tool, args, answer), or record a run that makes it " +
			"(run_draft) and replay that one"
	}
	return fmt.Sprintf("the recording holds %d answer(s) for %s, and it was called again", e.Held, e.Call)
}

// NewReplay answers from rec.
func NewReplay(rec *Recording) *Replay {
	r := &Replay{rec: rec, byID: map[string][]int{}, used: map[string]int{}, byTool: map[string][]int{}, usedAt: map[int]bool{}}
	for i, c := range rec.Calls {
		r.byID[c.Key] = append(r.byID[c.Key], i)
		if c.Tool != "" {
			r.byTool[c.Tool] = append(r.byTool[c.Tool], i)
		}
	}
	return r
}

// Lenient returns the replay answering a tool call the recording holds no
// answer for with the next unused answer the same tool gave. A test's replay
// is never lenient; the check that alters a recording's rows is, because the
// calls a script makes after reading altered rows carry altered arguments.
func (r *Replay) Lenient() *Replay {
	r.lenient = true
	return r
}

// RepeatingReads returns the replay answering a call that only reads, as
// reads reports, with its last recorded answer once the recording's answers
// for it are used up (#3078). A test's replay repeats reads; the replay a save
// runs against earlier runs never does, since an extra call there is a change
// in behavior.
func (r *Replay) RepeatingReads(reads func(tool string, args map[string]any) bool) *Replay {
	r.reads = reads
	return r
}

// Repeated is every call answered again with its last recorded answer.
func (r *Replay) Repeated() []Repeated { return r.repeated }

// Refused reports whether failure repeats one the recording, not a declared
// answer, gave a call, and the name a test declares that call's answer under,
// "" for an output's write.
func (r *Replay) Refused(failure string) (name string, ok bool) {
	for _, c := range slices.Backward(r.refused) {
		if (c.text != "" && strings.Contains(failure, c.text)) || (c.message != "" && strings.Contains(failure, c.message)) {
			return c.name, true
		}
	}
	return "", false
}

// WithAnswers returns the replay answering a tool call from a before the
// recording.
func (r *Replay) WithAnswers(a Answerer) *Replay {
	r.answers = a
	return r
}

// Header is what the recorded run started from.
func (r *Replay) Header() Header { return r.rec.Header }

// Made is every tool call the execution made, in order.
func (r *Replay) Made() []Made { return r.made }

// next is the recorded call answering key, or the reason there is none.
func (r *Replay) next(key, describe string) (*Call, error) {
	held := r.byID[key]
	n := r.used[key]
	for n < len(held) && r.usedAt[held[n]] {
		n++
	}
	if n >= len(held) {
		return r.byToolAnswer(key, describe, len(held))
	}
	r.used[key] = n + 1
	r.usedAt[held[n]] = true
	return &r.rec.Calls[held[n]], nil
}

// byToolAnswer is a lenient replay's answer for a call with no exact match.
func (r *Replay) byToolAnswer(key, describe string, held int) (*Call, error) {
	if r.lenient {
		for _, i := range r.byTool[toolOf(key)] {
			if !r.usedAt[i] {
				r.usedAt[i] = true
				return &r.rec.Calls[i], nil
			}
		}
	}
	return nil, &MissingError{Call: describe, Held: held}
}

// toolOf is the tool a ToolKey names, "" for an output's key.
func toolOf(key string) string {
	kind, rest, _ := strings.Cut(key, keySep)
	tool, _, found := strings.Cut(rest, keySep)
	if kind != "tool" || !found {
		return ""
	}
	return tool
}

// Holds reports whether the replay has an answer for a tool call: one the
// test declared, or an unused one the recording holds. It makes no call.
func (r *Replay) Holds(name string, args map[string]any) bool {
	if r.answers != nil {
		if _, ok := r.answers.Answer(name, args); ok {
			return true
		}
	}
	if r.holdsKey(ToolKey(name, args)) {
		return true
	}
	_, ok := r.byOrder(name, args)
	return ok
}

// CallTool answers one tool call from the recording.
func (r *Replay) CallTool(_ context.Context, name string, args map[string]any) (map[string]any, error) {
	args = scriptsession.RecordedArgs(name, args)
	if r.answers != nil {
		if a, ok := r.answers.Answer(name, args); ok {
			if a.Fail != nil {
				r.made = append(r.made, Made{Tool: name, Args: args, Error: a.Fail.Error(), Declared: true})
				return nil, a.Fail
			}
			r.made = append(r.made, Made{Tool: name, Args: args, Out: a.Out, Declared: true})
			return cloneMap(a.Out), nil
		}
	}
	c, err := r.answerTo(name, args)
	if err != nil {
		c = r.repeat(name, args, err)
	}
	if c == nil {
		r.made = append(r.made, Made{Tool: name, Args: args, Error: err.Error()})
		return nil, err
	}
	r.made = append(r.made, Made{Tool: name, Args: args, Out: c.Out, Error: c.Error})
	if c.Error != "" {
		message, _ := c.Refusal["message"].(string)
		r.refused = append(r.refused, refusedCall{name: name, text: c.Error, message: message})
		return nil, c.failure()
	}
	return cloneMap(c.Out), nil
}

// repeat is the last recorded answer to a call that only reads whose answers
// missing says are used up, nil when the call is not one a test's replay
// answers again: it writes, the recording holds no answer to it at all, or the
// replay does not repeat reads.
func (r *Replay) repeat(name string, args map[string]any, missing error) *Call {
	var m *MissingError
	if r.reads == nil || !errors.As(missing, &m) || m.Held == 0 || !r.reads(name, args) {
		return nil
	}
	// Held is how many answers the key has, so there is a last one.
	held := r.byID[ToolKey(name, args)]
	for i := range r.repeated {
		if r.repeated[i].Call == m.Call {
			r.repeated[i].Times++
			return &r.rec.Calls[held[len(held)-1]]
		}
	}
	r.repeated = append(r.repeated, Repeated{Call: m.Call, Times: 1, Held: m.Held})
	return &r.rec.Calls[held[len(held)-1]]
}

// failure is the error a recorded failed call answers with: the refusal the
// tool answered, its envelope included, so a classified failure replays as one
// (#2032). A call recorded before the envelope was kept answers with the
// generic one the platform gives an unclassified tool failure.
func (c *Call) failure() error {
	if c.Refusal != nil {
		return scriptsession.NewRefusal(c.Error, c.Refusal)
	}
	return scriptsession.NewRefusal(c.Error, map[string]any{"code": "tool_error", "category": "tool_error", "message": c.Error})
}

// HostValue answers a value the run read from the host rather than from a tool
// -- the time it had left (#2004) -- from the recording, in the order the run
// read it. It is not a call the run made, so it is not among Made.
func (r *Replay) HostValue(name string) (map[string]any, error) {
	args := map[string]any{}
	c, err := r.next(ToolKey(name, args), DescribeCall(name, args))
	if err != nil {
		return nil, err
	}
	return cloneMap(c.Out), nil
}

// Exporter is the writer an execution replaying the recording uses: nil when
// the recorded run previewed its outputs, so the replay previews them too, and
// otherwise one answering each write with what the run's writer answered.
func (r *Replay) Exporter() scriptrun.Exporter {
	if r.rec.Preview {
		return nil
	}
	return replayExporter{r}
}

type replayExporter struct{ r *Replay }

// Export answers a write with what the run's writer answered.
func (e replayExporter) Export(_ context.Context, req scriptrun.ExportRequest) (*scriptrun.ExportResult, error) {
	return e.r.output(ExportKey(req), fmt.Sprintf("platform.export(%q)", req.Name))
}

// PublishData answers a refresh with what the run's writer answered.
func (e replayExporter) PublishData(_ context.Context, req scriptrun.PublishRequest) (*scriptrun.ExportResult, error) {
	return e.r.output(PublishKey(req), fmt.Sprintf("platform.publish_data(%q)", req.Name))
}

func (r *Replay) output(key, describe string) (*scriptrun.ExportResult, error) {
	c, err := r.next(key, describe)
	if err != nil {
		return nil, err
	}
	if c.Error != "" {
		r.refused = append(r.refused, refusedCall{text: c.Error})
		return nil, errors.New(c.Error)
	}
	if c.Output == nil {
		return &scriptrun.ExportResult{}, nil
	}
	out := *c.Output
	return &out, nil
}

// DescribeCall names a tool call the way the script wrote it: a query by its
// SQL, anything else by its tool and arguments.
func DescribeCall(tool string, args map[string]any) string {
	if sql, ok := args["sql"].(string); ok && tool == scriptrun.ToolQuery {
		return fmt.Sprintf("platform.query(%q)", strings.TrimSpace(sql))
	}
	b, err := json.Marshal(args)
	if err != nil {
		return fmt.Sprintf("platform.call(%q)", tool)
	}
	return fmt.Sprintf("platform.call(%q, %s)", tool, b)
}

// cloneMap copies a recorded answer so an execution that changes the value it
// was handed cannot change what the next replay of the same call answers.
func cloneMap(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return m
	}
	out, err := jsonnum.Unmarshal(b)
	if err != nil {
		return m
	}
	return out
}
