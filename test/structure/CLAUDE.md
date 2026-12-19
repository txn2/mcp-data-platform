# test/structure/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

## The Noop Loophole (AI Verification Requirements, item 5)

**The Noop Loophole**: A noop implementation satisfies compile checks, passes tests (returns nil), gets imported (not dead), and wires into the platform — yet does nothing. This is the most insidious form of vaporware because every automated gate reports green. `TestNoopOnlyInterfaces` closes this loophole by requiring that any interface with a noop also has a real implementation that performs actual work.

## Tables that only shrink (#3202, #3203)

`testdata/area_exceptions.tsv`, `import_ceilings.tsv` and `suppression_counts.tsv` record what the tree already carried when their gates were added. The tests here hold each equal to the tree; `scripts/ratchet-check.py` (`make ratchet-check`) holds each to no more than the merge base's. Both halves are needed: equality alone records growth, as regenerating `allowed_internal_imports.txt` does. So a failure here is never fixed by raising a number or adding a row.

`testdata/area_map.tsv` is different: it grows with every new package. Place a package by what it holds, not by its directory, and prefer an area to `shared`, whose imports of the areas are not checked. `composition` removes the import ceiling and the order, so it is for wiring only.
