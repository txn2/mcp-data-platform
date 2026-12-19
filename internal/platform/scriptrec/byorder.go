package scriptrec

import (
	"errors"
	"fmt"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/callargs"
	"github.com/txn2/mcp-data-platform/internal/cfgmap"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
)

// argConnection is the argument naming the connection a call is on.
const argConnection = "connection"

// withhold leaves out of c what call does not keep: its arguments, what its
// answer repeats of them, and a failure's message, which can quote them
// (#3183). A successful answer stays, since a replay answers with it.
func (r *Recorder) withhold(c *Call, call *callargs.Call, out map[string]any, cause error) {
	c.ArgumentsNotKept = true
	c.Args, c.Key = call.Row, ToolKey(c.Tool, call.Row)
	if cause == nil {
		c.Out = call.Answer(out)
	} else {
		var refusal *scriptsession.RefusalError
		if !errors.As(cause, &refusal) || !refusal.Stored {
			c.Error = call.Failure(0)
		}
		c.Refusal = classified(c.Refusal, c.Error)
	}
	if call.Connection == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !slices.Contains(r.notKeptOn, call.Connection) {
		r.notKeptOn = append(r.notKeptOn, call.Connection)
	}
}

// classified is the class of a refusal with the stored sentence for its
// message, nil for a failure that carried no envelope.
func classified(env map[string]any, message string) map[string]any {
	if env == nil {
		return nil
	}
	kept := map[string]any{"message": message}
	for _, k := range []string{"code", "category", "retryable", "retry_after_seconds", "upstream_status"} {
		if v, ok := env[k]; ok {
			kept[k] = v
		}
	}
	return kept
}

// NotKeptOn is Meta.ArgumentsNotKeptOn read from a recording itself, for one
// carried in from another deployment; [] for one that does not read.
func NotKeptOn(data []byte) []string {
	out := []string{}
	rec, err := Decode(data)
	if err != nil {
		return out
	}
	for _, c := range rec.Calls {
		if on := cfgmap.String(c.Args, argConnection); c.ArgumentsNotKept && on != "" && !slices.Contains(out, on) {
			out = append(out, on)
		}
	}
	return out
}

// argumentsNotKeptOn lists the connections, [] for none.
func (r *Recorder) argumentsNotKeptOn() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string{}, r.notKeptOn...)
}

// answerTo is the recorded call answering a tool call: the one recorded with
// the same arguments, and for a call recorded without them the next one to the
// same operation on the same connection.
func (r *Replay) answerTo(name string, args map[string]any) (*Call, error) {
	key := ToolKey(name, args)
	if !r.holdsKey(key) {
		if i, ok := r.byOrder(name, args); ok {
			r.usedAt[i] = true
			return &r.rec.Calls[i], nil
		}
		if held := r.notKeptOn(name, args); held > 0 && !r.lenient {
			return nil, &MissingError{Call: DescribeCall(name, args), ByOrder: r.byOrderMissing(name, args, held)}
		}
	}
	return r.next(key, DescribeCall(name, args))
}

// holdsKey reports whether an unused recorded call has key.
func (r *Replay) holdsKey(key string) bool {
	return slices.ContainsFunc(r.byID[key], func(i int) bool { return !r.usedAt[i] })
}

// byOrder is the first unused call recorded without its arguments that
// addresses what the call with args does.
func (r *Replay) byOrder(name string, args map[string]any) (int, bool) {
	for _, i := range r.byTool[name] {
		if c := r.rec.Calls[i]; c.ArgumentsNotKept && !r.usedAt[i] && callargs.Matches(c.Args, args) {
			return i, true
		}
	}
	return 0, false
}

// notKeptOn counts the calls the tool made to the connection args name that
// were recorded without their arguments.
func (r *Replay) notKeptOn(name string, args map[string]any) int {
	held := 0
	for _, i := range r.byTool[name] {
		if c := r.rec.Calls[i]; c.ArgumentsNotKept && cfgmap.String(c.Args, argConnection) == cfgmap.String(args, argConnection) {
			held++
		}
	}
	return held
}

// byOrderMissing says why none of the held calls answers one more.
func (r *Replay) byOrderMissing(name string, args map[string]any, held int) string {
	connection, made := cfgmap.String(args, argConnection), 1
	for _, m := range r.made {
		if m.Tool == name && cfgmap.String(m.Args, argConnection) == connection {
			made++
		}
	}
	calls := "calls"
	if held == 1 {
		calls = "call"
	}
	why := fmt.Sprintf("the test made %d", made)
	if made <= held {
		why = "none left is to the operation the test calls"
	}
	return fmt.Sprintf("%s on %s: the recording has %d %s to this connection and %s. "+
		"Its arguments are not kept, so calls are matched by their order.", name, connection, held, calls, why)
}
