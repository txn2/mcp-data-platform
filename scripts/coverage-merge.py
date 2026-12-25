#!/usr/bin/env python3
"""Merge the coverage profiles of the unit tests and of the RealDB tests.

    coverage-merge.py <coverage.out> <coverage-realdb.out>

prints one profile: each block once, its count the sum of both, so a statement
is covered when either run reached it. `make test` writes the first and `make
test-realdb` the second; coverage-summary, patch-coverage.sh and CI's threshold
read what this prints.

Without the second profile the first is printed as it is, and one line on
stderr says so. The blocks of a file that was changed after the second profile
was written are left out of it, also with a line: their line numbers are those
of the older file.
"""

import sys
from pathlib import Path


def say(text: str) -> None:
    print(f"coverage: {text}", file=sys.stderr)


def read(path: Path) -> tuple[str, dict[str, tuple[str, int]]]:
    """The mode of a profile, and the statements and count of each block."""
    mode, blocks = "atomic", {}
    for line in path.read_text().splitlines():
        if line.startswith("mode:"):
            mode = line.split()[1]
        elif line:
            where, statements, count = line.rsplit(" ", 2)
            blocks[where] = (statements, blocks.get(where, ("", 0))[1] + int(count))
    return mode, blocks


def module() -> str:
    return next(line.split()[1] for line in Path("go.mod").read_text().splitlines() if line.startswith("module "))


def changed_since(path: Path, files: set[str]) -> set[str]:
    """The files of a profile that were changed after it was written, or are gone."""
    written, prefix = path.stat().st_mtime, module() + "/"
    out = set()
    for name in files:
        source = Path(name.removeprefix(prefix))
        if not source.exists() or source.stat().st_mtime > written:
            out.add(name)
    return out


def main(unit: Path, realdb: Path) -> int:
    mode, blocks = read(unit)
    if not realdb.is_file():
        say(f"no {realdb}: only the unit tests count; make test-realdb writes it")
    else:
        _, more = read(realdb)
        stale = changed_since(realdb, {where.split(":")[0] for where in more})
        if stale:
            say(f"{len(stale)} file(s) changed after {realdb} was written, so it does not count for them; "
                f"make test-realdb writes it again: {', '.join(sorted(stale)[:5])}")
        for where, (statements, count) in more.items():
            if where.split(":")[0] not in stale:
                blocks[where] = (statements, blocks.get(where, ("", 0))[1] + count)
    print(f"mode: {mode}")
    for where in sorted(blocks):
        print(where, *blocks[where])
    return 0


if __name__ == "__main__":
    if len(sys.argv) != 3:
        sys.exit(__doc__)
    sys.exit(main(Path(sys.argv[1]), Path(sys.argv[2])))
