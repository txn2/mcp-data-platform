# pkg/database/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`pkg/database/`**: Database utilities (migrate/ = golang-migrate runner + 300 embedded SQL migrations)

**A migration leaves the schema usable by the previous release (#2715).** A rolling upgrade runs both releases on one database. Add tables and columns, nullable or with a default; drop, rename or tighten one only in a release after the one that stopped using it. `make upgrade-test` runs the last final release beside this tree's build while the migrations apply, and covers only the calls it makes: read a contracting migration against the last tag's SQL (`git grep <name> $(python3 scripts/release-tag.py last) -- '*.go'`). The policy operators read is in `docs/library/stability.md`.
