#!/usr/bin/env python3
"""Release-candidate rules for a release tag (#2012).

A release is cut as one or more release candidates, vX.Y.Z-rcN, each run on a
staging deployment, and then the final tag vX.Y.Z on the exact commit the last
candidate was built from. Nothing merges between the accepted candidate and the
final tag: a fix is another candidate.

  check <tag>     refuse a tag that breaks the rules:
                  - a tag that is neither vX.Y.Z nor vX.Y.Z-rcN;
                  - a final tag on a commit other than its latest candidate's.
                  A final tag with no candidate is a release cut straight from
                  main and passes: a candidate is how a release is judged when
                  one is cut, not a precondition of every release.
                  - a final tag while the most recent E2E Nightly on main
                  failed (#2036), naming the run and its failing tests;
                  `release-without-nightly: <reason>` in the tag's annotation
                  releases over it. A candidate is not held to this: it may be
                  the fix the red night is waiting for. A passing nightly on
                  any branch whose commit has the tagged commit's tree counts
                  as the tag's own (#2487), unless a run on main that failed
                  finished after it.
                  - any tag, candidate or final, while an open issue carries
                  the `security` label: a secret reaching a sink, an
                  authorization bypass or a decryption oracle (CLAUDE.md,
                  No tag over a security finding; #2550). Nothing
                  releases over it: the fix closes the issue.
  previous <tag>  print the last FINAL release before <tag>: what the changelog
                  and the release gates measure from, so neither a final tag's
                  notes nor its checks shrink to what changed since a candidate.
  last            print the last FINAL release this commit comes after: what an
                  upgrade to this tree starts from (#2715). When this tree is
                  a final release's own, the one before it. With --published,
                  the last of them whose image can be pulled: a tag has none
                  while its release is built, or when the build failed.
"""

from __future__ import annotations

import argparse
import json
import re
import subprocess
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import e2e_nightly  # noqa: E402

REPO_ROOT = Path(__file__).resolve().parent.parent
TAG_RE = re.compile(r"^v(\d+)\.(\d+)\.(\d+)(?:-rc(\d+))?$")
NIGHTLY_OVERRIDE_RE = re.compile(r"^release-without-nightly:\s*\S", re.MULTILINE)
# SECURITY_LABEL marks an issue that holds every tag while it is open.
SECURITY_LABEL = "security"
IMAGE = "ghcr.io/txn2/mcp-data-platform"


def git(*args: str) -> str:
    return subprocess.run(["git", *args], cwd=REPO_ROOT, capture_output=True, text=True, check=True).stdout.strip()


def parse(tag: str) -> tuple[int, int, int, int | None] | None:
    m = TAG_RE.match(tag)
    if not m:
        return None
    rc = int(m.group(4)) if m.group(4) is not None else None
    return int(m.group(1)), int(m.group(2)), int(m.group(3)), rc


def tags() -> list[str]:
    return [t for t in git("tag", "--list", "v*").split() if parse(t)]


def commit_of(tag: str) -> str:
    return git("rev-list", "-n", "1", tag)


def candidates(final: str) -> list[str]:
    """The release candidates of a final tag, oldest first."""
    found = [t for t in tags() if t.startswith(final + "-rc")]
    return sorted(found, key=lambda t: parse(t)[3])  # type: ignore[index]


def annotation(tag: str) -> str:
    """The message of an annotated tag; empty for a lightweight or absent one."""
    try:
        if git("cat-file", "-t", f"refs/tags/{tag}") != "tag":
            return ""
        return git("tag", "-l", "--format=%(contents)", tag)
    except subprocess.CalledProcessError:
        return ""


def check_nightly(tag: str) -> int:
    """Refuse a final tag while the most recent E2E Nightly on main failed."""
    if NIGHTLY_OVERRIDE_RE.search(annotation(tag)):
        print(f"release tag: {tag} is released over the E2E Nightly (release-without-nightly).")
        return 0
    override = "or annotate the tag with `release-without-nightly: <reason>`"
    try:
        run = e2e_nightly.latest_run()
        same_tree = e2e_nightly.green_run_on_tree(e2e_nightly.tree_of(commit_of(tag)))
    except (OSError, subprocess.CalledProcessError) as err:
        detail = getattr(err, "stderr", "") or str(err)
        print(f"FAIL release tag: {tag}: the E2E Nightly's result could not be read ({detail.strip()}); "
              f"fix gh access {override}.", file=sys.stderr)
        return 1
    if same_tree is not None and (run is None or not run.failed or run.created <= same_tree.created):
        print(f"release tag: an E2E Nightly passed on {tag}'s tree ({same_tree.url}, "
              f"commit {same_tree.head_sha[:12]}).")
        return 0
    if run is None:
        print(f"FAIL release tag: {tag}: no E2E Nightly on main has finished; dispatch one {override}.",
              file=sys.stderr)
        return 1
    if not run.failed:
        print(f"release tag: the most recent E2E Nightly on main passed ({run.url}).")
        return 0
    try:
        tests = e2e_nightly.run_failures(run)
    except (OSError, subprocess.CalledProcessError):
        tests = []
    named = ", ".join(tests) if tests else "no test named in its log"
    print(f"FAIL release tag: {tag}: the most recent E2E Nightly on main {run.conclusion} ({run.url}, "
          f"{run.created}): {named}. {after_red_run(tag, run)} {override}.", file=sys.stderr)
    return 1


def after_red_run(tag: str, run: "e2e_nightly.Run") -> str:
    """What to do about a red run, given where it ran relative to the tag (#2310).

    A fix merged after the red run leaves it the latest verdict until another
    run finishes, so the refusal says the run is older than the tag's commit and
    whether a run on a newer commit is already queued or running.
    """
    if not run.head_sha or not older_than(run.head_sha, commit_of(tag)):
        return "Fix it and dispatch the nightly again,"
    try:
        pending = [r for r in e2e_nightly.pending_runs() if r.head_sha != run.head_sha]
    except (OSError, subprocess.CalledProcessError):
        pending = []
    older = f"It ran on {run.head_sha[:12]}, older than {tag}'s commit {commit_of(tag)[:12]}"
    if pending:
        r = pending[0]
        state = "running" if r.status == "in_progress" else r.status
        return f"{older}; a nightly on {r.head_sha[:12]} is {state} ({r.url}): tag again when it passes,"
    return (f"{older}, and no nightly on a newer commit is queued or running: dispatch one "
            f"(`gh workflow run {e2e_nightly.WORKFLOW} --ref main`) and tag again when it passes,")


def older_than(sha: str, commit: str) -> bool:
    """Whether sha is a proper ancestor of commit; False when sha is not in this clone."""
    if sha == commit:
        return False
    out = subprocess.run(["git", "merge-base", "--is-ancestor", sha, commit], capture_output=True, check=False)
    return out.returncode == 0


def check(tag: str) -> int:
    if (code := check_candidates(tag)) != 0:
        return code
    if (code := check_security(tag)) != 0:
        return code
    if parse(tag)[3] is not None:  # type: ignore[index]
        return 0
    return check_nightly(tag)


def check_security(tag: str) -> int:
    """Refuse any tag while an open issue carries the security label."""
    try:
        out = e2e_nightly.gh("issue", "list", "--label", SECURITY_LABEL, "--state", "open",
                             "--json", "number,title,url", "--limit", "100")
        issues = json.loads(out or "[]")
    except (OSError, subprocess.CalledProcessError, json.JSONDecodeError) as err:
        detail = getattr(err, "stderr", "") or str(err)
        print(f"FAIL release tag: {tag}: the open `{SECURITY_LABEL}` issues could not be read ({str(detail).strip()}); "
              f"fix gh access and tag again.", file=sys.stderr)
        return 1
    if not issues:
        print(f"release tag: no open issue carries the `{SECURITY_LABEL}` label.")
        return 0
    named = "; ".join(f"#{i.get('number')} {i.get('title', '')} ({i.get('url', '')})" for i in issues)
    print(f"FAIL release tag: {tag}: {len(issues)} open issue(s) carry the `{SECURITY_LABEL}` label: {named}. "
          f"A tag waits until each is fixed and closed.", file=sys.stderr)
    return 1


def check_candidates(tag: str) -> int:
    parsed = parse(tag)
    if parsed is None:
        print(f"FAIL release tag: {tag!r} is neither vX.Y.Z nor vX.Y.Z-rcN.", file=sys.stderr)
        return 1
    if parsed[3] is not None:
        if parsed[3] < 1:
            print(f"FAIL release tag: {tag}: candidates are numbered from rc1.", file=sys.stderr)
            return 1
        print(f"release tag: {tag} is a release candidate.")
        return 0
    rcs = candidates(tag)
    if not rcs:
        print(f"release tag: {tag} has no candidate; it is released from its own commit.")
        return 0
    latest = rcs[-1]
    if commit_of(latest) != commit_of(tag):
        print(f"FAIL release tag: {tag} is on {commit_of(tag)[:12]}, but its latest candidate {latest} is on "
              f"{commit_of(latest)[:12]}. A final release is the commit its last candidate was built from; "
              f"tag another candidate for the new commit.", file=sys.stderr)
        return 1
    print(f"release tag: {tag} is on the commit {latest} was built from.")
    return 0


def previous(tag: str) -> int:
    parsed = parse(tag)
    if parsed is None:
        print(f"FAIL release tag: {tag!r} is neither vX.Y.Z nor vX.Y.Z-rcN.", file=sys.stderr)
        return 1
    version = parsed[:3]
    finals = [t for t in tags() if parse(t)[3] is None and parse(t)[:3] < version]  # type: ignore[index]
    if not finals:
        return 0
    print(max(finals, key=lambda t: parse(t)[:3]))  # type: ignore[index]
    return 0


def has_image(tag: str) -> bool:
    """Whether the release's image is in the registry. Any answer but yes and no ends the run."""
    out = subprocess.run(["docker", "manifest", "inspect", f"{IMAGE}:{tag}"], capture_output=True, text=True)
    if out.returncode == 0:
        return True
    said = out.stderr.strip()
    if any(no in said for no in ("manifest unknown", "no such manifest", ": not found")):
        return False
    sys.exit(f"FAIL release tag: the registry did not say whether {IMAGE}:{tag} exists: {said}")


def last(published: bool = False) -> int:
    # A tree with changes on top of a release comes after it.
    itself = "" if git("status", "--porcelain", "--untracked-files=no") else git("rev-parse", "HEAD")
    reachable = [t for t in git("tag", "--list", "v*", "--merged", "HEAD").split() if parse(t)]
    finals = [t for t in reachable if parse(t)[3] is None and commit_of(t) != itself]  # type: ignore[index]
    if not finals:
        print("FAIL release tag: no final release is reachable from this commit. Fetch the tags: "
              "git fetch --tags --unshallow", file=sys.stderr)
        return 1
    for tag in sorted(finals, key=lambda t: parse(t)[:3], reverse=True):  # type: ignore[index]
        if not published or has_image(tag):
            print(tag)
            return 0
        print(f"release tag: {tag} has no image, so the release before it is taken.", file=sys.stderr)
    print("FAIL release tag: no final release this commit comes after has an image.", file=sys.stderr)
    return 1


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="command", required=True)
    for name in ("check", "previous"):
        p = sub.add_parser(name)
        p.add_argument("tag")
    sub.add_parser("last").add_argument("--published", action="store_true")
    args = parser.parse_args()
    if args.command == "last":
        return last(args.published)
    return check(args.tag) if args.command == "check" else previous(args.tag)


if __name__ == "__main__":
    sys.exit(main())
