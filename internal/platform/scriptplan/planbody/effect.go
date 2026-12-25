// Package planbody is what a planned automation run holds (#2438): each write
// it would make, the counts an approval covers, what the script is answered in
// a write's place, and the files it would write, serialized.
package planbody

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/platform/callhandler"
	"github.com/txn2/mcp-data-platform/internal/platform/callrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptnotify"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptout"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/internal/scriptcallsite"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// The kinds of thing a planned run would do.
const (
	KindCall     = "call"
	KindDatabase = "database"
	kindOutput   = approval.GroupOutput
	kindMessage  = "message"
	kindState    = "state"
	KindOther    = "other"
)

// Effect is one thing a run would do, held as it is sent.
type Effect struct {
	Kind       string `json:"kind"`
	Tool       string `json:"tool,omitempty"`
	Operation  string `json:"operation"`
	Route      string `json:"route,omitempty"`
	Connection string `json:"connection,omitempty"`
	Items      int    `json:"items"`
	// Args are the call's arguments as the script sent them, its stored
	// secrets still placeholders.
	Args json.RawMessage `json:"args,omitempty"`
	// Files is the version of each stored file the call names (#3201), by
	// reference: a file saved again while the plan waits is not what is sent.
	Files map[string]int `json:"files,omitempty"`
	// Site is where in the script the call was made.
	Site   []string `json:"site,omitempty"`
	Output *Output  `json:"output,omitempty"`

	// Runs is what the policies said of it when the plan was made, and Forget
	// drops what they counted.
	Runs   []audit.HandlerRun `json:"-"`
	Forget func()             `json:"-"`
}

// Output is a file the run would write, serialized.
type Output struct {
	// Token stands for what writing the file will name it: the script was
	// handed it, and a later effect may carry it.
	Token       string                    `json:"token"`
	Name        string                    `json:"name"`
	Format      string                    `json:"format,omitempty"`
	Destination script.Destination        `json:"destination"`
	Key         string                    `json:"key,omitempty"`
	Library     scriptrun.ResourceLibrary `json:"library"`
	Index       string                    `json:"index,omitempty"`
	Tags        []string                  `json:"tags,omitempty"`
	Metadata    map[string]any            `json:"metadata,omitempty"`
	Document    bool                      `json:"document,omitempty"`
	Rows        int                       `json:"rows"`
	Data        []byte                    `json:"data"`
	Identity    scriptout.Identity        `json:"identity"`
	// Refresh is a publish_data payload rather than a file.
	Refresh bool `json:"refresh,omitempty"`
}

// overhead is what an effect weighs beside its arguments.
const overhead = 256

// Size is what keeping e costs.
func (e *Effect) Size() int {
	n := overhead + len(e.Args)
	if e.Output != nil {
		n += len(e.Output.Data)
	}
	return n
}

// group is the operation e counts under.
func (e *Effect) group() approval.PlanGroup {
	return approval.PlanGroup{Kind: e.Kind, Operation: e.Operation, Route: e.Route, Connection: e.Connection}
}

// Title names e as a person reads it.
func (e *Effect) Title() string {
	if e.Connection == "" {
		return e.Operation
	}
	return e.Operation + " on " + e.Connection
}

// kindOf is the kind of a tool call: one to a connection, a message, or a
// change to something the platform holds.
func kindOf(c *callhandler.Call) string {
	switch {
	case c.Connection != "":
		return KindCall
	case c.Tool == scriptnotify.Tool:
		return kindMessage
	}
	return KindOther
}

// Tally counts effects by operation, in the order the run first did each.
type Tally []approval.PlanGroup

// at is where e's operation is in t, or -1.
func (t Tally) at(e *Effect) int {
	g := e.group()
	for i := range t {
		if t[i].Kind == g.Kind && t[i].Operation == g.Operation && t[i].Connection == g.Connection {
			return i
		}
	}
	return -1
}

// Add counts one more e.
func (t Tally) Add(e *Effect) Tally {
	i := t.at(e)
	if i < 0 {
		t, i = append(t, e.group()), len(t)
	}
	t[i].Calls++
	t[i].Items += e.Items
	return t
}

// Calls totals what t counts to connections.
func (t Tally) Calls() (calls, items int) {
	for _, g := range t {
		if g.Kind == KindCall {
			calls += g.Calls
			items += g.Items
		}
	}
	return calls, items
}

// Connections names each connection t's calls go to.
func (t Tally) Connections() string {
	var out []string
	seen := map[string]bool{}
	for _, g := range t {
		if g.Kind == KindCall && !seen[g.Connection] {
			seen[g.Connection] = true
			out = append(out, g.Connection)
		}
	}
	return strings.Join(out, ", ")
}

const wholePercent = 100

// Raised is t with each count raised by margin percent, rounded down: what a
// script that runs again may do.
func (t Tally) Raised(margin int) Tally {
	out := make(Tally, len(t))
	for i, g := range t {
		g.Calls += g.Calls * margin / wholePercent
		g.Items += g.Items * margin / wholePercent
		out[i] = g
	}
	return out
}

// Admits reports whether one more e, after what done counts, is within t. An
// operation t does not name is not.
func (t Tally) Admits(done Tally, e *Effect) bool {
	i := t.at(e)
	if i < 0 {
		return false
	}
	calls, items := 1, e.Items
	if j := done.at(e); j >= 0 {
		calls, items = calls+done[j].Calls, items+done[j].Items
	}
	return calls <= t[i].Calls && items <= t[i].Items
}

// Payload is what a plan keeps sealed: its effects, and what the script ended
// with, which the run that sends them commits.
type Payload struct {
	Effects    []Effect           `json:"effects"`
	State      *script.StateWrite `json:"state,omitempty"`
	Checkpoint *script.StateWrite `json:"checkpoint,omitempty"`
	Result     json.RawMessage    `json:"result,omitempty"`
}

// Tally counts everything the payload would do.
func (p *Payload) Tally() Tally {
	var t Tally
	for i := range p.Effects {
		t = t.Add(&p.Effects[i])
	}
	if p.State != nil || p.Checkpoint != nil {
		t = t.Add(&Effect{Kind: kindState, Operation: "save_state", Items: 1})
	}
	return t
}

// Limits is what a plan's approval allows a script that runs again.
type Limits struct {
	Groups Tally `json:"groups"`
}

// Digest is the hash an approval is given to: the plan's mode, its limits and
// its sealed text as it was before it was sealed.
func Digest(mode string, l Limits, text []byte) (string, error) {
	raw, err := json.Marshal(l)
	if err != nil {
		return "", fmt.Errorf("encoding the plan's limits: %w", err)
	}
	h := sha256.New()
	for _, part := range [][]byte{[]byte(mode), raw, text} {
		_, _ = fmt.Fprintf(h, "%d:", len(part))
		_, _ = h.Write(part)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Decode reads JSON a plan holds, every number as it was written.
func Decode(raw []byte, into any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(into); err != nil {
		return fmt.Errorf("reading what the plan holds: %w", err)
	}
	return nil
}

// NamesLost reports whether anything after the first sent effects names a file
// one of them wrote: only the attempt that wrote it knows what it was named.
func (p *Payload) NamesLost(sent int) bool {
	rest, err := json.Marshal(Payload{Effects: p.Effects[min(sent, len(p.Effects)):], State: p.State, Checkpoint: p.Checkpoint, Result: p.Result})
	for i := range p.Effects[:min(sent, len(p.Effects))] {
		if o := p.Effects[i].Output; o != nil && (err != nil || bytes.Contains(rest, []byte(o.Token))) {
			return true
		}
	}
	return false
}

// FilesNamed is every stored file a call's arguments name, each by its
// canonical reference.
func FilesNamed(args map[string]any) []string {
	refs := filesIn(args, "")
	for i, ref := range refs {
		refs[i] = refscheme.Canon(strings.TrimSpace(ref))
	}
	return refs
}

// filesIn is every stored file a call's arguments name: body_ref, and
// content_ref in a part of its body.
func filesIn(v any, key string) []string {
	var out []string
	switch t := v.(type) {
	case string:
		if (key == "body_ref" || key == "content_ref") && strings.TrimSpace(t) != "" {
			out = append(out, t)
		}
	case map[string]any:
		for k, e := range t {
			out = append(out, filesIn(e, k)...)
		}
	case []any:
		for _, e := range t {
			out = append(out, filesIn(e, "")...)
		}
	}
	return out
}

// Of is a call as the plan records it.
func Of(w *callrun.Write) Effect {
	c := w.Call
	e := Effect{
		Kind: kindOf(c), Tool: c.Tool, Operation: c.Operation, Connection: c.Connection,
		Items: w.Items, Args: withoutSession(w.Raw), Site: scriptcallsite.FromMeta(w.Meta),
	}
	if c.Method != "" && c.Path != "" {
		e.Route = c.Method + " " + c.Path
	}
	if e.Operation == "" || e.Operation == c.Tool {
		e.Operation = w.Label
	}
	return e
}

// withoutSession is a call's arguments less the session it was made in, which
// the run that sends it has its own of.
func withoutSession(raw json.RawMessage) json.RawMessage {
	var args map[string]json.RawMessage
	if json.Unmarshal(raw, &args) != nil {
		return slices.Clone(raw)
	}
	if _, ok := args[argSession]; !ok {
		return slices.Clone(raw)
	}
	delete(args, argSession)
	out, err := json.Marshal(args)
	if err != nil {
		return slices.Clone(raw)
	}
	return out
}

// argSession is the argument that names the session a call is made in.
const argSession = "session_id"
