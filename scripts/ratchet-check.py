#!/usr/bin/env python3
"""Fail when a structure table that may only shrink grew since the merge base (#3202, #3203).

Tables under test/structure/testdata record what the tree carries today:

  import_ceilings.tsv     ordinary packages importing more than 15 others
  area_exceptions.tsv     imports that go against the order of the product areas
  suppression_counts.tsv  lint suppressions in production code, by linter

and ui/eslint-suppressions.json what the portal's lint found when a rule was
added and still finds, by rule (#3267): controls drawn by hand among them, and
ui/e2e/screenshots/page-exceptions.json what the phone-width pass still allows a
page that is not rebuilt yet (#3268).

The tests in test/structure hold each table equal to the tree. That alone only
records growth: a change that adds an import and edits the table passes, as
one that regenerates allowed_internal_imports.txt does. This compares each
table with the merge base's, so an entry that was added or a count that rose
fails however the file was written. The question is about the whole pull
request, so DELTA_BASE is not read. A table the merge base does not have yet is
its first version and passes.
"""

from __future__ import annotations

import json
import os
import subprocess
import sys
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parent.parent
TABLES = "test/structure/testdata/"
CEILINGS = TABLES + "import_ceilings.tsv"
EXCEPTIONS = TABLES + "area_exceptions.tsv"
SUPPRESSIONS = TABLES + "suppression_counts.tsv"
UI_SUPPRESSIONS = "ui/eslint-suppressions.json"
ONE_OFF = "local/no-one-off-control"
PAGE_EXCEPTIONS = "ui/e2e/screenshots/page-exceptions.json"
IMPORTS = TABLES + "allowed_internal_imports.txt"


def git(*args: str, check: bool = True) -> subprocess.CompletedProcess[str]:
    return subprocess.run(["git", *args], cwd=REPO_ROOT, check=check, capture_output=True, text=True)


def merge_base(branch: str) -> str:
    for ref in (f"origin/{branch}", branch):
        if git("rev-parse", "--verify", "--quiet", f"{ref}^{{commit}}", check=False).returncode == 0:
            return git("merge-base", "HEAD", ref).stdout.strip()
    raise SystemExit(
        f"FAIL ratchet-check: cannot resolve base branch '{branch}' "
        f"(tried origin/{branch} and {branch}); fetch it or set BASE_BRANCH."
    )


def base_text(base: str, rel: str) -> str | None:
    """The file at the merge base, or None when it has none."""
    if not git("ls-tree", "--name-only", base, "--", rel).stdout.strip():
        return None
    return git("show", f"{base}:{rel}").stdout


def work_text(rel: str) -> str:
    path = REPO_ROOT / rel
    return path.read_text() if path.is_file() else ""


def rows(text: str) -> list[list[str]]:
    """A table's rows. A comment is a # and a space, or a # alone: #nosec names a row."""
    return [line.split("\t") for line in text.splitlines() if line.strip() and line != "#" and not line.startswith("# ")]


def counts(text: str) -> dict[str, int]:
    """A table's counts. A row the structure tests refuse as malformed is left to them."""
    return {r[0]: int(r[1]) for r in rows(text) if len(r) == 2 and r[1].isdigit()}


def added_imports(base: str, package: str) -> str:
    """The imports the branch gives package, read from the two versions of the import graph."""
    prefix = package + " -> "
    before = set((base_text(base, IMPORTS) or "").splitlines())
    new = [e.removeprefix(prefix) for e in work_text(IMPORTS).splitlines() if e.startswith(prefix) and e not in before]
    return f" The branch adds: {', '.join(new)}." if new else ""


def ceilings_grew(base: str, old: str, new: str) -> list[str]:
    before = counts(old)
    found = []
    for package, n in counts(new).items():
        if n <= before.get(package, 0):
            continue
        was = f"rose from {before[package]}" if package in before else "was not listed, so its ceiling is 15"
        found.append(
            f"{package}: {n} imports; it {was}.{added_imports(base, package)} "
            "Move the code that needs the import to another package, or invert the dependency behind an interface."
        )
    return found


def exceptions_grew(_base: str, old: str, new: str) -> list[str]:
    before = {tuple(r[:2]) for r in rows(old)}
    return [
        f"{' -> '.join(r[:2])} was added. Define an interface in the importing package's area and implement it in "
        "the other, or move the shared type down."
        for r in rows(new)
        if tuple(r[:2]) not in before
    ]


def suppressions_grew(_base: str, old: str, new: str) -> list[str]:
    before = counts(old)
    return [
        f"{linter}: {n} suppressions, {before.get(linter, 0)} at the merge base. Fix what the linter reports, or "
        "remove another suppression of it."
        for linter, n in counts(new).items()
        if n > before.get(linter, 0)
    ]


def by_rule(text: str) -> dict[str, dict[str, int]]:
    """The portal's suppressed lint findings: rule, then file, then how many."""
    found: dict[str, dict[str, int]] = {}
    for file, rules in json.loads(text or "{}").items():
        for rule, entry in rules.items():
            found.setdefault(rule, {})[file] = entry["count"]
    return found


def ui_suppressions_grew(_base: str, old: str, new: str) -> list[str]:
    """Compared by rule, so a file that moved keeps its findings. A rule the
    merge base does not list was added by the branch, with what it found."""
    before, found = by_rule(old), []
    for rule, files in by_rule(new).items():
        was, now = sum(before.get(rule, {}).values()), sum(files.values())
        if rule not in before or now <= was:
            continue
        more = ", ".join(f for f, n in files.items() if n > before[rule].get(f, 0))
        found.append(f"{rule}: {now} findings, {was} at the merge base ({more}). Fix what the lint reports; its message names the part to use.")
    return found


def page_exceptions_grew(_base: str, old: str, new: str) -> list[str]:
    before = json.loads(old or "{}")
    return [
        f"{page}: {', '.join(more)}. Fix the page; what the phone-width pass found names the element."
        for page, looks in json.loads(new or "{}").items()
        if (more := [look for look in looks if look not in before.get(page, [])])
    ]


CHECKS = ((CEILINGS, ceilings_grew), (EXCEPTIONS, exceptions_grew), (SUPPRESSIONS, suppressions_grew), (UI_SUPPRESSIONS, ui_suppressions_grew), (PAGE_EXCEPTIONS, page_exceptions_grew))


def main() -> int:
    base = merge_base(os.environ.get("BASE_BRANCH", "main"))
    failed = False
    for rel, grew in CHECKS:
        old = base_text(base, rel)
        if old is None:
            continue
        found = grew(base, old, work_text(rel)) if (REPO_ROOT / rel).is_file() else ["the file is gone"]
        if found:
            failed = True
            print(f"FAIL ratchet-check: {rel} only shrinks, and it grew since {base[:12]}:")
            for line in found:
                print(f"  {line}")
    if not failed:
        print("OK ratchet-check: no import ceiling, area exception or suppression count rose")
    left = sum(by_rule(work_text(UI_SUPPRESSIONS)).get(ONE_OFF, {}).values())
    print(f"  {left} controls and formats made in place are left in the portal")
    pages = json.loads(work_text(PAGE_EXCEPTIONS) or "{}")
    print(f"  {len(pages)} pages are still allowed {sum(map(len, pages.values()))} things a page of the new look has not")
    return int(failed)


if __name__ == "__main__":
    sys.exit(main())
