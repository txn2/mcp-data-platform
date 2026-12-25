#!/usr/bin/env python3
"""Mutation testing on the lines a change touches (#2732).

The weekly mutation run (make mutate) read only ./pkg/..., so no mutant was ever
made in internal/, where most of the code the security-design rules are about
lives, and a mutant that survived turned up days after its change merged. This
runs gremlins on the packages under pkg/ and internal/ whose production Go the
change touches, mutating only the lines it changed:

  - the base is DELTA_BASE when verify or CI set it (the last green tree), the
    merge base with main otherwise, as every diff-scoped step reads it;
  - with no production Go changed, it says so and passes;
  - a surviving mutant in a package scripts/mutation-security-packages.txt
    lists fails the step, naming the file, the line and the mutation; in any
    other package it is printed and the step passes;
  - the security packages come first, so a survivor there is known early.

A change to several hundred packages does not fit into one job, so CI splits it:

  mutation-diff.py --plan        prints the parts as a JSON list, ["1/4", ...]:
                                 as many as keep each within PART_MINUTES, one
                                 for an ordinary change
  mutation-diff.py --part 2/4    runs that part of the packages

Every part reads the same diff and makes the same split, and each package is in
exactly one part, so together the parts check what one run without --part does.

gremlins v0.6.0 reads --diff as `git diff --merge-base <ref>` and matches each
mutant by its path relative to the package it was given, while git names files
from the repository's root, so a run on one package matched nothing. Each
package is therefore run from its own directory with git's diff.relative set,
which makes git name the files the way gremlins does. It reads one range from
each hunk, as long as the hunk's added lines, so of two changes close together
the second was missed: diff.context=0 gives each change its own hunk. A base that is not an
ancestor of HEAD (a recorded tree) widens that diff to its merge base with
HEAD: more lines are mutated, none is missed.

Each package has MUTATION_PACKAGE_TIMEOUT seconds (default 900). A package that
does not finish is printed; in a security package that fails the step, since
nothing was shown about its changed lines. Each package runs with a temporary
directory of its own, removed after it: gremlins copies the module there per
worker, everything under the root included. It therefore runs in a copy without
what no test under pkg/ or internal/ reads (LEFT_OUT) and with a .git file in
place of the history; together they were most of what it copied. gremlins also
walks into the packages below the one it is given, which have runs of their own,
so those are excluded, and their tests are put aside meanwhile.

It runs in the pull request job only, not in make verify: on #2733's diff, 14
of its packages took 413 seconds (internal/hmacsig alone 150) before the
module copies filled the disk, far past the local gate's budget.
"""

from __future__ import annotations

import argparse
import json
import math
import os
import shutil
import subprocess
import sys
import tempfile
import time
from collections import Counter
from collections.abc import Iterator
from contextlib import contextmanager
from dataclasses import dataclass
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parent.parent
SECURITY_LIST = REPO_ROOT / "scripts" / "mutation-security-packages.txt"
ROOTS = ("pkg/", "internal/")
# Generated code no test is written against.
SKIP_PREFIXES = ("internal/apidocs/",)
# Recorded benchmark runs, which only bench/ reads, and the pictures of the docs.
LEFT_OUT = ("bench/results/", "docs/images/screenshots/")

# What a package is expected to take on the runner, in seconds: a start (the
# coverage run, the copies of the module) and the mutants of its changed lines.
# From sixteen packages of #3584's change with four workers: about 45 seconds of
# processor time to start and 0.4 for each added line, on four processors that
# are assumed to be busy two thirds of the time and half as slow again.
START_SECONDS = 25
LINE_SECONDS = 0.2
# How long a part is planned to take. The job ends after 90 minutes, so the
# estimate may be wrong by half.
PART_MINUTES = 45
MAX_PARTS = 20


def git(*args: str) -> str:
    return subprocess.run(["git", *args], cwd=REPO_ROOT, capture_output=True, text=True, check=True).stdout


def diff_base() -> str:
    """DELTA_BASE when set, else the merge base with main (#2535, #2660)."""
    delta = os.environ.get("DELTA_BASE", "").strip()
    if delta:
        return delta
    for ref in ("origin/main", "main"):
        try:
            return git("merge-base", ref, "HEAD").strip()
        except subprocess.CalledProcessError:
            continue
    raise SystemExit("FAIL mutation-diff: no merge base with main")


def security_packages() -> set[str]:
    out = set()
    for line in SECURITY_LIST.read_text().splitlines():
        line = line.split("#", 1)[0].strip()
        if line:
            out.add(line.rstrip("/"))
    return out


def changed_packages(base: str) -> list[str]:
    """The package directories under pkg/ and internal/ with a changed,
    existing, non-test Go file, in path order."""
    names = git("diff", "--name-only", base, "--", *ROOTS).split()
    names += git("ls-files", "--others", "--exclude-standard", "--", *ROOTS).split()
    dirs = set()
    for name in names:
        if not name.endswith(".go") or name.endswith("_test.go") or name.startswith(SKIP_PREFIXES):
            continue
        if (REPO_ROOT / name).is_file():
            dirs.add(str(Path(name).parent))
    return sorted(dirs)


def changed_lines(base: str, pkgs: list[str]) -> dict[str, int]:
    """How many lines of production Go each package adds since base."""
    lines = dict.fromkeys(pkgs, 0)

    def add(name: str, n: int) -> None:
        pkg = str(Path(name).parent)
        if name.endswith(".go") and not name.endswith("_test.go") and pkg in lines:
            lines[pkg] += n

    for row in git("diff", "--numstat", "--no-renames", base, "--", *ROOTS).splitlines():
        added, _, name = row.split("\t", 2)
        if added.isdigit():
            add(name, int(added))
    for name in git("ls-files", "--others", "--exclude-standard", "--", *ROOTS).splitlines():
        if name.endswith(".go"):
            add(name, len((REPO_ROOT / name).read_text(errors="replace").splitlines()))
    return lines


def seconds(lines: int) -> float:
    return START_SECONDS + LINE_SECONDS * lines


def part_count(lines: dict[str, int]) -> int:
    total = sum(seconds(n) for n in lines.values())
    return min(MAX_PARTS, max(1, math.ceil(total / (PART_MINUTES * 60))))


def split(lines: dict[str, int], parts: int, secure: set[str]) -> list[list[str]]:
    """The packages of each part: the longest first, each to the part that has
    the least to do, and in a part the security packages first."""
    loads = [0.0] * parts
    out: list[list[str]] = [[] for _ in range(parts)]
    for pkg in sorted(lines, key=lambda p: (p not in secure, -lines[p], p)):
        i = loads.index(min(loads))
        out[i].append(pkg)
        loads[i] += seconds(lines[pkg])
    return out


def copy_module(dst: Path) -> None:
    """The files of the working tree under dst, without LEFT_OUT, with a .git
    file that names the repository."""
    names = git("ls-files", "-z", "--cached", "--others", "--exclude-standard").split("\0")
    for name in dict.fromkeys(names):
        src = REPO_ROOT / name
        if not name or name.startswith(LEFT_OUT) or not src.is_file():
            continue
        to = dst / name
        to.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(src, to)
    (dst / ".git").write_text(f"gitdir: {git('rev-parse', '--absolute-git-dir').strip()}\n")


@dataclass
class Mutant:
    file: str
    line: int
    column: int
    kind: str

    def __str__(self) -> str:
        return f"LIVED {self.kind} at {self.file}:{self.line}:{self.column}"


def survivors(pkg: str, report: dict) -> list[Mutant]:
    out = []
    for f in report.get("files") or []:
        for m in f.get("mutations") or []:
            if m.get("status") == "LIVED":
                out.append(Mutant(f"{pkg}/{f.get('file_name', '')}", int(m.get("line", 0)),
                                  int(m.get("column", 0)), m.get("type", "")))
    return out


def counts(report: dict) -> str:
    """How many mutants on changed lines ended how, for the log."""
    ended = Counter(m.get("status", "") for f in report.get("files") or [] for m in f.get("mutations") or [])
    ended.pop("SKIPPED", None)  # on a line the change does not touch
    return ", ".join(f"{n} {status.lower()}" for status, n in sorted(ended.items())) or "none"


def finds_itself(pkg_dir: Path) -> bool:
    """Whether a test of the package looks for files beside its own source,
    whose path -trimpath takes out of the binary."""
    return any("runtime.Caller(" in f.read_text(errors="replace") for f in pkg_dir.glob("*_test.go"))


@contextmanager
def alone(pkg_dir: Path) -> Iterator[None]:
    """Without the tests of the packages below pkg_dir, which gremlins runs too
    when it reads what the package's own tests cover: internal/httpserver has
    ninety packages below it, and each has a run of its own. The next package
    is run in the same copy, so they are put back."""
    tests = [f for f in pkg_dir.rglob("*_test.go") if f.parent != pkg_dir]
    for f in tests:
        f.rename(f.with_suffix(".aside"))
    try:
        yield
    finally:
        for f in tests:
            f.with_suffix(".aside").rename(f)


def run_package(module: Path, pkg: str, base: str, timeout: int) -> tuple[dict | None, str]:
    """gremlins' report on the package, or None when it did not finish, with
    what it printed."""
    pkg_dir = module / pkg
    with tempfile.TemporaryDirectory() as tmp:
        # gremlins copies the module into a work directory per worker under
        # TMPDIR and leaves it behind when a worker panics; one directory per
        # package, removed when the package is done, keeps a run from filling
        # the disk (it did, measuring this step on #2733's diff).
        work = Path(tmp) / "work"
        work.mkdir()
        # -vet=off: a mutant is killed by a test, not by what vet makes of it.
        # -count=1: the time one mutant gets is a multiple of the coverage run's,
        # which must therefore not come from the cache.
        # -trimpath: without it the build cache keeps a package by its directory,
        # so each worker compiled every dependency again in its own copy, inside
        # the time of its first mutant, which then ended as timed out.
        flags = " -vet=off -count=1" + ("" if finds_itself(pkg_dir) else " -trimpath")
        env = dict(os.environ, TMPDIR=str(work), GIT_OPTIONAL_LOCKS="0",
                   GOFLAGS=(os.environ.get("GOFLAGS", "") + flags).strip(),
                   GIT_CONFIG_COUNT="2", GIT_CONFIG_KEY_0="diff.relative", GIT_CONFIG_VALUE_0="true",
                   GIT_CONFIG_KEY_1="diff.context", GIT_CONFIG_VALUE_1="0")
        out_json = Path(tmp) / "gremlins.json"
        cmd = ["gremlins", "unleash", "--diff", base, "--timeout-coefficient", "3",
               "--exclude-files", "/", "--workers", os.environ.get("MUTATION_WORKERS", "0"), "-o", str(out_json), str(pkg_dir)]
        try:
            with alone(pkg_dir):
                proc = subprocess.run(cmd, cwd=pkg_dir, env=env, capture_output=True, text=True, timeout=timeout)
        except subprocess.TimeoutExpired:
            return None, f"did not finish in {timeout}s"
        if proc.returncode != 0 or not out_json.is_file():
            return None, (proc.stdout + proc.stderr)[-2000:]
        return json.loads(out_json.read_text() or "{}"), ""


def arguments() -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Mutation testing on the lines a change touches.")
    parser.add_argument("--plan", action="store_true", help="print the parts as a JSON list and run nothing")
    parser.add_argument("--part", default="", metavar="N/OF", help="run one part of the packages, for example 2/4")
    return parser.parse_args()


def chosen(part: str, lines: dict[str, int], secure: set[str]) -> list[str]:
    """The packages of part ("2/4"), all of them without one."""
    try:
        n, of = (int(x) for x in (part or "1/1").split("/"))
    except ValueError:
        n = of = 0
    if not 1 <= n <= of:
        raise SystemExit(f"FAIL mutation-diff: --part {part} is not N/OF with N from 1 to OF")
    return split(lines, of, secure)[n - 1]


def main() -> int:
    args = arguments()
    base = diff_base()
    lines = changed_lines(base, changed_packages(base))
    if args.plan:
        parts = part_count(lines)
        print(json.dumps([f"{n}/{parts}" for n in range(1, parts + 1)]))
        return 0
    if not lines:
        print(f"mutation-diff: no production Go under pkg/ or internal/ changed since {base[:12]}; skipped")
        return 0
    secure = security_packages()
    pkgs = chosen(args.part, lines, secure)
    with tempfile.TemporaryDirectory() as tmp:
        module = Path(tmp) / "module"
        module.mkdir()
        copy_module(module)
        failed = check(module, pkgs, secure, base)
    if failed:
        print("\nFAIL mutation-diff: mutants survived on changed lines of a security-critical package "
              f"({SECURITY_LIST.relative_to(REPO_ROOT)}); add a test that kills each:")
        for f in failed:
            print(f"  {f}")
        return 1
    print(f"mutation-diff: {len(pkgs)} of {len(lines)} package(s) checked since {base[:12]}")
    return 0


def check(module: Path, pkgs: list[str], secure: set[str], base: str) -> list[str]:
    """Runs the packages, printing each, and returns what fails the step."""
    timeout = int(os.environ.get("MUTATION_PACKAGE_TIMEOUT", "900"))
    failed = []
    for pkg in pkgs:
        critical = pkg in secure
        label = " (security-critical)" if critical else ""
        print(f"mutation-diff: {pkg}{label}", flush=True)
        began = time.monotonic()
        report, why = run_package(module, pkg, base, timeout)
        if report is None:
            print(f"  gremlins did not finish: {why}")
            if critical:
                failed.append(f"{pkg}: gremlins did not finish, so its changed lines are unproven")
            continue
        lived = survivors(pkg, report)
        for m in lived:
            print(f"  {m}")
            if critical:
                failed.append(str(m))
        if not lived:
            print("  no mutant on a changed line survived")
        print(f"  mutants on changed lines: {counts(report)}")
        print(f"  {time.monotonic() - began:.0f}s")
    return failed


if __name__ == "__main__":
    sys.exit(main())
