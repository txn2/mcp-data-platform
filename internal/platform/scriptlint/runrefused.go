package scriptlint

import (
	"go.starlark.net/syntax"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptdialect"
	"github.com/txn2/mcp-data-platform/internal/runrefusal"
)

// RuleRunRefused refuses a call the source shows that no run may make (#2961):
// it passes a test that answers for it, and fails the first run that reaches
// it.
const RuleRunRefused = "call-a-run-may-not-make"

// runRefused reports c when its literal tool and command are ones a run may
// never call. What a script computes is refused when it runs.
func (h *hostScan) runRefused(c *syntax.CallExpr) {
	why := h.refusal(c)
	if why == "" {
		return
	}
	call := runrefusal.Named(why)
	h.l.add(finding{
		rule: RuleRunRefused, line: line(c), key: call,
		message: call + " is a call no script run may make, so the run fails when it reaches this line",
		hint:    "A run is refused it: " + why,
	})
}

// refusal is why a run may not make the call c's literal tool and arguments
// describe, "" when it may or they are computed.
func (h *hostScan) refusal(c *syntax.CallExpr) string {
	tool, ok := h.l.knownText(callArg(c, "tool", 0))
	if !ok {
		return ""
	}
	args := callArg(c, "args", 1)
	if args == nil {
		return runrefusal.Reason(tool, nil)
	}
	for _, e := range resolved(args, h.assigned) {
		known := map[string]any{}
		for _, name := range runrefusal.Arguments() {
			if text, ok := h.l.knownText(dictEntry(e, name)); ok {
				known[name] = text
			}
		}
		if why := runrefusal.Reason(tool, known); why != "" {
			return why
		}
	}
	return runrefusal.Reason(tool, nil)
}

// RunRefused is the calls no run may make that source already shows, in
// platform.call and in the answers its tests declare, each with how often. An
// edit of a script saved before the rule is held to what it adds.
func RunRefused(source string) map[string]int {
	out := map[string]int{}
	file, err := scriptdialect.Parse(source, isPredeclared)
	if err != nil {
		return out
	}
	l := newLinter(file)
	h := &hostScan{l: l, assigned: l.assignments()}
	syntax.Walk(file, func(n syntax.Node) bool {
		c, ok := n.(*syntax.CallExpr)
		if !ok {
			return true
		}
		if why := h.refusal(c); why != "" && (isPlatformMember(c, memberCall) || declaresAnswer(c)) {
			call := runrefusal.Named(why)
			if _, seen := out[call]; !seen {
				out[call] = 0
			}
			if isPlatformMember(c, memberCall) {
				out[call]++
			}
		}
		return true
	})
	return out
}

// declaresAnswer reports whether c is testing.answer or testing.answers.
func declaresAnswer(c *syntax.CallExpr) bool {
	dot, ok := c.Fn.(*syntax.DotExpr)
	return ok && isName(dot.X, "testing") && (dot.Name.Name == "answer" || dot.Name.Name == "answers")
}

// tolerate turns a source's refused calls that the saved source already made
// into warnings, as many of each as it made.
func tolerate(found []finding, previous string) {
	if previous == "" {
		return
	}
	had := RunRefused(previous)
	for i := range found {
		f := &found[i]
		if f.rule == RuleRunRefused && had[f.key] > 0 {
			had[f.key]--
			f.warn = true
		}
	}
}
