package scenario

import (
	"strings"
	"testing"

	"github.com/txn2/mcp-data-platform/test/load/internal/report"
	"github.com/txn2/mcp-data-platform/test/load/internal/scrape"
	"github.com/txn2/mcp-data-platform/test/load/internal/stats"
)

func TestRegistryHasAllSpecifiedScenarios(t *testing.T) {
	want := []string{"audit-burst", "endpoint-appdb", "endpoint-bytes", "mcp-session-churn", "mcp-tool-call", "oauth-token", "portal-read", "site-busy", "site-idle", "site-serve", "soak"}
	got := Names()
	if len(got) != len(want) {
		t.Fatalf("scenario count = %d, want %d (%v)", len(got), len(want), got)
	}
	for i, n := range want {
		if got[i] != n {
			t.Errorf("Names()[%d] = %q, want %q", i, got[i], n)
		}
		sc, err := Get(n)
		if err != nil {
			t.Errorf("Get(%q): %v", n, err)
			continue
		}
		if sc.Name() != n {
			t.Errorf("scenario %q reports Name()=%q", n, sc.Name())
		}
		if sc.Description() == "" {
			t.Errorf("scenario %q has an empty description", n)
		}
	}
}

func TestGetUnknownScenario(t *testing.T) {
	if _, err := Get("nope"); err == nil {
		t.Error("expected an error for an unknown scenario")
	}
}

func TestErrorRateAssertion(t *testing.T) {
	rep := &report.Report{Operations: []stats.OpSummary{
		{Operation: "search", Count: 100, ErrorRate: 0.01},
	}}
	if a := errorRateAssertion(rep, "search", 0.02); !a.Passed {
		t.Errorf("expected pass at 1%% under 2%% threshold: %s", a.Message)
	}
	if a := errorRateAssertion(rep, "search", 0.005); a.Passed {
		t.Error("expected fail at 1% over 0.5% threshold")
	}
	if a := errorRateAssertion(rep, "missing", 0.5); a.Passed {
		t.Error("expected fail for an operation with no samples")
	}
}

func TestStabilityAssertion(t *testing.T) {
	mk := func(before, after float64) *report.Report {
		return &report.Report{Scrapes: []scrape.Snapshot{
			{Values: map[string]float64{"go_goroutines": before}},
			{Values: map[string]float64{"go_goroutines": after}},
		}}
	}
	if a := stabilityAssertion(mk(40, 44), "go_goroutines", 0.50); !a.Passed {
		t.Errorf("10%% growth should pass a 50%% threshold: %s", a.Message)
	}
	if a := stabilityAssertion(mk(40, 80), "go_goroutines", 0.50); a.Passed {
		t.Error("100% growth should fail a 50% threshold")
	}
	if a := stabilityAssertion(mk(0, 10), "go_goroutines", 0.50); a.Passed {
		t.Error("missing baseline should fail")
	}
	if a := stabilityAssertion(&report.Report{}, "go_goroutines", 0.5); a.Passed {
		t.Error("insufficient scrapes should fail")
	}
}

func TestCounterDeltaInfo(t *testing.T) {
	rep := &report.Report{Deltas: map[string]float64{"audit_events_dropped_total": 12}}
	a := counterDeltaInfo(rep, "audit_events_dropped_total")
	if !a.Passed {
		t.Error("counterDeltaInfo is informational and must always pass")
	}
	if !strings.Contains(a.Message, "12") {
		t.Errorf("expected the delta in the message, got %q", a.Message)
	}
	// Absent counter reports zero movement and still passes.
	if z := counterDeltaInfo(rep, "absent"); !z.Passed || !strings.Contains(z.Message, "+0") {
		t.Errorf("absent counter should report +0 and pass, got %q", z.Message)
	}
}

func TestThroughputAssertion(t *testing.T) {
	rep := &report.Report{Operations: []stats.OpSummary{
		{Operation: "oauth_register", Count: 50, ThroughputPerSec: 1.6},
	}}
	if a := throughputAssertion(rep, "oauth_register"); !a.Passed {
		t.Errorf("recorded op should pass: %s", a.Message)
	}
	if a := throughputAssertion(rep, "missing"); a.Passed {
		t.Error("missing op should fail")
	}
}

func TestLatencyAssertionReadsTheBound(t *testing.T) {
	rep := &report.Report{Operations: []stats.OpSummary{{Operation: endpointOp, Count: 100, P50Ms: 5, P99Ms: 40}}}
	for _, tc := range []struct {
		bound string
		want  bool
	}{{"", true}, {"40", true}, {"39.5", false}, {"not-a-number", false}} {
		if got := latencyAssertion(rep, tc.bound); got.Passed != tc.want {
			t.Errorf("bound %q: passed %v, want %v (%s)", tc.bound, got.Passed, tc.want, got.Message)
		}
	}
	if got := latencyAssertion(rep, ""); !strings.Contains(got.Message, "p50 5.0ms, p99 40.0ms") {
		t.Errorf("the percentiles are not stated: %s", got.Message)
	}
	if got := latencyAssertion(&report.Report{}, ""); got.Passed {
		t.Error("no samples passed")
	}
}

// TestBytesAssertion: bytes per view are stated before and after, passing
// when compression sends fewer (#2655).
func TestBytesAssertion(t *testing.T) {
	a := bytesAssertion(10, 510_000, 60_000)
	if !a.Passed || a.Message != "51000 bytes per view uncompressed, 6000 compressed (12%) over 10 views" {
		t.Errorf("bytesAssertion = %+v", a)
	}
	if bytesAssertion(10, 1000, 1000).Passed {
		t.Error("no saving passes")
	}
	if bytesAssertion(0, 0, 0).Passed {
		t.Error("no views passes")
	}
}

// TestEndpointAssessHoldsTheRateAndItsErrorBudget: the endpoint scenario
// fails a run past its error budget and a run that did not sustain the rate it
// was driven at, and passes one within both (#2857).
func TestEndpointAssessHoldsTheRateAndItsErrorBudget(t *testing.T) {
	run := func(count, errs int, throughput float64) map[string]bool {
		rep := &report.Report{
			Config:     report.Config{RatePerSec: 200},
			Operations: []stats.OpSummary{{Operation: endpointOp, Count: count, Errors: errs, ErrorRate: float64(errs) / float64(count), ThroughputPerSec: throughput, P50Ms: 4, P99Ms: 20}},
		}
		out := map[string]bool{}
		for _, a := range (&endpointAppDB{}).Assess(nil, rep) {
			out[a.Name] = a.Passed
		}
		return out
	}
	if got := run(6000, 2, 199.5); !got["error-rate:"+endpointOp] || !got["rate:"+endpointOp] {
		t.Errorf("2 failures in 6,000 at 199.5/s should pass: %v", got)
	}
	if got := run(6000, 12, 199.5); got["error-rate:"+endpointOp] {
		t.Errorf("12 failures in 6,000 is past a 0.1%% budget: %v", got)
	}
	if got := run(3000, 0, 100); got["rate:"+endpointOp] {
		t.Errorf("100/s driven at 200/s should fail the rate: %v", got)
	}
	if a := rateAssertion(&report.Report{}, endpointOp, 190); a.Passed {
		t.Error("no samples passed the rate")
	}
	if a := rateAssertion(&report.Report{Operations: []stats.OpSummary{{Operation: endpointOp, Count: 5, ThroughputPerSec: 3}}}, endpointOp, 0); !a.Passed {
		t.Errorf("an unbounded run should state its rate and pass: %s", a.Message)
	}
}
