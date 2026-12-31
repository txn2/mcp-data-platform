#!/usr/bin/env python3
"""The acceptance environments of test/acceptance/environments.txt (#2219).

  flags [env] [--tickets n,n]
                the go test flags that run one environment's criteria: with no
                env (or "dev"), -skip every environment's criteria and say on
                stderr which were left out and where they run; with an env,
                -run its criteria. --tickets runs those tickets' plain-stack
                criteria.
  vars <env>    the dev stack's variables for env, one NAME=value per line.
  services <env>  the services the run starts beside the stack, one per line.
  nightly       the environments the E2E Nightly runs, one per line.

scripts/acceptance-plan.py reads the same files through this module and splits
the criteria into the groups the E2E Nightly runs (#3726).

An unknown environment is an error naming the known ones.
"""

from __future__ import annotations

import argparse
import re
import shlex
import sys
from dataclasses import dataclass, field
from pathlib import Path

MANIFEST = Path(__file__).resolve().parent.parent / "test" / "acceptance" / "environments.txt"
DEV = "dev"
CRITERION = re.compile(r"^func TestIssue(\d+)_", re.MULTILINE)
CRITERION_NAME = re.compile(r"^func (TestIssue(\d+)_\w+)\(", re.MULTILINE)
TIME_SENSITIVE = MANIFEST.parent / "time-sensitive.txt"
# How long the slow criteria took on the runner, measured (#3726). One that is
# not listed is short, or new.
DURATIONS = MANIFEST.parent / "durations.tsv"
LISTED_SECONDS = 3.0
UNKNOWN_SECONDS = 1.0


@dataclass
class Environment:
    name: str
    pattern: str
    variables: list[str] = field(default_factory=list)
    services: list[str] = field(default_factory=list)
    manual: bool = False


def load(path: Path = MANIFEST) -> list[Environment]:
    envs: list[Environment] = []
    for number, line in enumerate(path.read_text(encoding="utf-8").splitlines(), 1):
        line = line.strip()
        if not line or line.startswith("#"):
            continue
        tokens = line.split()
        if len(tokens) < 2:
            raise ValueError(f"{path.name}:{number}: an environment needs a name and a -run pattern")
        env = Environment(name=tokens[0], pattern=tokens[1])
        for token in tokens[2:]:
            if token == "manual":
                env.manual = True
            elif token.startswith("+"):
                env.services.append(token[1:])
            elif "=" in token:
                env.variables.append(token)
            else:
                raise ValueError(f"{path.name}:{number}: {token!r} is neither NAME=value, +service nor manual")
        if env.name == DEV or any(e.name == env.name for e in envs):
            raise ValueError(f"{path.name}:{number}: environment {env.name!r} is reserved or named twice")
        envs.append(env)
    return envs


def find(envs: list[Environment], name: str) -> Environment:
    for env in envs:
        if env.name == name:
            return env
    known = ", ".join([DEV] + [e.name for e in envs])
    raise SystemExit(f"acceptance: no environment {name!r} in {MANIFEST.name}; the environments are {known}")


def flags(envs: list[Environment], name: str) -> str:
    if name in ("", DEV):
        if not envs:
            return ""
        for env in envs:
            where = "they run by hand" if env.manual else "the E2E Nightly runs them"
            print(f"acceptance: left out {env.pattern}, which needs the {env.name} environment "
                  f"(ACCEPTANCE_ENV={env.name}; {where})", file=sys.stderr)
        return "-skip " + shlex.quote("|".join(e.pattern for e in envs))
    return "-run " + shlex.quote(find(envs, name).pattern)


def tickets(directory: Path) -> list[int]:
    """The ticket numbers the acceptance files under directory hold criteria for."""
    found: set[int] = set()
    for path in directory.glob("*_test.go"):
        found.update(int(n) for n in CRITERION.findall(path.read_text()))
    return sorted(found)


def pack(cost: dict[int, float], count: int) -> list[list[int]]:
    """The keys of cost in count groups of about the same total, each taking
    the longest one left into the group that is shortest so far."""
    groups: list[list[int]] = [[] for _ in range(count)]
    totals = [0.0] * count
    for key in sorted(cost, key=lambda k: (-cost[k], k)):
        shortest = totals.index(min(totals))
        groups[shortest].append(key)
        totals[shortest] += cost[key]
    return [sorted(g) for g in groups]


def durations(path: Path = DURATIONS) -> dict[str, float]:
    """The measured seconds of each slow criterion."""
    if not path.is_file():
        return {}
    rows = (line.split("\t") for line in path.read_text(encoding="utf-8").splitlines() if line and not line.startswith("#"))
    return {name: float(seconds) for name, seconds in rows}


def write_durations(seconds: dict[str, float], path: Path = DURATIONS) -> None:
    slow = sorted((n, s) for n, s in seconds.items() if s >= LISTED_SECONDS)
    head = (f"# The criteria that take {LISTED_SECONDS:.0f} seconds or more on the runner, and how many. The E2E Nightly's\n"
            "# groups are made of about the same length from it. A criterion that is not here counts as\n"
            f"# {UNKNOWN_SECONDS:.0f} second. Written by `make acceptance-durations RUN=<id>`.\n")
    path.write_text(head + "".join(f"{n}\t{s:.0f}\n" for n, s in slow), encoding="utf-8")


def group_flags(envs: list[Environment], group: list[int]) -> str:
    """The plain stack's flags limited to the criteria of the tickets in group."""
    run = "-run " + shlex.quote("^TestIssue(" + "|".join(str(n) for n in group) + ")_")
    skip = flags(envs, DEV)
    return f"{run} {skip}".strip()


def ticket_flags(envs: list[Environment], spec: str) -> str:
    """The plain stack's flags limited to the tickets a spec written n,n names."""
    if not re.fullmatch(r"\d+(,\d+)*", spec):
        raise SystemExit(f"acceptance: tickets {spec!r} is not n,n,...")
    return group_flags(envs, sorted({int(n) for n in spec.split(",")}))


def time_sensitive(path: Path = TIME_SENSITIVE) -> tuple[list[str], set[str]]:
    """The criteria time-sensitive.txt lists for repetition, and the ones it
    marks once, which are never repeated, a changed ticket's included."""
    names, once = [], set()
    for line in path.read_text(encoding="utf-8").splitlines():
        tokens = line.split()
        if not tokens or tokens[0].startswith("#"):
            continue
        if len(tokens) > 2 and tokens[2] == "once":
            once.add(tokens[0])
            continue
        names.append(tokens[0])
    return names, once


def criteria(directory: Path) -> dict[str, int]:
    """Every criterion the acceptance files declare, with its ticket."""
    found: dict[str, int] = {}
    for path in directory.glob("*_test.go"):
        for name, number in CRITERION_NAME.findall(path.read_text()):
            found[name] = int(number)
    return found


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="command", required=True)
    flags_cmd = sub.add_parser("flags")
    flags_cmd.add_argument("env", nargs="?", default="")
    flags_cmd.add_argument("--tickets", default="")
    sub.add_parser("vars").add_argument("env")
    sub.add_parser("services").add_argument("env")
    sub.add_parser("nightly")
    args = parser.parse_args(argv)
    envs = load()
    if args.command == "flags" and args.tickets and args.env not in ("", DEV):
        raise SystemExit(f"acceptance: --tickets selects the plain stack's criteria, not {args.env}'s")
    if args.command == "flags" and args.tickets:
        print(ticket_flags(envs, args.tickets))
    elif args.command == "flags":
        print(flags(envs, args.env))
    elif args.command == "nightly":
        print("\n".join([DEV] + [e.name for e in envs if not e.manual]))
    elif args.env in ("", DEV):
        pass
    elif args.command == "vars":
        print("\n".join(find(envs, args.env).variables))
    else:
        print("\n".join(find(envs, args.env).services))
    return 0


if __name__ == "__main__":
    sys.exit(main())
