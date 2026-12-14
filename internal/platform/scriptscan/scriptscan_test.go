package scriptscan

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"go.starlark.net/starlark"

	"github.com/txn2/mcp-data-platform/internal/filescan"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
)

// fakeScanner finds every file that contains "bad" infected.
type fakeScanner struct{ scanned []string }

func (f *fakeScanner) Scan(_ context.Context, source string, data []byte) filescan.Result {
	f.scanned = append(f.scanned, source+":"+string(data))
	if strings.Contains(string(data), "bad") {
		return filescan.Result{Verdict: filescan.VerdictInfected, Signature: "Bad.File"}
	}
	return filescan.Result{Verdict: filescan.VerdictClean}
}

// fakeCalls answers calls by name, and keeps the arguments it was sent.
type fakeCalls struct {
	answers map[string]map[string]any
	err     error
	args    []map[string]any
}

func (f *fakeCalls) CallTool(_ context.Context, name string, args map[string]any) (map[string]any, error) {
	f.args = append(f.args, args)
	if f.err != nil {
		return nil, f.err
	}
	return f.answers[name], nil
}

// eval runs one expression with the member bound.
func eval(t *testing.T, h Host, src string) (map[string]string, error) {
	t.Helper()
	h.Ctx = t.Context()
	v, err := starlark.Eval(&starlark.Thread{}, "test", src, starlark.StringDict{"scan": starlark.NewBuiltin(Capability, h.Scan)}) //nolint:staticcheck // the test evaluates one expression
	if err != nil {
		return nil, fmt.Errorf("eval: %w", err)
	}
	out := map[string]string{}
	d, ok := v.(*starlark.Dict)
	if !ok {
		t.Fatalf("scan answered a %s", v.Type())
	}
	for _, kv := range d.Items() {
		k, _ := starlark.AsString(kv[0])
		out[k], _ = starlark.AsString(kv[1])
	}
	return out, nil
}

func read(content string) *fakeCalls {
	return &fakeCalls{answers: map[string]map[string]any{scriptsession.ResourceRead: {"content": base64.StdEncoding.EncodeToString([]byte(content))}}}
}

func TestScan_InARun(t *testing.T) {
	const ref = "mcp:resource:r1"
	for name, tc := range map[string]struct {
		src, verdict, signature, scanned string
		calls                            *fakeCalls
		kept                             []string
	}{
		"bytes":    {src: `scan(b"a bad file")`, verdict: "infected", signature: "Bad.File", scanned: "script:a bad file", kept: []string{"size", "sha256"}},
		"text":     {src: `scan(content="fine")`, verdict: "clean", scanned: "script:fine", kept: []string{"size", "sha256"}},
		"resource": {src: `scan(resource=" ` + ref + ` ")`, verdict: "infected", signature: "Bad.File", scanned: "script:bad", calls: read("bad"), kept: []string{"resource"}},
	} {
		t.Run(name, func(t *testing.T) {
			scanner, calls := &fakeScanner{}, tc.calls
			if calls == nil {
				calls = &fakeCalls{}
			}
			var tool string
			var args, answer map[string]any
			got, err := eval(t, Host{Scanner: scanner, Calls: calls, Record: func(name string, a, out map[string]any, _ error) {
				tool, args, answer = name, a, out
			}}, tc.src)
			if err != nil {
				t.Fatal(err)
			}
			if want := map[string]string{"verdict": tc.verdict, "signature": tc.signature, "message": ""}; !reflect.DeepEqual(got, want) {
				t.Errorf("scan = %v, want %v", got, want)
			}
			if !reflect.DeepEqual(scanner.scanned, []string{tc.scanned}) {
				t.Errorf("scanned %q", scanner.scanned)
			}
			if tool != Capability || answer["verdict"] != tc.verdict || len(args) != len(tc.kept) {
				t.Errorf("recorded %s %v -> %v", tool, args, answer)
			}
			for _, k := range tc.kept {
				if _, ok := args[k]; !ok {
					t.Errorf("the recording keeps no %s: %v", k, args)
				}
			}
			if s := fmt.Sprint(args, answer); strings.Contains(s, "bad") || strings.Contains(s, base64.StdEncoding.EncodeToString([]byte("bad"))) {
				t.Errorf("the recording keeps the file: %s", s)
			}
		})
	}
}

// Whatever keeps a scan from a verdict is the verdict error, and the script
// goes on.
func TestScan_NeverCleanWithoutAVerdict(t *testing.T) {
	for name, tc := range map[string]struct {
		h         Host
		src, want string
	}{
		"no scanner":            {Host{}, `scan(b"x")`, "no file scanner is set"},
		"an unreadable one":     {Host{Scanner: &fakeScanner{}, Calls: &fakeCalls{err: errors.New("no resource the run can read is at mcp://x")}}, `scan(resource="mcp://x")`, "no resource the run can read is at mcp://x"},
		"a read with nothing":   {Host{Scanner: &fakeScanner{}, Calls: &fakeCalls{}}, `scan(resource="mcp://x")`, "the resource's content could not be read"},
		"a read not in base64":  {Host{Scanner: &fakeScanner{}, Calls: &fakeCalls{answers: map[string]map[string]any{scriptsession.ResourceRead: {"content": "%"}}}}, `scan(resource="mcp://x")`, "the resource's content could not be read"},
		"nothing to read it by": {Host{Scanner: &fakeScanner{}}, `scan(resource="mcp://x")`, "resources cannot be read here"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := eval(t, tc.h, tc.src)
			if err != nil || got["verdict"] != "error" || got["message"] != tc.want {
				t.Errorf("scan = %v, %v", got, err)
			}
		})
	}
}

func TestScan_Arguments(t *testing.T) {
	for _, src := range []string{`scan()`, `scan(None)`, `scan(b"x", resource="mcp://x")`, `scan(3)`, `scan(b"x", "a", "b")`} {
		if got, err := eval(t, Host{Scanner: &fakeScanner{}}, src); err == nil || !strings.Contains(err.Error(), Capability) {
			t.Errorf("%s = %v, %v", src, got, err)
		}
	}
}

func TestScan_InATest(t *testing.T) {
	answers := func(a map[string]any) *fakeCalls {
		return &fakeCalls{answers: map[string]map[string]any{Capability: a}}
	}
	scanner := &fakeScanner{}
	calls := answers(map[string]any{"verdict": "infected", "signature": "Declared"})
	got, err := eval(t, Host{Testing: true, Calls: calls, Scanner: scanner}, `scan(b"x")`)
	if err != nil || got["verdict"] != "infected" || got["signature"] != "Declared" || got["message"] != "" {
		t.Errorf("scan = %v, %v", got, err)
	}
	if len(scanner.scanned) != 0 {
		t.Error("a test reached the scanner")
	}
	if calls.args[0]["size"] != 1 {
		t.Errorf("a declared answer is matched on %v", calls.args[0])
	}
	for name, h := range map[string]Host{
		"a verdict no scan gives": {Testing: true, Calls: answers(map[string]any{"verdict": "ok"})},
		"no verdict":              {Testing: true, Calls: answers(nil)},
		"no answer":               {Testing: true, Calls: &fakeCalls{err: errors.New("nothing was recorded")}},
		"nothing to answer":       {Testing: true},
	} {
		if got, err := eval(t, h, `scan(b"x")`); err == nil {
			t.Errorf("%s: scan = %v", name, got)
		}
	}
}
