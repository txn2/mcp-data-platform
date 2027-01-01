#!/usr/bin/env python3
"""What one run of the E2E Nightly still has to prove, and whether it did (#3726).

Every acceptance criterion runs once per change. The first run of a pull
request runs all of them, in groups of about the same measured length. A push
after it runs the criteria that have not passed, those the push changed, and
those of the tickets its commits name, and carries the rest from the runs that
passed them.

  plan          read the event, choose the criteria, write the plan (--out) and
                the job matrix ($GITHUB_OUTPUT)
  flags         print the go test flags of one group of a plan
  results       read a go test -json stream into {criterion: outcome}
  ledger        merge a plan and its groups' results into what has passed on
                the pull request; exit 1 unless everything has
  repeat-plan   the time-sensitive criteria and those changed on main in the
                last days, for the scheduled repeat
  flaky         print the criteria that both failed and passed in a repeat
  durations     rewrite test/acceptance/durations.tsv from a run's streams

What a push changed decides its run (classify):

  everything    a migration, sign-in, permissions, encryption, a dependency,
                the dev stack or the way the suite runs
  its own       test/acceptance/issue_<n>*_test.go, and a browser spec a
                criterion names
  nothing       docs, unit tests, the gates and the workflows of other jobs
  named         anything else is product code. A commit of the push says which
                older tickets it can affect, in a trailer:
                    Affects: #2705, #2908
                    Affects: none, only a label on the admin page
                A push that changes product code and says neither is refused.

What a run proved is kept in its `acceptance-ledger` artifact, with the two
commits it tested. A run that finds no ledger on an ancestor runs everything.
"""

from __future__ import annotations

import argparse
import datetime
import importlib.util
import json
import math
import os
import re
import shlex
import subprocess
import sys
import tempfile
import urllib.parse
from pathlib import Path

SCRIPTS = Path(__file__).resolve().parent
ROOT = SCRIPTS.parent
ACCEPTANCE = ROOT / "test" / "acceptance"
LEDGER = "acceptance-ledger"
# How many groups the plain stack's criteria are split into, and how many
# minutes of criteria a smaller run gives each.
GROUPS = 12
GROUP_MINUTES = 20
REPEAT_COUNT = 5
REPEAT_GROUPS = 6
# The suites that run beside the criteria: the real-dependency suites, the
# upgrade from the last release, and the browser suite the Go binary serves.
SUITES = ("e2e", "upgrade", "viewer")


def sibling(name: str):
    """Another script of this directory, as a module."""
    spec = importlib.util.spec_from_file_location(name.replace("-", "_"), SCRIPTS / f"{name}.py")
    module = importlib.util.module_from_spec(spec)
    sys.modules[spec.name] = module
    spec.loader.exec_module(module)
    return module


env = sibling("acceptance-env")


# --- what a push changed ------------------------------------------------------

CRITERIA_FILE = re.compile(r"^test/acceptance/issue_(\d+)(?:_\w+)?_test\.go$")
EVERYTHING = tuple(re.compile(p) for p in (
    r"^pkg/database/migrate/",
    r"^(pkg|internal)/(?!.*_test\.go$).*(auth|oidc|persona|signin|sessionlogin|browsersession|permission|visib|fieldcrypt|encrypt|access/|/access)",
    r"^(pkg|internal)/(?!.*_test\.go$).*(secret|apikey|token|grant|share|sqlgate|scriptgate|pathtemplate|routepolicy|hostlist|egressguard|pkg/session/|internal/selfcall/|approval/)",
    r"^go\.(mod|sum)$", r"^ui/package(-lock)?\.json$", r"^dev/", r"^docker-compose", r"^Dockerfile",
    r"^scripts/(acceptance(?!-runs\.tsv$)|release-acceptance)[^/]*$", r"^test/acceptance/(environments\.txt|(?!issue_\d)\w+_test\.go)$",
    r"^\.github/workflows/(e2e-nightly|acceptance-run)\.yml$",
))
NOTHING = tuple(re.compile(p) for p in (
    r"^docs/", r"^[^/]+\.md$", r"^\.(claude|github|semgrep)", r"^(bench|test/gates|test/load|test/structure)/",
    r"^test/acceptance/(durations\.tsv|time-sensitive\.txt|[\w-]*exempt[\w-]*\.txt)$",
    r"^(?!test/).*_test\.go$", r"^ui/.*\.test\.tsx?$", r"^ui/e2e/(approved|screenshots)/",
    r"^(scripts/|Makefile$|mkdocs\.yml$|codecov\.yml$|\.golangci\.yml$|osv-scanner\.toml$|\.govulncheck)",
))


def classify(paths: list[str], named_by: dict[str, str]) -> dict:
    """The paths of a push, sorted by what each asks for. named_by is every
    criteria file's text, to find the ones that name a browser spec."""
    out: dict = {"everything": [], "tickets": set(), "suites": set(), "product": []}
    for path in paths:
        if m := CRITERIA_FILE.match(path):
            out["tickets"].add(int(m.group(1)))
        elif any(p.search(path) for p in EVERYTHING):
            out["everything"].append(path)
        elif path.startswith("test/e2e/"):
            out["suites"].add("e2e")
        elif path.startswith("test/upgrade/"):
            out["suites"].add("upgrade")
        elif path.startswith("ui/e2e/") and not any(p.search(path) for p in NOTHING):
            out["tickets"] |= tickets_naming(path, named_by)
            out["suites"].add("viewer")
        elif not any(p.search(path) for p in NOTHING):
            out["product"].append(path)
    return out


def tickets_naming(spec: str, named_by: dict[str, str]) -> set[int]:
    """The tickets whose criteria run a browser spec: they name its file, or
    the configuration of its directory."""
    inside = spec.removeprefix("ui/")
    folder = inside.rsplit("/", 1)[0] + "/"
    return {int(CRITERIA_FILE.match(f).group(1)) for f, text in named_by.items() if inside in text or folder in text}


AFFECTS_NONE = re.compile(r"^none\b[\s,:(-]*(\S.*)?$", re.IGNORECASE)


def affected(trailers: list[str]) -> tuple[bool, set[int]]:
    """Whether the push says which tickets it can affect, and which."""
    said, tickets = False, set()
    for line in trailers:
        line = line.strip()
        if not line:
            continue
        if m := AFFECTS_NONE.match(line):
            if not m.group(1):
                raise SystemExit("acceptance-plan: `Affects: none` gives its reason: `Affects: none, <why>`")
            said = True
            continue
        numbers = re.findall(r"#?(\d+)", line)
        if not numbers or re.sub(r"[#\d,\s]", "", line):
            raise SystemExit(f"acceptance-plan: `Affects: {line}` is neither a list of tickets nor `none, <why>`")
        said = True
        tickets |= {int(n) for n in numbers}
    return said, tickets


# --- groups -------------------------------------------------------------------


def group(name: str, environment: str, criteria: list[str], count: int = 1) -> dict:
    return {"group": name, "environment": environment, "criteria": sorted(criteria), "count": count, "viewer": False}


def groups_of(chosen: set[str], full: bool, seconds: dict[str, float], count: int = 1, most: int = GROUPS) -> list[dict]:
    """The jobs that run the chosen criteria: one per environment that has any,
    and the plain stack's in groups of about the same length. A ticket's
    criteria stay together, since one may read what an earlier one left."""
    declared, envs = env.criteria(ACCEPTANCE), [e for e in env.load() if not e.manual]
    by_env = {e.name: [n for n in chosen if re.search(e.pattern, n)] for e in envs}
    elsewhere = {n for names in by_env.values() for n in names}
    tickets: dict[int, list[str]] = {}
    for name in sorted(chosen - elsewhere):
        tickets.setdefault(declared[name], []).append(name)
    cost = {t: count * sum(seconds.get(n, env.UNKNOWN_SECONDS) for n in names) for t, names in tickets.items()}
    parts = most if full else min(most, math.ceil(sum(cost.values()) / 60 / GROUP_MINUTES))
    packed = env.pack(cost, max(parts, 1)) if tickets else []
    out = [group(f"dev-{i}", env.DEV, [n for t in part for n in tickets[t]], count) for i, part in enumerate(packed, 1) if part]
    out += [group(name, name, names, count) for name, names in by_env.items() if names]
    return out


def required() -> set[str]:
    """Every criterion a change has to pass: all but the ones run by hand or
    by a job of their own."""
    manual = [re.compile(e.pattern) for e in env.load() if e.manual]
    return {n for n in env.criteria(ACCEPTANCE) if not any(p.search(n) for p in manual)}


# --- the plan -----------------------------------------------------------------


def full_plan(reason: str) -> dict:
    return finish({"mode": "full", "reason": reason, "carried": {}, "suites": dict.fromkeys(SUITES, "")},
                  groups_of(required(), True, env.durations()))


def follow_up_plan(ledger: dict, paths: list[str], trailers: list[str]) -> dict:
    """The plan of a push after a run whose ledger is given."""
    found = classify(paths, {f"test/acceptance/{p.name}": p.read_text(encoding="utf-8") for p in ACCEPTANCE.glob("issue_*_test.go")})
    if found["everything"]:
        return full_plan(f"the push changes {listed(found['everything'])}")
    said, tickets = affected(trailers)
    if found["product"] and not said:
        raise SystemExit(
            f"acceptance-plan: the push changes product code ({listed(found['product'])}) and no commit of it says which "
            "older tickets it can affect. Add a trailer to a commit: `Affects: #2705, #2908`, or `Affects: none, <why>`.")
    declared, wanted = env.criteria(ACCEPTANCE), required()
    if unknown := tickets - set(declared.values()):
        raise SystemExit(f"acceptance-plan: Affects names tickets without criteria: {sorted(unknown)}")
    again = {n for n in wanted if declared[n] in tickets | found["tickets"]}
    carried = {n: url for n, url in ledger["passed"].items() if n in wanted - again}
    suites = {s: ledger["suites"].get(s, "") for s in SUITES}
    for s in SUITES if found["product"] else found["suites"]:
        suites[s] = ""
    chosen = wanted - set(carried)
    reason = (f"{len(chosen)} criteria: those that had not passed, {len(found['tickets'])} changed tickets and "
              f"{len(tickets)} named by the push. {len(carried)} are carried")
    return finish({"mode": "follow-up", "reason": reason, "carried": carried, "suites": suites},
                  groups_of(chosen, False, env.durations()))


def finish(plan: dict, groups: list[dict]) -> dict:
    """The plan with its groups. The viewer suite runs on a plain stack: with
    the first group of one, or on its own when no criterion needs one."""
    if not plan["suites"]["viewer"]:
        first = next((g for g in groups if g["environment"] == env.DEV), None)
        if first is None:
            first = group("dev-1", env.DEV, [])
            groups.append(first)
        first["viewer"] = True
    plan["groups"] = groups
    return plan


def listed(paths: list[str]) -> str:
    return ", ".join(paths[:4]) + (f" and {len(paths) - 4} more" if len(paths) > 4 else "")


def previous_ledger(delta, repo: str, branch: str, head: str) -> dict | None:
    """What the pull request's last run proved, from the newest run on an
    ancestor of head that kept a ledger, with the merge it tested rebuilt."""
    runs = delta.gh_json(f"repos/{repo}/actions/workflows/e2e-nightly.yml/runs?event=pull_request&status=completed"
                         f"&branch={urllib.parse.quote(branch, safe='')}&per_page=20").get("workflow_runs", [])
    for run in runs:
        sha = run.get("head_sha", "")
        if not delta.is_commit(sha) or subprocess.run(["git", "merge-base", "--is-ancestor", sha, head], cwd=ROOT).returncode:
            continue
        with tempfile.TemporaryDirectory() as tmp:
            got = subprocess.run(["gh", "run", "download", str(run["id"]), "-R", repo, "-n", LEDGER, "-D", tmp],
                                 cwd=ROOT, capture_output=True, text=True)
            if got.returncode:
                continue
            ledger = json.loads((Path(tmp) / "ledger.json").read_text(encoding="utf-8"))
        if not delta.is_commit(ledger["main"]):
            subprocess.run(["git", "fetch", "--quiet", "origin", ledger["main"]], cwd=ROOT, capture_output=True)
        ledger["base"] = delta.rebuild(ledger["head"], ledger["main"])
        if delta.git("rev-parse", ledger["base"] + "^{tree}") != ledger["tree"]:
            return None
        return ledger
    return None


def plan_for_event() -> dict:
    event, action = os.environ.get("GITHUB_EVENT_NAME", ""), os.environ.get("EVENT_ACTION", "")
    if event != "pull_request":
        return full_plan(f"a {event or 'local'} run runs everything")
    if action != "synchronize":
        return full_plan(f"a pull request's {action} run runs everything")
    delta, head = sibling("ci-delta"), os.environ["PR_HEAD_SHA"]
    try:
        ledger = previous_ledger(delta, os.environ["GITHUB_REPOSITORY"], os.environ["PR_HEAD_REF"], head)
    except (subprocess.CalledProcessError, SystemExit, ValueError, KeyError) as err:
        return full_plan(f"what the last run proved could not be read ({err})")
    if ledger is None:
        return full_plan("no earlier run of this pull request kept what it proved")
    moved = [p for p in delta.git("diff", "--name-only", ledger["main"], tested()["main"]).splitlines()
             if not any(n.search(p) for n in NOTHING)]
    if moved:
        return full_plan(f"main has moved since the last run: {listed(moved)}")
    trailers = delta.git("log", "--no-merges", "--format=%(trailers:key=Affects,valueonly)", f"{ledger['head']}..{head}")
    return follow_up_plan(ledger, delta.changed_files(ledger["base"]), trailers.splitlines())


def tested() -> dict:
    """The two commits this run tests, and their merge's tree. A run that is
    not of a pull request tests one commit."""
    def git(*args: str) -> str:
        return subprocess.run(["git", *args], cwd=ROOT, check=True, capture_output=True, text=True).stdout.strip()
    parents = git("log", "-1", "--format=%P").split()
    main, head = parents if len(parents) == 2 else (git("rev-parse", "HEAD"),) * 2
    return {"head": head, "main": main, "tree": git("rev-parse", "HEAD^{tree}")}


def matrix(plan: dict) -> list[dict]:
    keep = ("group", "environment", "count", "viewer")
    return [{k: g[k] for k in keep} for g in plan["groups"]]


def write_plan(plan: dict, out: Path) -> int:
    out.write_text(json.dumps(plan, indent=1), encoding="utf-8")
    outputs = {"groups": json.dumps(matrix(plan)), "e2e": str(not plan["suites"].get("e2e")).lower(),
               "upgrade": str(not plan["suites"].get("upgrade")).lower()}
    print(f"{plan['mode']}: {plan['reason']}")
    seconds = env.durations()
    for g in plan["groups"]:
        minutes = g["count"] * sum(seconds.get(n, env.UNKNOWN_SECONDS) for n in g["criteria"]) / 60
        print(f"  {g['group']}: {len(g['criteria'])} criteria, about {minutes:.0f} minutes" + (", and the viewer suite" if g["viewer"] else ""))
    if path := os.environ.get("GITHUB_OUTPUT"):
        with open(path, "a", encoding="utf-8") as fh:
            fh.writelines(f"{k}={v}\n" for k, v in outputs.items())
    return 0


# --- results ------------------------------------------------------------------

CRITERION = re.compile(r"^TestIssue\d+_\w+$")


def outcomes(stream: str) -> dict[str, dict]:
    """Each criterion a go test -json stream started: how often it passed,
    failed, was skipped, or never finished, and the seconds of the run it took.
    Criteria that run at the same time share those seconds, so the times of a
    group add up to how long it ran. They are read from the events: a test's
    own Elapsed leaves out its parallel parts."""
    out: dict[str, dict] = {}
    running: set[str] = set()
    before: datetime.datetime | None = None
    for line in stream.splitlines():
        try:
            event = json.loads(line)
        except json.JSONDecodeError:
            continue
        name, action = event.get("Test") or "", event.get("Action")
        if not CRITERION.match(name) or action not in ("run", "pause", "cont", "pass", "fail", "skip"):
            continue
        at = datetime.datetime.fromisoformat(event["Time"].replace("Z", "+00:00"))
        for other in running:
            out[other]["seconds"] += (at - before).total_seconds() / len(running)
        before = at
        row = out.setdefault(name, {"run": 0, "pass": 0, "fail": 0, "skip": 0, "seconds": 0.0})
        if action in ("run", "cont"):
            running.add(name)
        else:
            running.discard(name)
        if action in row:
            row[action] += 1
    return out


def passed(row: dict) -> bool:
    return row["run"] > 0 and row["fail"] == 0 and row["pass"] + row["skip"] == row["run"]


def settle(plan: dict, results: list[dict], suites: dict[str, str], commits: dict, url: str) -> tuple[dict, list[str]]:
    """The ledger after a run, and what still has not passed."""
    done = dict(plan["carried"])
    done.update({n: url for r in results for n, row in r.get("criteria", {}).items() if passed(row)})
    held = {s: plan["suites"].get(s) or (url if suites.get(s) == "success" else "") for s in SUITES}
    missing = sorted(required() - set(done)) + [f"the {s} suite" for s in SUITES if not held[s]]
    return {**commits, "passed": done, "suites": held}, missing


def cmd_ledger(args: argparse.Namespace) -> int:
    plan = json.loads(args.plan.read_text(encoding="utf-8"))
    results = [json.loads(p.read_text(encoding="utf-8")) for p in sorted(args.results.glob("**/acceptance-results.json"))]
    suites = {"e2e": os.environ.get("E2E", ""), "upgrade": os.environ.get("UPGRADE", ""),
              "viewer": "success" if any(r.get("viewer") for r in results) else ""}
    server, repo, run = (os.environ.get(k, "") for k in ("GITHUB_SERVER_URL", "GITHUB_REPOSITORY", "GITHUB_RUN_ID"))
    ledger, missing = settle(plan, results, suites, tested(), f"{server}/{repo}/actions/runs/{run}")
    args.out.write_text(json.dumps(ledger, indent=1), encoding="utf-8")
    print(f"{len(ledger['passed'])} criteria have passed, {len(plan['carried'])} of them on an earlier run.")
    if missing:
        print(f"Not passed ({len(missing)}):\n  " + "\n  ".join(missing))
    elif os.environ.get("ACCEPTANCE") not in ("success", "skipped"):
        print("Every criterion passed, and a job of the run failed all the same: read its log.")
        return 1
    return 1 if missing else 0


def cmd_results(args: argparse.Namespace) -> int:
    text = args.stream.read_text(encoding="utf-8") if args.stream.is_file() else ""
    found = {"criteria": outcomes(text), "viewer": args.viewer.is_file() and args.viewer.read_text(encoding="utf-8").strip() == "passed"}
    args.out.write_text(json.dumps(found, indent=1), encoding="utf-8")
    return 0


def cmd_flaky(args: argparse.Namespace) -> int:
    """The criteria that both failed and passed in one repeat."""
    for path in sorted(args.results.glob("**/acceptance-results.json")):
        for name, row in json.loads(path.read_text(encoding="utf-8"))["criteria"].items():
            if row["fail"] and row["pass"]:
                print(f"{name} {row['fail']}/{row['run']}")
    return 0


def group_in(plan: Path, name: str) -> dict:
    for g in json.loads(plan.read_text(encoding="utf-8"))["groups"]:
        if g["group"] == name:
            return g
    raise SystemExit(f"acceptance-plan: the plan has no group {name!r}")


def cmd_flags(args: argparse.Namespace) -> int:
    g = group_in(args.plan, args.group)
    if g["criteria"]:
        print("-run " + shlex.quote("^(" + "|".join(g["criteria"]) + ")$"))
    return 0


# --- the scheduled repeat and the measured times ------------------------------


def repeat_plan(changed: list[str]) -> dict:
    """The criteria the scheduled repeat runs REPEAT_COUNT times: the
    time-sensitive ones and those of the tickets changed lately."""
    listed_names, once = env.time_sensitive()
    tickets = {int(m.group(1)) for p in changed if (m := CRITERIA_FILE.match(p))}
    wanted = {n for n, t in env.criteria(ACCEPTANCE).items() if n in listed_names or t in tickets}
    chosen = (wanted & required()) - once
    return {"mode": "repeat", "reason": f"{len(chosen)} criteria, {REPEAT_COUNT} times each", "carried": {},
            "suites": dict.fromkeys(SUITES, "not part of a repeat"),
            "groups": groups_of(chosen, False, env.durations(), REPEAT_COUNT, REPEAT_GROUPS)}


def cmd_repeat_plan(args: argparse.Namespace) -> int:
    log = subprocess.run(["git", "log", f"--since={args.days}.days", "--name-only", "--format=", "--", "test/acceptance"],
                         cwd=ROOT, check=True, capture_output=True, text=True).stdout
    return write_plan(repeat_plan(sorted(set(log.split()))), args.out)


def cmd_durations(args: argparse.Namespace) -> int:
    seconds: dict[str, float] = {}
    for stream in sorted(args.runs.glob("**/acceptance.jsonl")):
        for name, row in outcomes(stream.read_text(encoding="utf-8")).items():
            seconds[name] = max(seconds.get(name, 0.0), row["seconds"])
    declared = env.criteria(ACCEPTANCE)
    env.write_durations({n: s for n, s in seconds.items() if n in declared})
    print(f"acceptance-plan: wrote the times of {len(seconds)} criteria to {env.DURATIONS.relative_to(ROOT)}")
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="command", required=True)

    def command(name: str, run, *paths: str) -> argparse.ArgumentParser:
        p = sub.add_parser(name)
        for path in paths:
            p.add_argument(path, type=Path, required=True)
        p.set_defaults(run=run)
        return p

    command("plan", lambda a: write_plan(plan_for_event(), a.out), "--out")
    command("flags", cmd_flags, "--plan").add_argument("--group", required=True)
    command("results", cmd_results, "--stream", "--viewer", "--out")
    command("flaky", cmd_flaky, "--results")
    command("ledger", cmd_ledger, "--plan", "--results", "--out")
    command("repeat-plan", cmd_repeat_plan, "--out").add_argument("--days", type=int, default=2)
    command("durations", cmd_durations, "--runs")
    args = parser.parse_args()
    return args.run(args)


if __name__ == "__main__":
    sys.exit(main())
