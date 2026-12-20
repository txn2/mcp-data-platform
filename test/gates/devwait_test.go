package gates

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// devWait runs dev/lib/wait.sh's wait_ready against a stand-in docker whose
// `inspect` answers with the state held in a file, and a probe that succeeds
// once a marker file exists. A step function changes either while the wait
// runs, which is how a container is paused, resumed or stopped under it. It
// returns the output and whether the wait succeeded (#2857).
func devWait(t *testing.T, timeout string, step func(state, ready string)) (string, bool) {
	t.Helper()
	dir := t.TempDir()
	state := filepath.Join(dir, "state")
	ready := filepath.Join(dir, "ready")
	writeFile(t, dir, "state", "running\n")
	docker := `#!/bin/sh
case "$1" in
  inspect)
    case "$3" in
      *ExitCode*) echo "status=$(cat ` + state + `) exit_code=137 oom_killed=false restarts=0" ;;
      *) cat ` + state + ` ;;
    esac ;;
  logs) echo "seaweedfs: volume server failed to start"; echo "seaweedfs: exiting" ;;
esac
`
	writeFile(t, dir, "bin/docker", docker)
	require(t, os.Chmod(filepath.Join(dir, "bin", "docker"), 0o700)) // #nosec G302 -- a test fixture the test runs

	lib, err := filepath.Abs("../../dev/lib/wait.sh")
	require(t, err)
	script := `. "` + lib + `"
probe() { [ -f "` + ready + `" ]; }
if wait_ready SeaweedFS acme-dev-seaweedfs probe; then echo "ready after ${WAITED}s"; else exit 1; fi
`
	cmd := exec.CommandContext(t.Context(), "bash", "-c", script) // #nosec G204 -- this repository's dev/lib/wait.sh under a fixture the test writes
	cmd.Env = append(os.Environ(), "PATH="+filepath.Join(dir, "bin")+":"+os.Getenv("PATH"), "DEV_WAIT_TIMEOUT="+timeout)
	done := make(chan struct{})
	go func() {
		defer close(done)
		step(state, ready)
	}()
	out, err := cmd.CombinedOutput()
	<-done
	return string(out), err == nil
}

// TestDevWaitOutlastsAPausedContainer: a service paused for longer than the
// 30 seconds the SeaweedFS wait once allowed, then resumed, is waited for
// under the one bound, and its wait reports the seconds it took.
func TestDevWaitOutlastsAPausedContainer(t *testing.T) {
	out, ok := devWait(t, "30", func(state, ready string) {
		writeFile(t, filepath.Dir(state), "state", "paused\n")
		time.Sleep(2 * time.Second)
		writeFile(t, filepath.Dir(state), "state", "running\n")
		writeFile(t, filepath.Dir(ready), "ready", "")
	})
	if !ok || !strings.Contains(out, "ready after") {
		t.Fatalf("a paused then resumed container should be waited for; output:\n%s", out)
	}
}

// TestDevWaitNamesAStoppedContainer: a container that has exited is reported
// at once, long before the bound, naming the service, its state and exit
// code, and the last lines of its log.
func TestDevWaitNamesAStoppedContainer(t *testing.T) {
	start := time.Now()
	out, ok := devWait(t, "120", func(state, _ string) {
		writeFile(t, filepath.Dir(state), "state", "exited\n")
	})
	if ok {
		t.Fatalf("a stopped container should fail the wait; output:\n%s", out)
	}
	for _, want := range []string{"SeaweedFS", "acme-dev-seaweedfs is exited", "exit_code=137", "volume server failed to start"} {
		if !strings.Contains(out, want) {
			t.Errorf("the failure should name %q; output:\n%s", want, out)
		}
	}
	if took := time.Since(start); took > 60*time.Second {
		t.Errorf("a stopped container was waited for %s, as if it might still start", took)
	}
}

// TestDevWaitGivesUpAtTheBound: a container that runs and never answers is
// waited for until DEV_WAIT_TIMEOUT, then reported with its state and log.
func TestDevWaitGivesUpAtTheBound(t *testing.T) {
	out, ok := devWait(t, "3", func(string, string) {})
	if ok {
		t.Fatalf("a service that never answers should fail the wait; output:\n%s", out)
	}
	for _, want := range []string{"not ready after 3s", "status=running", "last lines of its log"} {
		if !strings.Contains(out, want) {
			t.Errorf("the failure should say %q; output:\n%s", want, out)
		}
	}
}

// TestDevStartWaitsThroughOneHelper: every service dev/start.sh waits for is
// waited for through wait_ready, so no wait keeps a bound of its own.
func TestDevStartWaitsThroughOneHelper(t *testing.T) {
	data, err := os.ReadFile("../../dev/start.sh")
	require(t, err)
	for i, line := range strings.Split(string(data), "\n") {
		if strings.Contains(line, `-eq 30 ]`) || strings.Contains(line, `-eq 60 ]`) || strings.Contains(line, `-eq 120 ]`) {
			t.Errorf("dev/start.sh:%d keeps a wait of its own (%s); wait through wait_ready (dev/lib/wait.sh)", i+1, strings.TrimSpace(line))
		}
	}
	if !strings.Contains(string(data), ". dev/lib/wait.sh") {
		t.Error("dev/start.sh does not source dev/lib/wait.sh")
	}
}

// TestReleaseAcceptanceKeepsEveryContainersLog: a run that fails keeps
// `docker compose ps -a` and every container's log under build/release, the
// directory the nightly uploads as the acceptance-logs artifact (#2857).
func TestReleaseAcceptanceKeepsEveryContainersLog(t *testing.T) {
	data, err := os.ReadFile("../../scripts/release-acceptance.sh")
	require(t, err)
	src := string(data)
	start := strings.Index(src, "save_stack_state() {")
	if start < 0 {
		t.Fatal("scripts/release-acceptance.sh has no save_stack_state")
	}
	end := strings.Index(src[start:], "\n}\n")
	fn := src[start : start+end+3]
	if !strings.Contains(src, `if [ "$status" -ne 0 ]; then`+"\n    save_stack_state") {
		t.Error("stop_stack does not save the stack's state when the run failed")
	}

	dir := t.TempDir()
	writeFile(t, dir, "bin/docker", `#!/bin/sh
case "$1" in
  compose) echo "NAME STATUS"; echo "acme-dev-seaweedfs Exited (137)" ;;
  ps) printf 'acme-dev-seaweedfs\nacme-dev-trino\n' ;;
  logs) echo "log of $3" ;;
esac
`)
	require(t, os.Chmod(filepath.Join(dir, "bin", "docker"), 0o700))               // #nosec G302 -- a test fixture the test runs
	cmd := exec.CommandContext(t.Context(), "bash", "-c", fn+"\nsave_stack_state") // #nosec G204 -- a function read from this repository's own script
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PATH="+filepath.Join(dir, "bin")+":"+os.Getenv("PATH"), "LOG_DIR=build/release")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("save_stack_state: %v\n%s", err, out)
	}
	for file, want := range map[string]string{
		"build/release/compose-ps.txt":                    "Exited (137)",
		"build/release/containers/acme-dev-seaweedfs.log": "log of acme-dev-seaweedfs",
		"build/release/containers/acme-dev-trino.log":     "log of acme-dev-trino",
	} {
		got, err := os.ReadFile(filepath.Join(dir, file)) // #nosec G304 -- a file under t.TempDir()
		if err != nil || !strings.Contains(string(got), want) {
			t.Errorf("%s should hold %q, got %q (%v)", file, want, got, err)
		}
	}
}

// TestDevWaitTimerRunsNoTrap: the timer beside a probe ends without running a
// trap it holds. A timer ended in its first moments still holds the caller's,
// and dev/start.sh's stops every container of the stack (#3190). The stand-in
// sleep sets the trap itself, so the moment does not have to be hit.
func TestDevWaitTimerRunsNoTrap(t *testing.T) {
	dir := t.TempDir()
	lib, err := filepath.Abs("../../dev/lib/wait.sh")
	require(t, err)
	started, cleaned := filepath.Join(dir, "started"), filepath.Join(dir, "cleaned")
	script := `. "` + lib + `"
sleep() { trap 'echo stopped > "` + cleaned + `"' TERM; : > "` + started + `"; command sleep 1; }
probe() { until [ -f "` + started + `" ]; do :; done; return 3; }
bounded 1 probe
echo "rc=$?"
`
	out, err := exec.CommandContext(t.Context(), "bash", "-c", script).CombinedOutput() // #nosec G204 -- this repository's dev/lib/wait.sh under a fixture the test writes
	require(t, err)
	if !strings.Contains(string(out), "rc=3") {
		t.Errorf("bounded should return the probe's own status; output:\n%s", out)
	}
	if _, err := os.Stat(cleaned); err == nil {
		t.Error("the timer ran the trap it held, which in dev/start.sh stops the stack")
	}
}
