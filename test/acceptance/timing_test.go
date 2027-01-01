//go:build integration

package acceptance

import (
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// The ways a criterion measures time on a stack that shares its runner
// with the rest of the suite (#2857). A criterion that compares a measured
// duration with a literal goes through one of them, or is listed with its
// reason in timing-exempt.txt; TestAcceptanceTimingGoesThroughTheHelpers
// (test/gates) fails one that does neither.
//
//   - compareLatency: whether one state of the stack is slower than another
//     (the call with 50 handlers bound elsewhere against none). Both states
//     are measured in alternating rounds, and the bound is the stack's own
//     noise, read in the same run by comparing the baseline with itself, plus
//     the regression the criterion allows.
//   - pollUntil: whether background or eventually-consistent work reaches a
//     state within a bound. It asks again until the condition holds or the
//     bound passes, and a failure names the last value it saw.
//   - readWithin: whether a read over many seeded rows answers within the bound
//     its ticket names. It counts the quickest of three: a busy runner holds one
//     of them up, and a slow statement all of them.

// latencySession is how long a session a compareLatency criterion opens may
// run: its rounds take one to two minutes on a quiet stack and longer under
// load, past the suite's two-minute default session (#2857's runner under
// stress-ng took 122 seconds over seven rounds and the session's deadline,
// not the comparison, failed it).
const latencySession = 10 * time.Minute

// connectLatency opens a session, as the person email is, for calls that are
// measured. It uses a key the platform generates, as a real client does: a dev
// key is a readable word, which the platform compares by bcrypt on every call:
// most of the call's time on a CI runner, and of its noise.
func connectLatency(t *testing.T, admin *client, email string) *client {
	t.Helper()
	name := "acc-latency-" + strings.ToLower(unique1579())
	status, out := admin.rest(http.MethodPost, "/api/v1/admin/auth/keys", jsonBody(t, map[string]any{
		"name": name, "user_email": email, "description": "Acceptance: measured calls",
	}))
	key, _ := out["key"].(string)
	if key == "" {
		t.Fatalf("making a key for %s: %d %v", email, status, out["detail"])
	}
	t.Cleanup(func() { admin.rest(http.MethodDelete, "/api/v1/admin/auth/keys/"+name, http.NoBody) })
	return connectAtFor(t, baseURL(), key, latencySession)
}

// latencyCase is what compareLatency measures.
type latencyCase struct {
	// What is being compared, as the failure names it.
	What string
	// Rounds is how many rounds run; each measures the baseline, the
	// treatment and the baseline again, Block calls each.
	Rounds, Block int
	// Allowed is the regression the criterion allows, as a fraction (0.05 is
	// 5%), on top of the noise the baseline shows against itself.
	Allowed float64
	// AllowedAbsolute is a fixed cost the treatment may add on top of
	// Allowed, for one whose work is a fixed step in the call's path (a watch
	// writes its run's row): on a loaded runner a fixed step is a larger share
	// of a call. It enters the bound as a share of the baseline's median.
	AllowedAbsolute time.Duration
	// Set puts the stack in the treatment (true) or the baseline (false), and
	// waits for it to apply. It is not measured.
	Set func(treatment bool)
	// Call makes one measured call and returns how long it took.
	Call func() time.Duration
	// Around, when set, is called before each measured block and the function
	// it returns after it: how a criterion reads an in-process measure (a
	// histogram scraped either side) over exactly the measured calls.
	Around func(treatment bool) func()
}

// latencyRound is one round's medians.
type latencyRound struct {
	baseline, treatment, again time.Duration
}

// ratio is the treatment's median over the mean of the two baseline medians
// around it.
func (r latencyRound) ratio() float64 {
	return float64(r.treatment) / ((float64(r.baseline) + float64(r.again)) / 2)
}

// aa is the second baseline block over the first: the runner's own noise
// between two blocks of the same state.
func (r latencyRound) aa() float64 {
	return float64(r.again) / float64(r.baseline)
}

// latencyVerdict is what compareLatency found.
type latencyVerdict struct {
	Rounds []latencyRound
	// Ratio is the median over rounds of the treatment against the baseline.
	Ratio float64
	// Noise is the 75th percentile, over rounds, of how far the baseline
	// strayed from itself (|A'/A - 1|).
	Noise float64
	// Bound is 1 + Allowed + Noise, plus AllowedAbsolute as a share of the
	// baseline's median: the ratio above which the treatment is slower than
	// the runner's noise and the allowance explain.
	Bound float64
	// BaselineMedian is the median of every baseline call.
	BaselineMedian time.Duration
	// P99 compares the 99th percentiles when each state has enough calls to
	// have one (1000 or more); zero otherwise.
	BaselineP99, TreatmentP99 time.Duration
}

// String prints every round, which is what a failure shows.
func (v latencyVerdict) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "median ratio %.3f, A/A noise %.3f, bound %.3f (baseline median %v)", v.Ratio, v.Noise, v.Bound, v.BaselineMedian)
	if v.BaselineP99 > 0 {
		fmt.Fprintf(&b, "; p99 baseline %v treatment %v", v.BaselineP99, v.TreatmentP99)
	}
	for i, r := range v.Rounds {
		fmt.Fprintf(&b, "\n  round %d: baseline %v, treatment %v, baseline again %v (ratio %.3f, A/A %.3f)",
			i+1, r.baseline, r.treatment, r.again, r.ratio(), r.aa())
	}
	return b.String()
}

func medianDuration(d []time.Duration) time.Duration {
	s := slices.Clone(d)
	slices.Sort(s)
	return s[len(s)/2]
}

func percentileDuration(d []time.Duration, p int) time.Duration {
	s := slices.Clone(d)
	slices.Sort(s)
	return s[min(len(s)-1, len(s)*p/100)]
}

func quantile(v []float64, q float64) float64 {
	s := slices.Clone(v)
	slices.Sort(s)
	return s[min(len(s)-1, int(math.Ceil(q*float64(len(s))))-1)]
}

// measureLatency runs the rounds and judges them, without failing: the
// verdict says whether the treatment is slower than the noise explains.
func measureLatency(lc latencyCase) latencyVerdict {
	block := func(treatment bool) ([]time.Duration, time.Duration) {
		lc.Set(treatment)
		var after func()
		if lc.Around != nil {
			after = lc.Around(treatment)
		}
		d := make([]time.Duration, 0, lc.Block)
		for range lc.Block {
			d = append(d, lc.Call())
		}
		if after != nil {
			after()
		}
		return d, medianDuration(d)
	}
	var v latencyVerdict
	var all = map[bool][]time.Duration{}
	for range lc.Rounds {
		a, ma := block(false)
		b, mb := block(true)
		a2, ma2 := block(false)
		all[false] = append(append(all[false], a...), a2...)
		all[true] = append(all[true], b...)
		v.Rounds = append(v.Rounds, latencyRound{baseline: ma, treatment: mb, again: ma2})
	}
	ratios := make([]float64, 0, len(v.Rounds))
	noise := make([]float64, 0, len(v.Rounds))
	for _, r := range v.Rounds {
		ratios = append(ratios, r.ratio())
		noise = append(noise, math.Abs(r.aa()-1))
	}
	v.Ratio = quantile(ratios, 0.5)
	v.Noise = quantile(noise, 0.75)
	v.BaselineMedian = medianDuration(all[false])
	v.Bound = 1 + lc.Allowed + v.Noise
	if lc.AllowedAbsolute > 0 && v.BaselineMedian > 0 {
		v.Bound += float64(lc.AllowedAbsolute) / float64(v.BaselineMedian)
	}
	if len(all[true]) >= 1000 && len(all[false]) >= 1000 {
		v.BaselineP99, v.TreatmentP99 = percentileDuration(all[false], 99), percentileDuration(all[true], 99)
	}
	return v
}

// confirmLatency measures lc, and once more when the verdict is past its bound: a
// slow treatment is slow both times, a runner that was busy for part of one
// measurement is not. The treatment is slower when the last verdict is past its
// bound.
func confirmLatency(lc latencyCase) []latencyVerdict {
	v := measureLatency(lc)
	if v.Ratio <= v.Bound {
		return []latencyVerdict{v}
	}
	return []latencyVerdict{v, measureLatency(lc)}
}

// compareLatency fails when the treatment is slower than the baseline by more
// than the criterion allows on top of the runner's own noise (confirmLatency),
// printing every round. It returns the verdict for a criterion that logs it.
func compareLatency(t *testing.T, lc latencyCase) latencyVerdict {
	t.Helper()
	verdicts := confirmLatency(lc)
	for i, v := range verdicts {
		t.Logf("%s, measurement %d: %s", lc.What, i+1, v)
	}
	v := verdicts[len(verdicts)-1]
	if v.Ratio > v.Bound {
		t.Errorf("%s is slower than the runner's noise explains: %s", lc.What, v)
	}
	return v
}

// pollStep is how long pollUntil waits between attempts.
const pollStep = 250 * time.Millisecond

// pollUntil asks check until it reports done or within passes, and fails
// naming what and the last value check reported. check returns whether the
// condition holds and a description of what it saw.
func pollUntil(t *testing.T, what string, within time.Duration, check func() (bool, string)) string {
	t.Helper()
	deadline := time.Now().Add(within)
	var last string
	for attempt := 1; ; attempt++ {
		var done bool
		done, last = check()
		if done {
			return last
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: not within %s (%d attempts); last seen: %s", what, within, attempt, last)
		}
		time.Sleep(pollStep)
	}
}

// readWithin runs read up to three times and fails when none of them ends within
// bound. read checks its own answer.
func readWithin(t *testing.T, what string, bound time.Duration, read func()) {
	t.Helper()
	var all []time.Duration
	for range 3 {
		began := time.Now()
		read()
		took := time.Since(began)
		if all = append(all, took.Round(time.Millisecond)); took <= bound {
			t.Logf("%s answered in %v", what, all)
			return
		}
	}
	t.Errorf("%s took %v, want one within %s", what, all, bound)
}

// syntheticLatency is a latencyCase over a made-up call: base plus jitter,
// plus extra in the treatment. It needs no stack.
func syntheticLatency(base, jitter, extra time.Duration, seed uint64) latencyCase {
	state := false
	x := seed
	next := func() time.Duration {
		x ^= x << 13
		x ^= x >> 7
		x ^= x << 17
		return time.Duration(x % uint64(jitter))
	}
	return latencyCase{
		What: "synthetic", Rounds: 7, Block: 200, Allowed: 0.05,
		Set: func(treatment bool) { state = treatment },
		Call: func() time.Duration {
			d := base + next()
			if state {
				d += extra
			}
			return d
		},
	}
}

// TestCompareLatency_AnEqualTreatmentPasses and _ADelayFails hold the helper
// itself: the same distribution in both states is within the bound, and a
// delay of a fifth of the call on the treatment's path is outside it, at
// every seed tried (#2857 criterion 3, in miniature; the stack-level proof is
// a delay added on a scratch branch).
func TestCompareLatency_AnEqualTreatmentPasses(t *testing.T) {
	for seed := uint64(1); seed <= 20; seed++ {
		if v := measureLatency(syntheticLatency(2*time.Millisecond, 3*time.Millisecond, 0, seed)); v.Ratio > v.Bound {
			t.Errorf("seed %d: equal states judged slower: %s", seed, v)
		}
	}
}

func TestCompareLatency_ADelayFails(t *testing.T) {
	for seed := uint64(1); seed <= 20; seed++ {
		verdicts := confirmLatency(syntheticLatency(2*time.Millisecond, 1*time.Millisecond, 700*time.Microsecond, seed))
		if v := verdicts[len(verdicts)-1]; v.Ratio <= v.Bound {
			t.Errorf("seed %d: a 700µs delay on a 2.5ms call was not caught: %s", seed, v)
		}
	}
}

// TestCompareLatency_AnAbsoluteAllowanceCoversAFixedStep: a treatment that
// adds a fixed step within the absolute allowance passes, and one that adds
// twice it fails.
func TestCompareLatency_AnAbsoluteAllowanceCoversAFixedStep(t *testing.T) {
	for seed := uint64(1); seed <= 20; seed++ {
		within := syntheticLatency(6*time.Millisecond, 1*time.Millisecond, 800*time.Microsecond, seed)
		within.AllowedAbsolute = time.Millisecond
		if v := measureLatency(within); v.Ratio > v.Bound {
			t.Errorf("seed %d: a step inside the allowance judged slower: %s", seed, v)
		}
		past := syntheticLatency(6*time.Millisecond, 1*time.Millisecond, 2*time.Millisecond, seed)
		past.AllowedAbsolute = time.Millisecond
		if v := measureLatency(past); v.Ratio <= v.Bound {
			t.Errorf("seed %d: a step twice the allowance was not caught: %s", seed, v)
		}
	}
}
