#!/usr/bin/env python3
"""e2e-copy-check.py -- fail when a diff removes UI copy a Playwright spec
still asserts (#1977).

On the #1970 branch the first `make verify` failed in frontend-e2e on two
specs: one selected the kind option "Automations", the other expected
/only person who sees it/. The diff had changed both strings under ui/src and
updated the vitest tests that asserted them. Nothing before verify reads
ui/e2e, so a literal a diff removes from ui/src surfaced 15+ minutes into
verify and cost a second run.

The check reads the diff against the merge base with main. For every changed
ui/src/**/*.ts(x) file that is not a test, it collects the string literals and
JSX text of the base version and of the working version (the MSW mock data
under ui/src/mocks included: the interactive suite runs against it, so a spec
asserts the names it holds); a text is removed
when the working file holds it fewer times than the base did, so a string
moved within a file or reformatted is not. A text that turns up in another
changed ui/src file (moved between files) is not removed either.

It then reads the string and regex literals of every Playwright spec under
ui/e2e, the ones an acceptance criterion runs against a platform included
(those run in the E2E Nightly alone, #3257), and fails on each spec literal that matches a removed text: a regex that finds it, a string
equal to it, or a string of at least MIN_FRAGMENT characters inside it
(Playwright matches a name or text by substring). Each finding names the spec
line and the ui/src file the text left.

What is no copy is left out (#3584): the generated API types, a name code reads
(an address, an attribute, a route id: it starts in lower case and the spec does
not look it up on the page), what a spec types, answers or titles itself, and
mock data for a spec that runs against a platform or that reads only a part of
the sentence. A text is on show also where an app's page (apps/) or the
portal's own index.html holds it. A literal that still reads a phrase on show is
listed for a look, not failed.

A base branch that cannot be resolved fails.
"""

from __future__ import annotations

import functools
import os
import re
import subprocess
import sys
from collections import Counter
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parent.parent
UI_SRC = "ui/src/"
SPEC_DIRS = ("ui/e2e/",)
MIN_FRAGMENT = 8
MOCKS = "ui/src/mocks/"
GALLERY = "ui/src/gallery/"
# What each suite never has on its pages: the gallery is a page of its own, and
# the suites that are not listed run against a platform, without the mock data.
NOT_SHOWN_IN = {
    "ui/e2e/gallery/": (),
    "ui/e2e/interactive/": (GALLERY,),
    "ui/e2e/screenshots/": (GALLERY,),
    "": (GALLERY, MOCKS),
}
# Pages the specs open that no ui/src file draws, and the service that names a
# project's first page.
OTHER_PAGES = ("ui/index.html", "ui/boot-recovery.js", "apps/*.html", "internal/endpoint/epformpage/*.js", "internal/project/service.go")

# A quoted string with no interpolation: '...', "..." or `...` without ${.
STRING = re.compile(r"""'((?:\\.|[^'\\\n])*)'|"((?:\\.|[^"\\\n])*)"|`((?:\\.|[^`\\$\n])*)`""")
# A template literal that interpolates.
TEMPLATE = re.compile(r"`((?:\\.|[^`\\])*\$\{(?:\\.|[^`\\])*)`")
# A comment: a /* */ block, or // at a line start or after whitespace (not the
# // inside a URL string).
COMMENT = re.compile(r"/\*.*?\*/|(?:^|(?<=\s))//[^\n]*", re.DOTALL)
# JSX text between a tag's closing '>' and the next '<' or '{'. The '>' of an
# arrow, a comparison or a generic is not a tag's: it follows '=', '-' or a
# space. Text holding a statement character is code the pattern walked into.
JSX_TEXT = re.compile(r"(?:(?<=[\w\"'}/])|(?<=<))>([^<>{}=;]+)[<{]")
# A regex literal where an expression starts: after ( , = : [ ! & | ? or return.
REGEX = re.compile(r"(?:(?<=[(,=:\[!&|?])|(?<=return))\s*/((?:\\.|\[(?:\\.|[^\]\\])*\]|[^/\\\n\[])+)/([dgimsuy]*)")
# Text between two tags with values in it: `<p>{what} could not be loaded</p>`.
JSX_TEMPLATE = re.compile(r"(?<=[\w\"'}/])>([^<>{}=;]*(?:\{[^{}<>]*\}[^<>{}=;]*)+)<")
# The literals of a spec, read left to right so that a quote inside one kind
# never opens another.
SPEC_TOKEN = re.compile(
    rf"(?P<comment>{COMMENT.pattern})|(?P<regex>{REGEX.pattern})|(?P<string>{STRING.pattern})|(?P<template>{TEMPLATE.pattern})",
    re.DOTALL,
)
# What precedes a literal the spec looks up on the page.
READS_PAGE = re.compile(
    r"(?:getBy(?:Text|Label|Placeholder|Title|AltText)\(|getByRole\([^()]*\bname:|\bhas(?:Not)?Text:"
    r"|to(?:Have|Contain)Text\((?:\[[^\]]*)?|toHaveAccessible(?:Name|Description)\()\s*$"
)
# What precedes a literal that is code's, or the spec's own words.
READS_CODE = re.compile(
    r"\b(?:getByRole|getByTestId|locator|goto|toHaveURL|waitForURL|toHaveAttribute|getAttribute|toHaveCSS|toHaveClass"
    r"|toHaveValue|press|describe|test|step|(?:un)?route|waitForRe(?:quest|sponse))\(\s*$"
)
# A spec that asserts words are absent is right when they are gone.
SAYS_ABSENT = re.compile(r"\.not\.to\w+\(\s*$")
# The calls whose arguments the spec gives to the page.
GIVES = re.compile(r"\.(?:fill|type|pressSequentially|fulfill)\(")
LETTER = re.compile(r"[A-Za-z]")
# A regex that asserts copy spells some of it: four letters in a row. /\s+/ or
# /[\d.]+/ in a helper matches any text and asserts none.
WORDY = re.compile(r"(?<!\\)[A-Za-z]{4}")


def git(*args: str, check: bool = True) -> subprocess.CompletedProcess[str]:
    return subprocess.run(["git", *args], cwd=REPO_ROOT, check=check, capture_output=True, text=True)


def merge_base(base_branch: str) -> str:
    for ref in (f"origin/{base_branch}", base_branch):
        if git("rev-parse", "--verify", "--quiet", f"{ref}^{{commit}}", check=False).returncode == 0:
            return git("merge-base", "HEAD", ref).stdout.strip()
    raise SystemExit(
        f"FAIL e2e-copy-check: cannot resolve base branch '{base_branch}' "
        f"(tried origin/{base_branch} and {base_branch}); fetch it or set BASE_BRANCH."
    )


def changed_files(base: str) -> list[str]:
    """Committed, staged, unstaged, untracked and deleted paths."""
    names = set(git("diff", "--name-only", base).stdout.splitlines())
    names.update(git("ls-files", "--others", "--exclude-standard").stdout.splitlines())
    return sorted(n for n in names if n)


def files_of(*paths: str) -> set[str]:
    """The files under paths, the ones not added yet included."""
    tracked = git("ls-files", *paths).stdout.splitlines()
    return {*tracked, *git("ls-files", "--others", "--exclude-standard", *paths).stdout.splitlines()}


def is_ui_source(rel: str) -> bool:
    return (
        rel.startswith(UI_SRC)
        and rel.endswith((".ts", ".tsx"))
        and not re.search(r"\.(test|spec)\.tsx?$", rel)
        and "/test/" not in rel
        and "/api/generated/" not in rel
    )


def base_texts(base: str, rels: list[str]) -> dict[str, str]:
    """The base version of each file, read by one git process: a redesign
    changes thousands of files."""
    asked = "".join(f"{base}:{rel}\n" for rel in rels).encode()
    out = subprocess.run(
        ["git", "cat-file", "--batch"], cwd=REPO_ROOT, check=True, capture_output=True, input=asked
    ).stdout
    texts, at = {}, 0
    for rel in rels:
        end = out.index(b"\n", at)
        head, at = out[at:end].split(), end + 1
        texts[rel] = ""
        if len(head) == 3 and head[1] == b"blob":
            size = int(head[2])
            texts[rel] = out[at : at + size].decode("utf-8", errors="replace")
            at += size + 1
    return texts


def work_text(rel: str) -> str:
    path = REPO_ROOT / rel
    return path.read_text(encoding="utf-8") if path.is_file() else ""


def unescape(s: str) -> str:
    return re.sub(r"\\(.)", r"\1", s)


def copy_texts(src: str) -> Counter[str]:
    """The string literals and JSX text in src that could be shown to a person."""
    found: Counter[str] = Counter()
    src = COMMENT.sub("", src)
    for m in STRING.finditer(src):
        text = unescape(next(g for g in m.groups() if g is not None)).strip()
        if len(text) >= 2 and LETTER.search(text):
            found[text] += 1
    for m in JSX_TEXT.finditer(src):
        text = " ".join(m.group(1).split())
        if len(text) >= 2 and LETTER.search(text):
            found[text] += 1
    return found


# The fixed parts of an interpolated text, in order.
Template = tuple[str, ...]


def templates(src: str) -> list[Template]:
    """The fixed parts of each interpolated template literal and JSX text in
    src: `Delete ${noun}` renders "Delete script" and "Delete library"."""
    out = []
    src = COMMENT.sub("", src)
    pieces = [re.split(r"\$\{[^}]*\}", m.group(1)) for m in TEMPLATE.finditer(src)]
    pieces += [re.split(r"\{[^{}]*\}", " ".join(m.group(1).split())) for m in JSX_TEMPLATE.finditer(src)]
    for raw in pieces:
        parts = tuple(unescape(p) for p in raw)
        if any(LETTER.search(p) for p in parts):
            out.append(parts)
    return out


class Templates:
    """The templates by the character a text they render starts or ends with,
    so that a text is held against the few that can render it."""

    def __init__(self, templates_: list[Template]):
        self.by_edge: dict[tuple[str, str], list[Template]] = {}
        for parts in set(templates_):
            edge = ("first", parts[0][0]) if parts[0] else ("last", parts[-1][-1:])
            self.by_edge.setdefault(edge, []).append(parts)

    def render(self, text: str) -> bool:
        """Whether a template whose fixed part is at least half of text renders
        it; `${a} ${b}` renders everything and so nothing."""
        for edge in (("first", text[0]), ("last", text[-1]), ("last", "")):
            for parts in self.by_edge.get(edge, ()):
                fixed = sum(map(len, parts))
                if (
                    fixed <= len(text) <= fixed * 2
                    and all(p in text for p in parts)
                    and re.fullmatch(".*".join(map(re.escape, parts)), text, re.DOTALL)
                ):
                    return True
        return False


class Sources:
    """The ui/src sources and the texts they held at base and hold now."""

    def __init__(self, base: str, files: list[str]):
        now = {rel: work_text(rel) for rel in files_of(UI_SRC) | set(files) if is_ui_source(rel)}
        self.texts = {rel: copy_texts(src) for rel, src in now.items()}
        self.templates = {rel: templates(src) for rel, src in now.items()}
        for rel in files_of(*OTHER_PAGES):
            self.texts[rel], self.templates[rel] = copy_texts(work_text(rel)), []
        changed = [rel for rel in files if is_ui_source(rel)]
        self.lost = [(rel, text) for rel, src in base_texts(base, changed).items() for text in self.lost_by(rel, src)]

    def lost_by(self, rel: str, before: str) -> list[str]:
        """The texts a file holds fewer times than it did."""
        after, still = self.texts[rel], Templates(self.templates[rel])
        return [
            text
            for text, n in copy_texts(before).items()
            if after[text] < n and (after[text] or not still.render(text))
        ]

    def shown_without(self, hidden: tuple[str, ...]) -> tuple[Counter[str], Templates]:
        texts: Counter[str] = Counter()
        found: list[Template] = []
        for rel, held in self.texts.items():
            if not rel.startswith(hidden):
                texts.update(held)
                found.extend(self.templates[rel])
        return texts, Templates(found)


def removed_texts(sources: Sources, hidden: tuple[str, ...]) -> tuple[dict[str, str], dict[str, str], Counter[str]]:
    """The texts changed ui/src files hold fewer times, each mapped to its file,
    for a suite that never shows the files under hidden.

    The first map holds a text nothing the suite shows holds any longer; a spec
    that asserts it cannot pass. The second holds a text one file holds fewer
    times but that is still shown somewhere: the "Automations" filter option of
    #1970 went while the section heading of that name stayed, and a spec
    asserting it may be reading either, so it is listed for a look rather than
    failed. The third is what the suite shows now.
    """
    gone: dict[str, str] = {}
    left: dict[str, str] = {}
    shown, every_template = sources.shown_without(hidden)
    for rel, text in sources.lost:
        if rel.startswith(hidden):
            continue
        to = left if shown[text] or every_template.render(text) else gone
        # A text both a page and a mock lost is the page's.
        if text not in to or to[text].startswith(MOCKS):
            to[text] = rel
    return gone, left, shown


def spec_files(suite: str) -> list[str]:
    """The files of one suite of NOT_SHOWN_IN; "" is every other one."""
    named = tuple(name for name in NOT_SHOWN_IN if name)
    return sorted(
        f
        for f in files_of(*SPEC_DIRS)
        if f.endswith(".ts")
        and not Path(f).name.startswith("NOTES_")
        and (f.startswith(suite) if suite else not f.startswith(named))
    )


def given(before: str) -> bool:
    """Whether a literal after this text is inside a call that gives the page
    its content: `.fill("Body")`, `route.fulfill({ json: { title: "Body" } })`."""
    for m in GIVES.finditer(before):
        depth = 1
        for char in before[m.end():]:
            depth += {"(": 1, ")": -1}.get(char, 0)
            if depth == 0:
                break
        else:
            return True
    return False


def spec_literals(src: str):
    """Yield (line, kind, literal, looked up) for each string and regex literal
    of a spec that can read copy; looked up says that the spec finds it on the
    page itself, and does not hand it to something else."""
    found, own = [], []
    for m in SPEC_TOKEN.finditer(src):
        if m["comment"] is not None or m["template"] is not None:
            continue
        start = m.end() - len(m.group().lstrip())
        line = src.rfind("\n", 0, start) + 1
        if src.startswith("import ", line):
            continue
        before = src[max(0, start - 400):start]
        if SAYS_ABSENT.search(before):
            continue
        looked_up = READS_PAGE.search(before) is not None
        if m["string"] is not None:
            text = unescape(m.group()[1:-1])
            if given(before):
                own.append(text)
            elif len(text) >= 2 and LETTER.search(text) and (looked_up or may_be_copy(text, before)):
                found.append((src.count("\n", 0, start) + 1, "string", text, looked_up))
        elif not READS_CODE.search(before) and not src.startswith(".test(", m.end()):
            body, flags = m.group().lstrip()[1:].rsplit("/", 1)
            found.append((src.count("\n", 0, start) + 1, "regex", (body, flags), looked_up))
    for each in found:
        if each[1] == "regex" or not any(each[2] in text for text in own):
            yield each


def may_be_copy(text: str, before: str) -> bool:
    """Whether a string the spec does not look up itself can be words of a page.
    Copy starts with a capital; one that does not is an identifier or the
    middle of a sentence."""
    return text[0].isupper() and not READS_CODE.search(before)


def compiled(literal: tuple[str, str], flags: int = 0) -> re.Pattern[str] | None:
    pattern, given_flags = literal
    try:
        return re.compile(pattern, flags | (re.IGNORECASE if "i" in given_flags else 0))
    except re.error:
        return None


class Texts:
    """Texts to look a spec literal up in. One search over all of them comes
    first, since most literals are in none."""

    def __init__(self, texts):
        self.whole = set(texts)
        self.each = [" ".join(t.split()) for t in self.whole]
        self.blob = "\n".join(self.each)

    def regex(self, literal: tuple[str, str]):
        """Yield (match, text) for each text a regex finds."""
        rx, lines = compiled(literal), compiled(literal, re.MULTILINE)
        if rx is not None and lines is not None and lines.search(self.blob):
            for text in self.each:
                if m := rx.search(text):
                    yield m, text


def matching(kind: str, literal, texts: Texts):
    """Yield the texts a spec literal reads, the whole ones first."""
    if kind == "regex":
        # A regex that asserts no word asserts no copy.
        if WORDY.search(literal[0]):
            yield from (text for _, text in texts.regex(literal))
        return
    if literal in texts.whole:
        yield literal
    if " " in literal and len(literal) >= MIN_FRAGMENT and literal in texts.blob:
        yield from (text for text in texts.each if literal in text and text != literal)


def still_reads(kind: str, literal, shown: Texts) -> bool:
    """Whether a spec literal reads a text on show: a string equal to one or, as
    a phrase, a part of one; a regex that matches one whole or from its start,
    or finds MIN_FRAGMENT characters in one. A short pattern that happens to
    occur inside some sentence does not excuse a spec whose copy was removed."""
    if kind == "string":
        return next(matching(kind, literal, shown), None) is not None
    from_start = literal[0].startswith("^")
    return any(
        from_start or m.end() - m.start() >= MIN_FRAGMENT or m.group() == text for m, text in shown.regex(literal)
    )


def findings(suite: str, removed: dict[str, str], shown_now: Counter[str] | None = None) -> tuple[list[str], list[str]]:
    """The lines of a suite that match a removed text. With shown_now, a spec
    literal that still reads a text on show is returned second, for a look:
    /Open/ matched a removed tooltip that began "Open the print dialog" while a
    button labelled Open was still on the page the spec reads (#1983). So is one
    that reads a part a rewritten sentence still has (#3554)."""
    out: list[str] = []
    still: list[str] = []
    gone = Texts(removed)
    files = {" ".join(text.split()): rel for text, rel in removed.items()}
    shown = None if shown_now is None else Texts(shown_now)

    @functools.cache
    def look(kind: str, literal, looked_up: bool) -> tuple[str, bool] | None:
        for text in matching(kind, literal, gone):
            rel = files[" ".join(text.split())]
            # Of the mock data a spec reads the names it looks up on the page.
            if rel.startswith(MOCKS) and not (looked_up and (kind == "regex" or literal == text)):
                continue
            return f'matches "{text}", which {rel} no longer has', shown is not None and still_reads(kind, literal, shown)
        return None

    for spec in spec_files(suite):
        for lineno, *literal in spec_literals(work_text(spec)):
            if (seen := look(*literal)) is not None:
                name = f"/{literal[1][0]}/{literal[1][1]}" if literal[0] == "regex" else f'"{literal[1]}"'
                (still if seen[1] else out).append(f"  {spec}:{lineno}: {name} {seen[0]}")
    return out, still


def main() -> int:
    base = merge_base(os.environ.get("BASE_BRANCH", "main"))
    sources = Sources(base, changed_files(base))
    if not sources.lost:
        print("e2e-copy-check: no UI copy removed from ui/src against main")
        return 0
    failed: list[str] = []
    moved: list[str] = []
    everywhere: set[str] = set()
    for suite, hidden in NOT_SHOWN_IN.items():
        gone, left, shown = removed_texts(sources, hidden)
        everywhere.update(gone)
        gone_lines, still_lines = findings(suite, gone, shown)
        failed += gone_lines
        moved += findings(suite, left)[0] + still_lines
    if moved:
        print("e2e-copy-check: these specs assert copy that left a changed file but is still shown elsewhere;")
        print("check each still reads the place it means:")
        print("\n".join(moved))
    if not failed:
        print(f"e2e-copy-check: {len(everywhere)} UI text(s) no longer in ui/src; no e2e spec asserts one")
        return 0
    print("FAIL e2e-copy-check: an e2e spec asserts UI copy this diff removed from ui/src.", file=sys.stderr)
    print("The spec would fail on each of these; update it to the new copy:", file=sys.stderr)
    print("\n".join(failed), file=sys.stderr)
    return 1


if __name__ == "__main__":
    sys.exit(main())
