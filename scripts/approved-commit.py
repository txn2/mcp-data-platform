#!/usr/bin/env python3
"""A picture that was approved is not changed to make a test pass (#3741).

The pictures under ui/e2e/approved/pictures are the mockups as the maintainer
approved them. The epic names the commit that holds them, on a line of its body
that says `approved pictures` and gives the commit in backticks, and a pull
request names its epic (`Epic: #3733`).

This reads a pull request, takes every picture it adds, changes or removes, and
fails unless that commit holds the same: the same bytes, or none where the
picture is removed. A new approval is a new commit, named by the epic.

  approved-commit.py <pull request number> <base commit>
"""

from __future__ import annotations

import json
import re
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
PICTURES = "ui/e2e/approved/pictures"
EPIC = re.compile(r"\bepic:?\s+#(\d+)", re.IGNORECASE)
LISTED = 1000
COMMIT = re.compile(r"approved pictures[^\n]*?`([0-9a-f]{7,40})`", re.IGNORECASE)


def run(*args: str) -> str:
    return subprocess.run(args, cwd=ROOT, check=True, capture_output=True, text=True).stdout.strip()


def changed(base: str) -> list[str]:
    """The pictures that differ between the base and this tree."""
    return run("git", "diff", "--name-only", "--no-renames", base, "HEAD", "--", PICTURES).splitlines()


def blob(path: str) -> str:
    """The content id of a file in this tree, "" when it has none."""
    listed = run("git", "ls-tree", "HEAD", "--", path)
    return listed.split()[2] if listed else ""


def approved(pull: str) -> tuple[str, dict[str, str]]:
    """The commit the pull request's epic names, and the pictures it holds."""
    text = run("gh", "api", f"repos/{{owner}}/{{repo}}/pulls/{int(pull)}", "--jq", '.body // ""')
    epic = EPIC.search(text)
    if not epic:
        raise SystemExit("approved-commit: the pull request changes approved pictures and names no epic (`Epic: #<n>`)")
    body = run("gh", "api", f"repos/{{owner}}/{{repo}}/issues/{epic.group(1)}", "--jq", '.body // ""')
    named = COMMIT.search(body)
    if not named:
        raise SystemExit(f"approved-commit: #{epic.group(1)} names no commit of its approved pictures")
    commit = named.group(1)
    held = json.loads(run("gh", "api", f"repos/{{owner}}/{{repo}}/contents/{PICTURES}?ref={commit}"))
    if len(held) >= LISTED:
        raise SystemExit(f"approved-commit: GitHub lists {LISTED} files of a folder and {PICTURES} has more")
    return commit, {f["path"]: f["sha"] for f in held}


def main(argv: list[str]) -> int:
    if len(argv) != 2:
        print(__doc__)
        return 2
    paths = changed(argv[1])
    if not paths:
        print("approved-commit: no approved picture changed")
        return 0
    commit, held = approved(argv[0])
    other = [p for p in paths if blob(p) != held.get(p, "")]
    if other:
        print(f"approved-commit: {len(other)} of {len(paths)} pictures are not the approved ones ({commit[:12]}):")
        print("\n".join(f"  {p.removeprefix(PICTURES + '/')}" for p in other))
        print("A picture is changed by a new approval: the epic then names the commit that holds it.")
        return 1
    print(f"approved-commit: {len(paths)} pictures, all as approved in {commit[:12]}")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
