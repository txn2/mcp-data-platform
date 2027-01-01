package gates

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// semgrepDiffScript and relayRule are the gate under test and the rule #2018
// added to it.
const (
	semgrepDiffScript = "scripts/semgrep-diff.py"
	relayRule         = ".semgrep-diff/go-relay.yml"
)

// requireSemgrep returns when semgrep is on PATH. `make verify` runs
// semgrep-diff, so a machine running verify has it; CI's unit job does not
// install it, and there the test is skipped rather than failed. A local run
// without it fails, so a missing binary cannot read as a green rule.
func requireSemgrep(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("semgrep"); err == nil {
		return
	}
	if os.Getenv("GITHUB_ACTIONS") != "" {
		t.Skip("semgrep is not installed on this CI runner; make verify runs this test locally")
	}
	t.Fatal("semgrep is not on PATH; make semgrep-diff and this test need it")
}

// relayBase is a handler file that already holds a deliberate relay, the
// shape internal/platform/utilhandler/fetch.go has today.
const relayBase = `package h

import (
	"io"
	"net/http"
)

func relay(w http.ResponseWriter, resp *http.Response) {
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}
`

// pdfRefusal2017 is the #2017 shape: a refused in-process read answered with
// the recorded headers and body.
const pdfRefusal2017 = relayBase + `
type documentRecorder struct {
	header http.Header
	status int
	body   bytesBuffer
}

type bytesBuffer struct{ b []byte }

func (b *bytesBuffer) Bytes() []byte { return b.b }

func refuse(w http.ResponseWriter, rec *documentRecorder) {
	for name, values := range rec.header {
		if name != "Content-Length" {
			w.Header()[name] = values
		}
	}
	w.WriteHeader(rec.status)
	_, _ = w.Write(rec.body.Bytes())
}
`

// pdfRefusalFixed is the fix #2017 shipped: a fixed allowlist of headers and
// the status alone, through http.Error and the platform's own text.
const pdfRefusalFixed = relayBase + `
var relayedHeaders = []string{"Retry-After", "WWW-Authenticate", "Location"}

func refuse(w http.ResponseWriter, header http.Header, code int) {
	for _, name := range relayedHeaders {
		if v := header.Get(name); v != "" {
			w.Header().Set(name, v)
		}
	}
	http.Error(w, "The document could not be read: "+http.StatusText(code)+".", code)
}
`

// upstreamRead is an upstream body read whole and written, and an upstream
// header map copied wholesale.
const upstreamRead = relayBase + `
func readAndRelay(w http.ResponseWriter, resp *http.Response) {
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return
	}
	for k, vs := range resp.Header {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	_, _ = w.Write(data)
}
`

// TestSemgrepDiffRefusesARelayedBody holds the #2018 rule to the #2017 shape
// through the real gate script, and to the scoping that keeps a relay already
// on main from firing when its line did not change.
func TestSemgrepDiffRefusesARelayedBody(t *testing.T) {
	requireSemgrep(t)
	// #nosec G304 -- relayRule is this package's constant rule path.
	rule, err := os.ReadFile(filepath.Join("..", "..", relayRule))
	require(t, err)

	cases := []struct {
		name   string
		change string
		expect expect
	}{
		{
			name:   "the #2017 shape is refused, body and headers both",
			change: pdfRefusal2017,
			expect: expect{want: []string{"[relayed-response-body]", "[relayed-response-headers]", "blobserve.Serve"}},
		},
		{
			name:   "an upstream body read whole, and its header map copied, is refused",
			change: upstreamRead,
			expect: expect{want: []string{"[relayed-response-body]", "[relayed-response-headers]"}},
		},
		{
			name:   "the fix #2017 shipped passes",
			change: pdfRefusalFixed,
			expect: expect{pass: true, mustNot: []string{"[relayed-response-"}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := newGitRepo(t, semgrepDiffScript, map[string]string{
				relayRule:         string(rule),
				"internal/h/h.go": relayBase,
			})
			writeFile(t, root, "internal/h/h.go", tc.change)
			out, passed := runScript(t, root, []string{semgrepDiffScript, relayRule}, nil)
			assertOutput(t, out, passed, tc.expect)
		})
	}
}

// TestRelayRuleSparesTheSanctionedWriters runs the rule over whole files that
// serve foreign bytes on purpose -- blobserve, the API gateway's raw
// passthrough on both sides, and the PDF route as #2017 left it -- and
// requires no finding, so an edit to any of them is not refused for the shape
// it was built to avoid.
func TestRelayRuleSparesTheSanctionedWriters(t *testing.T) {
	requireSemgrep(t)
	files := []string{
		"pkg/blobserve/blobserve.go",
		"pkg/toolkits/apigateway/raw.go",
		"internal/httpserver/gatewayhttp/handler.go",
		"internal/httpserver/pdfhttp/pdfhttp.go",
	}
	args := append([]string{"scan", "--config", relayRule, "--json", "--quiet", "--"}, files...)
	cmd := exec.CommandContext(t.Context(), "semgrep", args...) //nolint:gosec // fixed binary, constant arguments
	cmd.Dir = filepath.Join("..", "..")
	out, err := cmd.Output()
	require(t, err)
	var report struct {
		Results []struct {
			CheckID string `json:"check_id"`
			Path    string `json:"path"`
			Start   struct {
				Line int `json:"line"`
			} `json:"start"`
		} `json:"results"`
		Errors []json.RawMessage `json:"errors"`
	}
	require(t, json.Unmarshal(out, &report))
	if len(report.Errors) > 0 {
		t.Fatalf("semgrep reported errors: %s", report.Errors)
	}
	for _, r := range report.Results {
		t.Errorf("%s:%d: %s fires on a sanctioned writer", r.Path, r.Start.Line, r.CheckID)
	}
}

// TestSemgrepDiffRunsEveryRuleFile pins that make semgrep-diff hands the
// script the rule directory, so a rule file added beside the others is run
// rather than sitting unread until someone edits the Makefile.
func TestSemgrepDiffRunsEveryRuleFile(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "Makefile"))
	require(t, err)
	if indexOf(recipe(t, string(raw), "semgrep-diff"), "scripts/semgrep-diff.py .semgrep-diff/") < 0 {
		t.Error("make semgrep-diff does not run the whole .semgrep-diff/ directory")
	}
}

// slogRule is the .semgrep/ rule #2145 was filed on: verify-static refused a
// new slog.Warn in a function holding ctx after every pre-gate had passed.
const slogRule = ".semgrep/go-slog-context.yml"

// slogBase is a webhook file that logs with its context, as the rule asks.
const slogBase = `package wh

import (
	"context"
	"log/slog"
)

func drain(ctx context.Context) {
	slog.InfoContext(ctx, "drained")
}
`

// slogWarnInCtx adds the #2145 shape on line 11: a context-less slog.Warn in a
// function that has a context.
const slogWarnInCtx = `package wh

import (
	"context"
	"log/slog"
)

func drain(ctx context.Context) {
	slog.InfoContext(ctx, "drained")
	_ = ctx
	slog.Warn("drain slow")
}
`

// TestSemgrepChangedRefusesTheBranchsFindings holds make semgrep-changed to
// #2145: the .semgrep/ rules run over the files a branch changed, tracked or
// not yet added, and name the rule and the line.
func TestSemgrepChangedRefusesTheBranchsFindings(t *testing.T) {
	requireSemgrep(t)
	// #nosec G304 -- slogRule is this package's constant rule path.
	rule, err := os.ReadFile(filepath.Join("..", "..", slogRule))
	require(t, err)
	const tracked, added = "internal/webhook/wh/wh.go", "internal/webhook/wh/new.go"

	cases := []struct {
		name   string
		write  map[string]string
		expect expect
	}{
		{
			name:   "a slog.Warn added to a tracked file is refused",
			write:  map[string]string{tracked: slogWarnInCtx},
			expect: expect{want: []string{tracked + ":11:", "[slog-without-context-in-context-function]"}},
		},
		{
			name:   "a new file git does not track yet is scanned",
			write:  map[string]string{added: slogWarnInCtx},
			expect: expect{want: []string{added + ":11:", "[slog-without-context-in-context-function]"}},
		},
		{
			name:   "a change that logs with its context passes",
			write:  map[string]string{tracked: slogBase + "\nfunc other(ctx context.Context) { slog.WarnContext(ctx, \"x\") }\n"},
			expect: expect{pass: true, mustNot: []string{"[slog-without-context"}},
		},
		{
			name:   "an exception by the rule's last part alone, which CI's Semgrep does not honor, is refused",
			write:  map[string]string{tracked: strings.Replace(slogWarnInCtx, "\tslog.Warn(", "\t// nosemgrep: slog-without-context-in-context-function -- a reason\n\tslog.Warn(", 1)},
			expect: expect{want: []string{tracked + ":11: write nosemgrep: semgrep.slog-without-context-in-context-function"}},
		},
		{
			name:   "an exception by the whole name passes",
			write:  map[string]string{tracked: strings.Replace(slogWarnInCtx, "\tslog.Warn(", "\t// nosemgrep: semgrep.slog-without-context-in-context-function -- a reason\n\tslog.Warn(", 1)},
			expect: expect{pass: true},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := newGitRepo(t, semgrepDiffScript, map[string]string{
				slogRule: string(rule),
				tracked:  slogBase,
			})
			for rel, body := range tc.write {
				writeFile(t, root, rel, body)
			}
			out, passed := runScript(t, root, []string{semgrepDiffScript, "--whole-files", ".semgrep/"}, nil)
			assertOutput(t, out, passed, tc.expect)
		})
	}
}

// TestSemgrepChangedRunsEveryRuleFile pins that make semgrep-changed hands the
// script every config make semgrep scans the whole tree with, whole-file
// scoped. p/golang was missing from it, so an open-redirect finding on a new
// http.Redirect passed every cheap gate and failed verify (#2339).
func TestSemgrepChangedRunsEveryRuleFile(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "Makefile"))
	require(t, err)
	whole := strings.Join(recipe(t, string(raw), "semgrep"), "\n")
	configs := regexp.MustCompile(`--config (\S+)`).FindAllStringSubmatch(whole, -1)
	if len(configs) < 2 {
		t.Fatalf("make semgrep names %d configs, want p/golang and .semgrep/: %s", len(configs), whole)
	}
	changed := strings.Join(recipe(t, string(raw), "semgrep-changed"), "\n")
	if !strings.Contains(changed, "scripts/semgrep-diff.py --whole-files ") {
		t.Fatalf("make semgrep-changed does not run the script whole-file: %s", changed)
	}
	for _, c := range configs {
		if !strings.Contains(changed, " "+c[1]) {
			t.Errorf("make semgrep scans with %s and make semgrep-changed does not", c[1])
		}
	}
}

// redirectRule stands in for p/golang's open-redirect rule, which the
// registry serves and a test cannot fetch offline.
const redirectRule = `rules:
  - id: redirect-from-request
    languages: [go]
    severity: ERROR
    message: redirect target read from the request
    pattern: http.Redirect($W, $R, $R.URL.Query().Get(...), $C)
`

// redirectFile adds, on line 6, an http.Redirect to a target the request names.
const redirectFile = `package wh

import "net/http"

func back(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, r.URL.Query().Get("next"), http.StatusFound)
}
`

// TestSemgrepChangedRunsEveryConfigItIsGiven holds the script to reporting the
// findings of every config named, not only the first (#2339).
func TestSemgrepChangedRunsEveryConfigItIsGiven(t *testing.T) {
	requireSemgrep(t)
	// #nosec G304 -- slogRule is this package's constant rule path.
	rule, err := os.ReadFile(filepath.Join("..", "..", slogRule))
	require(t, err)
	const tracked, added = "internal/webhook/wh/wh.go", "internal/webhook/wh/back.go"
	root := newGitRepo(t, semgrepDiffScript, map[string]string{
		slogRule:             string(rule),
		"rules/redirect.yml": redirectRule,
		tracked:              slogBase,
	})
	writeFile(t, root, tracked, slogWarnInCtx)
	writeFile(t, root, added, redirectFile)
	out, passed := runScript(t, root, []string{semgrepDiffScript, "--whole-files", "rules/redirect.yml", ".semgrep/"}, nil)
	assertOutput(t, out, passed, expect{want: []string{
		added + ":6:", "[redirect-from-request]",
		tracked + ":11:", "[slog-without-context-in-context-function]",
	}})
}

// TestSemgrepChangedSkipsWhatTheTreeScanSkips holds make semgrep-changed to
// make semgrep's scope (#2478): a changed test file whose finding the
// whole-tree scan does not report passes, and the same finding in a changed
// production file still fails.
func TestSemgrepChangedSkipsWhatTheTreeScanSkips(t *testing.T) {
	requireSemgrep(t)
	const prod, test = "internal/webhook/wh/back.go", "internal/webhook/wh/back_test.go"
	cases := []struct {
		name   string
		path   string
		expect expect
	}{
		{
			name:   "a finding in a changed test file the tree scan skips passes",
			path:   test,
			expect: expect{pass: true, mustNot: []string{"[redirect-from-request]"}},
		},
		{
			name:   "the same finding in a changed production file fails",
			path:   prod,
			expect: expect{want: []string{prod + ":6:", "[redirect-from-request]"}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := newGitRepo(t, semgrepDiffScript, map[string]string{
				"rules/redirect.yml": redirectRule,
				tc.path:              redirectFile,
			})
			writeFile(t, root, tc.path, redirectFile+"\nfunc more() {}\n")
			out, passed := runScript(t, root, []string{semgrepDiffScript, "--whole-files", "rules/redirect.yml"}, nil)
			assertOutput(t, out, passed, tc.expect)
		})
	}
}
