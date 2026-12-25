#!/usr/bin/env python3
"""schedule-lane.py -- run the tests a change touched under schedules the
developer machine does not choose on its own (#1711).

`make test` runs every Go test once, at the machine's CPU count, and the
frontend suite runs every vitest file once. A test whose assertion depends on
which goroutine the scheduler runs first, or on whether a React effect has
flushed, passes on an 18-core machine and fails on a loaded CI runner.
TestWithRevocations_WiredLate did that: 0 of 300 runs failed at -cpu=2 and
-cpu=4, 140 of 300 at -cpu=1, and it reached main behind two green `make
verify` runs.

  go  The Test functions in every changed _test.go file against the merge
      base run `go test -race -count=5 -run '^(TestA|TestB)$'` once per CPU
      setting in CPU_SETTINGS. At a 47% failure rate five runs at one CPU miss
      the defect with probability under 5%. Each failure prints the command
      that reproduces it. The unit of work is the changed test, not its
      package (#2039): the lane used to run every test of every changed
      package, and on a change to pkg/platform that was ten passes of an
      eight-minute suite on one core, an hour on a developer machine and a
      timeout in CI, almost all of it tests the change did not touch. The
      ordering-dependent tests this lane exists for have been the ones a
      change wrote; `make test` runs every test once regardless. A package
      whose changed tests do not finish inside PACKAGE_TIMEOUT fails as too
      large for the lane rather than running on, and each package's time is
      printed. SCHEDULE_LANE_PART=2/4 runs the second of four parts, which
      together hold every changed test once: CI gives each a runner.

  ui  The full vitest suite runs, and beside it every changed *.test.ts(x)
      file runs five times, so the files under test run on a loaded machine
      the way the CI runner's do.

A base branch that cannot be resolved fails the lane: a check that silently
skips is a check that was not run.
"""

from __future__ import annotations

import argparse
import json
import os
import re
import subprocess
import tempfile
import sys
import time
from collections import defaultdict
from concurrent.futures import ThreadPoolExecutor, as_completed
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parent.parent
CPU_SETTINGS = (1, 2)
RUNS = 5
# The changed tests of a package run RUNS times inside one test binary, so one
# timeout is shared by all of them. Ten minutes is the whole budget a package
# gets per CPU setting: a set of changed tests that needs more than that is
# too large for a lane whose point is to be cheap, and the failure says so
# instead of running on.
PACKAGE_TIMEOUT = "10m"
TEST_FUNC = re.compile(r"^func (Test[A-Za-z0-9_]*)\s*\(", re.MULTILINE)
# What a package costs before its first test, counted in tests: its build and
# link. Measured on #3584, a package of a few tests took about 8 seconds and
# one of 409 took 94.
PACKAGE_COST = 40
# How many runs a reproduction command asks for. At the rates this lane exists
# for, 300 runs at the failing CPU setting reproduce the failure every time.
REPRO_COUNT = 300
# The output kept per failed test when the lane prints why it failed.
MAX_OUTPUT_LINES = 40
VITEST_FILE = re.compile(r"^ui/(?!e2e/|node_modules/).*\.test\.tsx?$")
VITEST_FAIL = re.compile(r"^\s*(?:\u276f\s+|×\s+)?FAIL\s+(\S+\.test\.tsx?)")
ANSI = re.compile(r"\x1b\[[0-9;]*m")


def git(*args: str) -> str:
    return subprocess.run(
        ["git", *args], cwd=REPO_ROOT, check=True, capture_output=True, text=True
    ).stdout


def merge_base(base_branch: str) -> str:
    # DELTA_BASE (#2535) is the last tree proved green, a commit
    # scripts/ci-delta.py names; the diff is then the change since it. It is
    # used as it is, not merged with HEAD: a tree verify passed on is often
    # not an ancestor of the next one.
    delta = os.environ.get("DELTA_BASE", "").strip()
    if delta:
        probe = subprocess.run(
            ["git", "rev-parse", "--verify", "--quiet", f"{delta}^{{commit}}"],
            cwd=REPO_ROOT, capture_output=True, text=True,
        )
        if probe.returncode != 0:
            raise SystemExit(f"FAIL schedule-lane: DELTA_BASE {delta} is not a commit in this clone")
        return delta
    for ref in (f"origin/{base_branch}", base_branch):
        probe = subprocess.run(
            ["git", "rev-parse", "--verify", "--quiet", f"{ref}^{{commit}}"],
            cwd=REPO_ROOT,
            capture_output=True,
            text=True,
        )
        if probe.returncode == 0:
            return git("merge-base", "HEAD", ref).strip()
    raise SystemExit(
        f"FAIL schedule-lane: cannot resolve base branch '{base_branch}' "
        f"(tried origin/{base_branch} and {base_branch}); fetch it or set BASE_BRANCH."
    )


def changed_files(base: str) -> list[str]:
    """Committed, staged, unstaged and untracked paths that still exist."""
    names = set(git("diff", "--name-only", base).splitlines())
    names.update(git("ls-files", "--others", "--exclude-standard").splitlines())
    return sorted(n for n in names if n and (REPO_ROOT / n).is_file())


def in_root_module(rel: str) -> bool:
    """True when the nearest go.mod above rel is the repository's own."""
    parent = (REPO_ROOT / rel).parent
    while parent != REPO_ROOT:
        if (parent / "go.mod").is_file():
            return False
        parent = parent.parent
    return True


def go_package_dirs(files: list[str]) -> list[str]:
    dirs = set()
    for rel in files:
        if not rel.endswith(".go") or not in_root_module(rel):
            continue
        parts = Path(rel).parts[:-1]
        # The go command ignores these directories, so there is no package.
        if any(p == "testdata" or p.startswith(("_", ".")) for p in parts):
            continue
        dirs.add("./" + "/".join(parts) if parts else ".")
    return sorted(dirs)


def changed_tests_by_dir(files: list[str]) -> dict[str, set[str]]:
    """./relative package dir -> the Test functions in its changed _test.go files.

    A test file behind a build tag the default build does not set
    (test/acceptance) is listed by go list under IgnoredGoFiles, not
    TestGoFiles, and packages_with_tests drops its package.
    """
    tests: dict[str, set[str]] = defaultdict(set)
    for rel in files:
        if not rel.endswith("_test.go") or not in_root_module(rel):
            continue
        parts = Path(rel).parts[:-1]
        if any(p == "testdata" or p.startswith(("_", ".")) for p in parts):
            continue
        names = set(TEST_FUNC.findall((REPO_ROOT / rel).read_text(errors="replace")))
        if names:
            tests["./" + "/".join(parts) if parts else "."].update(names)
    return tests


def packages_with_tests(dirs: list[str]) -> dict[str, str]:
    """Import path -> ./relative dir, for the dirs whose test files the default
    build compiles. A directory whose test files are all behind a build tag
    (test/acceptance) has nothing for this lane to run.
    """
    if not dirs:
        return {}
    out = subprocess.run(
        ["go", "list", "-e", "-json=Dir,ImportPath,TestGoFiles,XTestGoFiles", *dirs],
        cwd=REPO_ROOT,
        check=True,
        capture_output=True,
        text=True,
    ).stdout
    found = {}
    decoder, pos = json.JSONDecoder(), 0
    while pos < len(out.rstrip()):
        pkg, pos = decoder.raw_decode(out, pos)
        pos = len(out) - len(out[pos:].lstrip())
        if pkg.get("TestGoFiles") or pkg.get("XTestGoFiles"):
            rel = os.path.relpath(pkg["Dir"], REPO_ROOT)
            # The same spelling changed_tests_by_dir keys on, so the two maps join.
            found[pkg["ImportPath"]] = "./" + rel if rel != "." else "."
    return found


def packages_of_part(packages: dict[str, str], tests: dict[str, set[str]], part: str) -> dict[str, str]:
    """The packages that part ("2/4") runs, or all of them when it is empty.

    The costliest package goes first, each to the part that has the least so
    far, so the parts take about as long as each other and every package is in
    exactly one. The same change gives the same parts on every runner.
    """
    if not part:
        return packages
    m = re.fullmatch(r"([1-9]\d*)/([1-9]\d*)", part)
    if not m or int(m.group(1)) > int(m.group(2)):
        raise SystemExit(f"FAIL schedule-lane: SCHEDULE_LANE_PART is '{part}'; give a part and how many there are, as 2/4")
    held: list[dict[str, str]] = [{} for _ in range(int(m.group(2)))]
    cost = [0] * len(held)
    for pkg, rel in sorted(packages.items(), key=lambda item: (-len(tests[item[1]]), item[0])):
        least = cost.index(min(cost))
        held[least][pkg] = rel
        cost[least] += PACKAGE_COST + len(tests[rel])
    return held[int(m.group(1)) - 1]


def run_pattern(names: set[str]) -> str:
    return "^(" + "|".join(sorted(names)) + ")$"


def top_level(test: str) -> str:
    return test.split("/", 1)[0]


def go_processes() -> int:
    """How many packages run at a time: GOMAXPROCS when it is set, as it bounds
    `go test ./...`, and the machine's CPUs otherwise."""
    try:
        return max(1, int(os.environ.get("GOMAXPROCS", "")))
    except ValueError:
        return os.cpu_count() or 1


def run_package(rel: str, names: set[str], cpu: int, builds: int):
    """Run one package's changed tests; return the exit code, the seconds it
    took and the file its -json stream is in.

    The stream goes to a file, never to a pipe this script reads later
    (#2045): a package whose binary wrote more than a pipe holds (64 KiB on
    Linux) blocked `go test` on its write while the binary finished and
    exited, and after `go test`'s one-minute WaitDelay the run was reported as
    "Test I/O incomplete 1m0s after exiting" with the rest of the stream lost,
    which the lane read as a binary that died mid-test.
    """
    cmd = ["go", "test", "-race", f"-p={builds}", f"-cpu={cpu}", f"-count={RUNS}", f"-timeout={PACKAGE_TIMEOUT}",
           "-run", run_pattern(names), "-json", rel]
    out = tempfile.TemporaryFile(mode="w+", encoding="utf-8")  # noqa: SIM115 -- closed by collect
    started = time.monotonic()
    code = subprocess.run(cmd, cwd=REPO_ROOT, stdout=out, text=True, check=False).returncode
    return code, time.monotonic() - started, out


def run_go_setting(packages: dict[str, str], tests: dict[str, set[str]], cpu: int) -> list[str]:
    """Run each package's changed tests at one CPU setting; return a report per failure.

    One `go test` per package, since -run takes one pattern. As many run at a
    time as `go test ./...` would run, and they share the CPUs for their
    builds: a change to 517 packages started 517 race builds at once, more
    than the memory of a CI runner or a developer machine holds. The package
    with the most changed tests starts first, so that the last one to end is
    a short one.
    """
    total = sum(len(tests[rel]) for rel in packages.values())
    at_once = min(go_processes(), len(packages))
    print(f"schedule-lane: go test -race -cpu={cpu} -count={RUNS} ({total} test(s) in {len(packages)} package(s), {at_once} at a time)", flush=True)
    order = sorted(packages.items(), key=lambda item: (-len(tests[item[1]]), item[0]))
    reports: dict[str, list[str]] = {}
    with ThreadPoolExecutor(max_workers=at_once) as pool:
        runs = {pool.submit(run_package, rel, tests[rel], cpu, go_processes() // at_once): (pkg, rel) for pkg, rel in order}
        for done in as_completed(runs):
            pkg, rel = runs[done]
            code, elapsed, out = done.result()
            reports[pkg] = collect(code, out, pkg, rel, tests[rel], cpu, elapsed)
    return [report for pkg in sorted(reports) for report in reports[pkg]]


def collect(code: int, out, pkg: str, rel: str, names: set[str], cpu: int, elapsed: float) -> list[str]:
    # The reproduce commands name the package the way a developer types it.
    rel = rel + "/" if rel != "." else "./"
    fails: dict[str, int] = defaultdict(int)
    output: dict[str, list[str]] = defaultdict(list)
    # The top-level tests that have started and not ended. A binary that dies
    # mid-test (a runtime fatal error, an os.Exit, the race runtime giving up)
    # prints no `--- FAIL`, so the test it died in has no terminal event; what
    # it printed before the death is attributed to it and is the only clue.
    running: set[str] = set()
    package_failed = False
    out.seek(0)
    for line in out:
        try:
            ev = json.loads(line)
        except json.JSONDecodeError:
            print(line, end="")
            continue
        test, action = ev.get("Test"), ev.get("Action")
        if action in ("output", "build-output"):
            output[top_level(test) if test else ""].append(ev.get("Output", ""))
        elif action == "run" and test and "/" not in test:
            running.add(test)
        elif action in ("pass", "fail", "skip") and test and "/" not in test:
            running.discard(test)
            if action == "fail":
                fails[test] += 1
        elif action in ("fail", "build-fail") and not test:
            package_failed = True
    out.close()
    print(f"schedule-lane: {pkg}: {len(names)} test(s) x {RUNS} at -cpu={cpu} in {elapsed:.0f}s", flush=True)

    reports = []
    for test, n in sorted(fails.items()):
        tail = "".join(output[test][-MAX_OUTPUT_LINES:])
        reports.append(
            f"FAIL {test} in {pkg}: {n} of {RUNS} runs failed at -cpu={cpu}\n"
            f"  reproduce: go test -race -cpu={cpu} -count={REPRO_COUNT} -run '^{test}$' {rel}\n"
            + indent(tail)
        )
    if package_failed and not fails:
        tail = "".join(output[""][-MAX_OUTPUT_LINES:])
        for test in sorted(running):
            tail += f"the binary exited during {test}; its output before that:\n" + "".join(output[test][-MAX_OUTPUT_LINES:])
        reports.append(
            f"FAIL {pkg} at -cpu={cpu} with no failing test (build failure, a fatal error or exit mid-test, or the "
            f"{PACKAGE_TIMEOUT} lane budget: {len(names)} changed test(s) x {RUNS} runs took {elapsed:.0f}s; a set "
            f"that large belongs in fewer, faster tests)\n"
            f"  reproduce: go test -race -cpu={cpu} -count={RUNS} -timeout={PACKAGE_TIMEOUT} -run '{run_pattern(names)}' {rel}\n"
            + indent(tail)
        )
    if code != 0 and not reports:
        reports.append(f"FAIL go test exited {code} for {pkg} at -cpu={cpu} and named no test")
    return reports


def indent(text: str) -> str:
    return "".join("    " + ln + "\n" for ln in text.rstrip("\n").splitlines()) if text.strip() else ""


def lane_go(base_branch: str) -> int:
    base = merge_base(base_branch)
    tests = changed_tests_by_dir(changed_files(base))
    packages = {pkg: rel for pkg, rel in packages_with_tests(sorted(tests)).items() if tests.get(rel)}
    if not packages:
        print(f"schedule-lane: no test function changed against {base_branch}; nothing to run.")
        return 0
    part = os.environ.get("SCHEDULE_LANE_PART", "").strip()
    changed = len(packages)
    packages = packages_of_part(packages, tests, part)
    if part:
        print(f"schedule-lane: part {part} runs {len(packages)} of the {changed} changed package(s)", flush=True)
    if not packages:
        return 0
    reports = []
    for cpu in CPU_SETTINGS:
        reports += run_go_setting(packages, tests, cpu)
    if reports:
        print("\n=== schedule-lane: tests that fail under a schedule `make test` did not choose ===")
        print("\n".join(reports))
        return 1
    settings = ",".join(str(c) for c in CPU_SETTINGS)
    total = sum(len(tests[rel]) for rel in packages.values())
    print(f"schedule-lane: {total} changed test(s) in {len(packages)} package(s) passed {RUNS} runs at -cpu={settings}.")
    return 0


def failing_vitest_files(output: str) -> list[str]:
    """The test files a vitest run's default reporter marked FAIL."""
    found = []
    for line in ANSI.sub("", output).splitlines():
        m = VITEST_FAIL.match(line)
        if m and m.group(1) not in found:
            found.append(m.group(1))
    return found


def vitest_workers(cpus: int, processes: int) -> int:
    """The workers each of the lane's vitest processes runs: its share of the
    cores, and at least one."""
    return max(1, cpus // max(1, processes))


def lane_ui(base_branch: str) -> int:
    base = merge_base(base_branch)
    files = [f[len("ui/"):] for f in changed_files(base) if VITEST_FILE.match(f)]
    ui = REPO_ROOT / "ui"
    env = {**os.environ, "NO_COLOR": "1", "FORCE_COLOR": "0"}
    # The repeats start together with the suite so that every one of them
    # overlaps its load. Queued one after another they outlast a suite that
    # takes about 24 seconds here, and the last runs see an idle machine.
    # Every process gets its share of the cores rather than a worker per core
    # each. The lane wants the machine loaded the way a CI runner is, not
    # oversubscribed: six vitest processes sized to every core ran about a
    # hundred jsdom workers on 18 cores beside verify's Go lanes, and a test
    # that takes 90ms alone took 6s, past vitest's 5s timeout, in files no
    # change touched. A loaded machine still reorders what an ordering-
    # dependent test races on; thrashing only adds timeouts.
    workers = f"--maxWorkers={vitest_workers(os.cpu_count() or 1, RUNS + 1 if files else 1)}"
    suite = subprocess.Popen(["npx", "vitest", "run", workers], cwd=ui, env=env)
    repeats = []
    if files:
        print(f"schedule-lane-ui: {len(files)} changed test file(s), {RUNS} runs beside the full suite", flush=True)
        # Each repeat writes to a file of its own, for the reason the Go lane
        # does (#2045): collected one at a time, a repeat on a pipe would run
        # only as fast as its turn to be read.
        repeats = []
        for _ in range(RUNS):
            log = tempfile.TemporaryFile(mode="w+", encoding="utf-8")  # noqa: SIM115 -- closed below
            repeats.append((subprocess.Popen(
                ["npx", "vitest", "run", workers, *files], cwd=ui, env=env,
                stdout=log, stderr=subprocess.STDOUT, text=True,
            ), log))
    failures = []
    for run, (proc, log) in enumerate(repeats, start=1):
        proc.wait()
        log.seek(0)
        out = log.read()
        log.close()
        if proc.returncode != 0:
            named = failing_vitest_files(out) or files
            failures.append(
                f"FAIL run {run} of {RUNS} beside the full suite: {', '.join(named)}\n"
                f"  reproduce: make schedule-lane-ui (the failure needs a loaded machine; "
                f"cd ui && npx vitest run {' '.join(named)} runs it alone)\n"
                + indent("\n".join(ANSI.sub("", out).splitlines()[-MAX_OUTPUT_LINES:]))
            )
    suite_code = suite.wait()
    if failures:
        print("\n=== schedule-lane-ui: test files that fail on a loaded machine ===")
        print("\n".join(failures))
    if suite_code != 0:
        print(f"FAIL schedule-lane-ui: the full vitest suite exited {suite_code}")
    if not files:
        print(f"schedule-lane-ui: no vitest file changed against {base_branch}; ran the suite once.")
    elif not failures:
        print(f"schedule-lane-ui: {len(files)} changed test file(s) passed {RUNS} runs beside the full suite.")
    return 1 if failures or suite_code != 0 else 0


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__.split("\n\n", 1)[0])
    parser.add_argument("lane", choices=("go", "ui"))
    args = parser.parse_args()
    base_branch = os.environ.get("BASE_BRANCH", "main")
    return lane_go(base_branch) if args.lane == "go" else lane_ui(base_branch)


if __name__ == "__main__":
    sys.exit(main())
