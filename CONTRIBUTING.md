# Contributing to mcp-data-platform

Thank you for your interest in contributing to mcp-data-platform! This document provides guidelines and instructions for contributing.

## Code of Conduct

By participating in this project, you agree to maintain a respectful and inclusive environment for everyone.

## Getting Started

### Prerequisites

- Go 1.27 or later
- golangci-lint (for linting; pinned version, see below)
- gosec (for security scanning; pinned version, see below)

### Setting Up Development Environment

1. Fork and clone the repository:
   ```bash
   git clone https://github.com/YOUR_USERNAME/mcp-data-platform.git
   cd mcp-data-platform
   ```

2. Install dependencies:
   ```bash
   go mod download
   ```

3. Install development tools:

   `golangci-lint` and `gosec` must match the versions pinned in the
   [`Makefile`](Makefile) (`GOLANGCI_LINT_VERSION` and `GOSEC_VERSION`). The
   `tools-check` gate in `make verify` hard-fails on any mismatch, so installing
   `@latest` will block your build. Install the pinned versions with
   `GOTOOLCHAIN=local`, as CI does: `tools-check` also refuses a tool built with
   a newer Go than the `go-version` CI sets up, because a pin that needs one
   installs here and fails CI's install (#2147).

   ```bash
   # Versions must equal the pins in the Makefile (currently v2.14.0 / v2.29.1-0.20261015133444-707f2271f665).
   GOTOOLCHAIN=local go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.14.0
   GOTOOLCHAIN=local go install github.com/securego/gosec/v2/cmd/gosec@v2.29.1-0.20261015133444-707f2271f665
   GOTOOLCHAIN=local go install golang.org/x/vuln/cmd/govulncheck@v1.9.0
   GOTOOLCHAIN=local go install github.com/google/osv-scanner/v2/cmd/osv-scanner@v2.5.1
   ```

   The portal under `ui/` runs on the Node major in `ui/.nvmrc`, which CI's
   setup-node steps read too; `tools-check` refuses any other major, since two
   Node majors disagree about browser storage in the vitest suite (#1976):

   ```bash
   cd ui && nvm install && nvm use && npm ci
   ```

   Run `make tools-check` to verify your installed versions match the pins; it
   prints the exact install command for anything missing or mismatched. Treat
   the Makefile as the source of truth if the versions above have since moved.

4. Verify your setup:
   ```bash
   go test -race ./...
   golangci-lint run ./...
   gosec ./...
   ```

## Development Workflow

### Making Changes

1. Create a new branch:
   ```bash
   git checkout -b feature/your-feature-name
   ```

2. Make your changes following the [coding standards](#coding-standards).

3. Run tests and linting:
   ```bash
   go test -race ./...
   golangci-lint run ./...
   gosec ./...
   ```

4. Commit your changes:
   ```bash
   git commit -m "feat: add your feature description"
   ```

### Commit Messages

We follow [Conventional Commits](https://www.conventionalcommits.org/):

- `feat:` New features
- `fix:` Bug fixes
- `docs:` Documentation changes
- `test:` Adding or updating tests
- `refactor:` Code refactoring
- `ci:` CI/CD changes
- `chore:` Maintenance tasks

Examples:
```
feat: add support for custom semantic providers
fix: handle nil pointer in middleware chain
docs: update configuration examples
test: add tests for persona filtering
```

### Pull Requests

1. Update documentation if needed.
2. Add tests for new functionality.
3. Ensure all tests pass: `go test -race ./...`
4. Ensure linting passes: `golangci-lint run ./...`
5. Ensure security checks pass: `gosec ./...`
6. Submit your pull request.

#### PR Requirements

- [ ] Tests added/updated
- [ ] Documentation updated
- [ ] Linting passes
- [ ] Security scan passes
- [ ] Commit messages follow conventions
- [ ] Branch is up to date with main

## Coding Standards

### Go Code Style

- Follow [Effective Go](https://go.dev/doc/effective_go)
- Use `gofmt` and `goimports` for formatting
- All exported functions, types, and packages must have documentation
- Use meaningful variable and function names
- Keep functions focused and reasonably sized
- Cyclomatic complexity must not exceed 10

### Error Handling

- Always handle errors explicitly
- Wrap errors with context using `fmt.Errorf("context: %w", err)`
- Return errors rather than logging and continuing
- Log through `log/slog`, and in a function that has a `context.Context` use the `Context` form (`slog.InfoContext(ctx, ...)`) so the record carries the trace of the call that wrote it; `.semgrep/go-slog-context.yml` refuses the context-less form in the request and worker packages (#1894)
- Use error types for distinguishable error conditions

### Testing

- Write table-driven tests where appropriate
- Total coverage must be at least 82% (`COVERAGE_MIN` in the Makefile, the
  Codecov project target and the CI threshold are the same figure; the
  `TestGateFiguresAgree` test fails if they drift apart)
- Coverage of the lines your change touches must be at least 80% (`make
  patch-coverage`, mirroring the Codecov patch check). A line that differs only
  by its `nolint` directive is not counted
- Both figures count a line that the unit tests or the RealDB tests run: `make
  test` writes `coverage.out`, `make test-realdb` writes `coverage-realdb.out`,
  and `make coverage-summary` and `make patch-coverage-check` read the two.
  Without the second file, or for a file changed after it was written, only the
  unit tests count, and the check says so
- Test both success and failure paths
- Use descriptive test names: `TestFunctionName_Scenario_ExpectedResult`
- Before a push run `make pre-push`: the checks CI does not have, lint, and the
  tests of what you changed and of what imports it. Run the older acceptance
  criteria your change can affect while you write it
  ([from a change to a merge](docs/reference/development-rules.md#from-a-change-to-a-merge)).
- `make verify` runs the suite CI runs on your machine. It runs its cheapest
  checks first and prints what each step cost (`scripts/verify-steps.tsv` holds
  the order, #2369). CI runs it all on the push, so it is not required.
- A failing `make verify` reports every failing step before the lanes in one
  run, each with its output, and the next run skips each step whose inputs
  have not changed since it passed (#2548), so a re-run costs the steps that
  failed and the ones your fix touched. `VERIFY_FULL=1 make verify` runs
  everything. `make lint` keeps the same record: on inputs that already passed
  it answers at once, and on inputs that already failed it prints those
  findings without linting again.
- `make portal-surface-check` (part of `make verify`) warns when a change adds
  an MCP tool or a top-level config section and nothing under `ui/src`. Give
  the feature its portal surface, or list it in
  `scripts/portal-surface-exempt.txt` with the reason it has none (#2560).

Example:
```go
func TestPersonaFilter_AllowDeny_WildcardPatterns(t *testing.T) {
    filter := persona.NewFilter(persona.ToolRules{
        Allow: []string{"trino_*"},
        Deny:  []string{"*_delete_*"},
    })

    if !filter.IsAllowed("trino_query") {
        t.Error("expected trino_query to be allowed")
    }
    if filter.IsAllowed("trino_delete_table") {
        t.Error("expected trino_delete_table to be denied")
    }
}
```

### Documentation

- Package-level documentation explaining purpose
- Function documentation for exported functions
- Inline comments for complex logic only
- Keep README.md and CLAUDE.md up to date
- Every yaml-tagged configuration key must be named by a page under `docs/`
  (`TestEveryConfigKeyIsDocumented` fails otherwise). `docs/llms.txt` and
  `docs/llms-full.txt` are generated from the prose pages and do not count as
  documentation for this purpose

#### Working papers under `docs/research/`

`docs/research/` holds engineering working papers: point-in-time analysis
written to support a build decision, not guidance for using the product. They
are published rather than hidden, because keeping an unlisted page out of the
nav does nothing to keep it out of a search engine, which is how an outside
reader actually arrives at one.

The rule for the directory:

- Every page under `docs/research/` opens with a working-paper admonition giving
  the date it reflects and stating that its conclusions may have been superseded.
  `TestResearchPagesCarryWorkingPaperBanner` fails without one.
- Pages stay out of the site nav via the `not_in_nav` entry in `mkdocs.yml`, and
  stay indexed. Do not add a `robots.txt` disallow for a directory whose pages
  are meant to be readable.
- A paper is a record of what was believed at its date. Correct it with a new
  paper or an added note, not by quietly editing the conclusion.
- Material that must not be published at all does not belong in `docs/`.

## Project Structure

An abridged map. Each package's fuller description is in a `CLAUDE.md` in its own directory (`pkg/<name>/CLAUDE.md`, `internal/<name>/CLAUDE.md`), beside the code it describes (#2957).

```
mcp-data-platform/
├── cmd/mcp-data-platform/   # Main application entry point
├── internal/                # Not part of the supported library surface
│   ├── httpserver/          # HTTP composition root: mux/route assembly, and the adapters it mounts
│   ├── platform/            # Facade-internal seams composed only by pkg/platform
│   ├── portal/              # Portal seams built only by pkg/portal
│   ├── admin/               # Admin-API seams built only by pkg/admin
│   └── server/              # Server factory
├── pkg/                     # Public API packages
│   ├── platform/            # Core platform facade
│   ├── auth/                # Authentication (OIDC, API keys)
│   ├── oauth/               # OAuth 2.1 server
│   ├── persona/             # Role-based personas
│   ├── semantic/            # Semantic metadata provider
│   ├── query/               # Query execution provider
│   ├── middleware/          # Request/response middleware
│   ├── registry/            # Toolkit registry
│   ├── toolkit/             # Shared types every toolkit implements
│   ├── toolkits/            # Toolkit adapters (trino, s3, apigateway, search, ...)
│   ├── audit/               # Audit logging
│   ├── database/migrate/    # Migration runner + embedded SQL migrations
│   └── tuning/              # Prompts, hints, rules
├── test/                    # Named test suites
│   ├── structure/           # The structural gates below: budgets, ratchet, policy
│   ├── acceptance/          # Per-ticket criteria through the real MCP surface
│   ├── e2e/                 # End-to-end against the docker stack
│   ├── smoke/               # Startup smoke checks
│   └── load/                # Load harness (its own module)
└── configs/                 # Example configurations
```

### Where to Make Changes

- **New semantic providers**: Add to `pkg/semantic/`
- **New query providers**: Add to `pkg/query/`
- **New middleware**: Add to `pkg/middleware/`
- **New toolkits**: Add to `pkg/toolkits/` and register through `pkg/registry/`
- **Authentication methods**: Add to `pkg/auth/`
- **Configuration options**: Modify `pkg/platform/config.go`
- **SQL migrations**: Add to `pkg/database/migrate/migrations/` (embedded, not a
  top-level directory)

### API stability

Only a defined subset of `pkg/` is a supported integration surface (`pkg/platform`,
`pkg/toolkit`, `pkg/registry`, `pkg/semantic`, `pkg/query`, `pkg/middleware`, and the
toolkit adapters' config types). Implementation seams live under `internal/` and are
unimportable from outside the module; `TestPublicSurfacePolicy` (gate 7 below) keeps
new ones from accumulating under `pkg/`. Before moving a package into or out of the
supported surface, read the [API stability policy](docs/library/stability.md) and
update it in the same change.

## Testing

### Running Tests

```bash
# Run all tests with race detection
go test -race ./...

# Run tests with coverage
go test -race -coverprofile=coverage.out ./...

# Generate HTML coverage report
go tool cover -html=coverage.out

# Run specific package tests
go test -race ./pkg/platform/...
```

## Structural maintainability gates

The `gocyclo`, `gocognit`, `nestif`, and `revive` rules all evaluate code
*inside* a single function or file. They keep individual functions simple but
say nothing about how packages relate to each other. Several additional gates
police structure rather than per-function complexity, so the codebase stays
maintainable as features accrete. Each was landed green against the tree at the
time and is meant to be **ratcheted tighter in follow-up PRs**, never relaxed to
make a violation pass.

They live in `test/structure/`, one suite among the named suites under `test/`,
and run as part of `go test ./...`. Each walks the tree from the module root
rather than from its own directory, so no gate depends on where it is invoked
from.

Two gates bound a package's *volume*: the LOC/file size budget (gate 3) and the
exported-surface budget (gate 6, its harder-to-game public-API counterpart).
Five measure the *structure of its relationships*: which direction
dependencies point (gates 1, 4 and 8), how many a package has (gate 9) and
whether a package's own declarations actually cohere (gate 5). Structure is what distinguishes good decomposition from
mechanical shattering. The direction gates (1 and 4) are **exact**: they cannot
be satisfied by moving lines around. The cohesion gate (5) is a graph
**heuristic** — much harder to game than size, but not impossible (see its
section for the known blind spot). Together they raise the cost of the shattering
move far above what the size budget alone does (issue #738).

### 1. Import boundaries (`depguard`)

The Go compiler forbids import cycles but not layering violations. `depguard`
(configured in `.golangci.yml` under `linters.settings.depguard`) declares which
packages may import which. This is the **direction** half of the dependency
contract: it encodes intent — dependencies must point toward the stable,
abstract layers (Dependency Inversion / Stable Dependencies Principle) — which no
volume metric can express. The current rules, derived from the real import graph:

- **`admin-is-a-leaf`** — `pkg/admin` is the top composition layer, wired in only
  by `cmd/`. Nothing lower in the stack (toolkits, providers, middleware,
  `pkg/platform`) may import it. A toolkit that imports `pkg/admin` fails lint.
- **`toolkits-do-not-import-platform`** — toolkits sit below the platform facade
  (`pkg/platform` composes toolkits, never the reverse), so a toolkit importing
  `pkg/platform` is rejected.
- **`entry-point-is-a-sink`** — `cmd/` holds the composition roots (entry
  points); nothing may import them. Shared code belongs in `pkg/`, not in a
  `cmd` main.
- **`base-types-are-a-root`** — `pkg/toolkit` holds the shared toolkit types
  every toolkit implements and must stay a dependency root: it may import nothing
  first-party. When it needs behaviour from a higher layer, accept an interface
  instead of importing the implementation. `internal/wirejson`, the encoder every
  response is written with (#1832), is allowed explicitly: it is a pinned leaf.
- **`providers-do-not-depend-up`** — the provider abstractions (`pkg/semantic`,
  `pkg/query`, `pkg/storage`) are depended upon by the layers above them, so they
  must not import `pkg/platform`, `pkg/middleware`, `pkg/admin`, or a toolkit.
- **`platform-seams-do-not-import-the-facade`** — the `internal/platform` seams
  were extracted so `pkg/platform` stays thin (#894); a seam may not import
  `pkg/platform` or `internal/httpserver` back. For a seam the facade already
  composes, the back edge is an import cycle the compiler rejects on its own;
  this rule covers the seams outside that closure and every seam added later.
  `pkg/platform/fieldcrypt` is allowed explicitly — depguard matches by path
  prefix, and fieldcrypt is a shared leaf that happens to live under the facade's
  directory rather than part of the facade.
- **`leaf-utilities-import-nothing-first-party`** — `pkg/contenttype`,
  `pkg/ratelimit`, `pkg/oidcdiscovery`, `pkg/platform/fieldcrypt` and
  `internal/wirejson` import nothing first-party, which is what makes them safely reusable from any layer.
  The rule pins that property so it cannot erode through one convenience import.
- **`low-level-utilities-do-not-depend-up`** — `pkg/blobserve` and `pkg/textpatch`
  import only `pkg/contenttype`, so they are not leaves, but they must not reach
  up into `pkg/platform`, `pkg/middleware`, `pkg/admin`, toolkits or `internal/`.
  `pkg/textpatch/patchmcp` is excluded: it is the MCP error adapter for
  `pkg/textpatch` and imports `pkg/middleware` by design, which is the pattern to
  follow — the adapter for a utility belongs in its own subpackage, not in the
  utility.

**Criterion for the leaf list.** A package with zero first-party imports is a
leaf and belongs in `leaf-utilities-import-nothing-first-party`. Confirm before
adding an entry:

```bash
grep -E '^pkg/<name>(/[^ ]*)? -> ' test/structure/testdata/allowed_internal_imports.txt
```

Nothing returned means the package is a leaf.

To tighten: add a rule (or a `deny` entry) for the next boundary you want to
lock down, confirm `golangci-lint run --enable-only depguard ./...` is still
green, then commit. To verify the gate bites, temporarily add a denied import
and run the same command. Use a blank import (`import _ "..."`) so the probe
compiles, and pick a target that does not create an import cycle — a cycle makes
the package fail type-checking, and depguard then reports nothing, which looks
identical to a rule that does not fire.

### 2. Cross-file duplication (`dupl`)

`dupl` flags copy-pasted blocks across files (threshold 150 tokens, the
permissive upstream default). This mechanically enforces our shared-abstraction
principle: per-kind forking ("Mirror of X, kept separate") is a code smell. CI
runs `only-new-issues`, so the handful of pre-existing clones are grandfathered
and only **new** duplication fails the gate. Ratchet the threshold down in a
follow-up once existing clones are consolidated. Test files are exempt
(table-driven and arrange-act-assert structure legitimately repeats).

### 3. Package-size budget (`TestPackageSizeBudget`)

Every per-function gate is satisfied by a god-package built from a hundred
small, low-complexity functions. `TestPackageSizeBudget` (in
`test/structure/package_budget_test.go`) caps the size of a package as a whole. Generated files
(those carrying a `Code generated ... DO NOT EDIT.` marker, plus swaggo's
non-conforming `// Package x Code generated ...` variant) are excluded so
embedded specs do not masquerade as hand-written code.

**Scope: `pkg/` and `internal/`, with a separate ceiling per tree.**

| Tree | LOC ceiling | File ceiling | Set by |
| --- | --- | --- | --- |
| `pkg/` | 11,800 | 35 | `pkg/portal` (11,792 LOC), `pkg/middleware` (33 files) |
| `internal/` | 3,418 | 10 | `internal/platform/promptlayer` (3,418 LOC, 10 files) |

`internal/` was never exempt by design — it fell outside the walk because the
walk was rooted at `pkg/`, so the roughly 12k lines that #894 and #895 moved into
`internal/platform` and `internal/httpserver` left budget coverage as a side
effect of an API-stability change (#1079). A package too large to reason about is
too large wherever it lives. The `internal/` ceiling is seeded **at** the current
largest rather than above it, so `internal/` does not inherit the far looser
`pkg/` allowance it was never measured against; the next line added to
`internal/platform/promptlayer` fails the gate, and the answer is to decompose it.

Both are **ceilings to ratchet down**, not numbers to raise: if a package hits
the budget, decompose it into cohesive sub-packages rather than bumping the
constant. The `pkg/` budget started at 13,000 and was ratcheted to 11,800 after
`pkg/pkcestore` was extracted from `pkg/admin` (#636); further ratchets drive the
decomposition of `portal` and `admin`. Run it with
`go test -run TestPackageSizeBudget ./test/structure/`.

### 4. Import ratchet (`TestPackageImportRatchet`)

The depguard rules above lock down specific *directions*. The ratchet (in
`test/structure/pkg_relationship_test.go`) is the complementary backstop: it freezes the
**entire** first-party import graph. The allowed edges are stored in
`test/structure/testdata/allowed_internal_imports.txt`, seeded from the current graph, and the
gate asserts that the golden and the graph are **equal in both directions**. New
coupling between two internal packages is therefore never accidental; it is a
reviewable diff to the golden file.

- A first-party edge in the graph that is **not** in the golden fails — including
  a same-direction edge the depguard rules permit.
- An edge in the golden that **no longer exists** fails too (#1081). The golden is
  an allowlist, so a stale entry silently pre-approves reintroducing coupling that
  was deliberately removed. Asserting both directions makes the golden an exact
  mirror of the graph by construction rather than by discipline, which matters
  most during decomposition work, since removing coupling is precisely what it
  does.

When you genuinely need a new internal dependency — or you removed one — regenerate
the golden and justify the change in your PR:

```bash
go test -run TestPackageImportRatchet ./test/structure/ -args -update-imports
```

Regeneration rewrites the file wholesale from the current graph, so it handles
additions and removals alike. The golden is a **ceiling to ratchet down**: as
coupling is removed, edges drop out on regeneration and the surface shrinks. It
is not a list to pad. Regenerating it records an import; it does not admit one
that gate 8 or gate 9 refuses.

### 5. Package cohesion (`TestPackageCohesion`)

The size budget is gamed by shattering a god-package into several tightly-coupled
fragments — smaller by LOC, worse by design. Cohesion catches the opposite smell:
a package whose declarations split into two or more independent islands is two
packages sharing one import path, which the size budget cannot see.

`TestPackageCohesion` (in `test/structure/pkg_relationship_test.go`) builds each package's
declaration reference graph — nodes are package-level funcs, methods, types,
vars and consts; edges connect a declaration to every package-level identifier it
references, so two declarations that share a common type or helper are connected
through it. It then fails any package holding **more than one significant
cluster** (a connected component of five or more declarations). Lone leaves and
tiny helper groups are tolerated as appendages; two substantial islands that
touch nothing in each other are the pathology. The failure names each cluster's
members so the seam to cut is explicit.

Packages with two or more significant clusters today are seeded into
`cohesionAllowlist`, keeping the gate green while flagging them for decomposition
in follow-ups. The allowlist is meant to **shrink**, never grow: once a seeded
package is split, remove its entry (the gate fails if a stale entry no longer
has multiple clusters). Run it with `go test -run TestPackageCohesion .`.

Every entry carries two required fields, enforced by
`TestCohesionExemptionsAreJustified`: `why` names the clusters the gate reports
for that package, and `exit` states the decomposition that retires the entry.
An allowlist entry with neither is indistinguishable from a permanent exemption —
the reader cannot tell a package awaiting decomposition from one nobody ever
intended to split (#1081).

`why` must open with the cluster count in the form `N clusters:`, and the test
checks that count against the number the gate actually measures. Split one of
these packages partway and the entry that still claims the old shape fails, so
the justification cannot decay into decoration. Example:

```go
"pkg/tuning": {
    why:  "2 clusters: PromptManager with its file loading (9 decls) and RuleEngine ...",
    exit: "split into pkg/tuning/prompts and pkg/tuning/rules; ...",
},
```

**Known blind spot.** The shared-identifier edge is deliberate — it stops the
gate from false-flagging independent handlers that legitimately cohere over one
shared `Store` (issue #738 calls this out explicitly). The cost is a false
*negative*: two genuinely-unrelated islands that both happen to touch a single
*incidental* package-level symbol (a shared `log` var, a sentinel `errNotFound`,
one common options struct) are joined through it and read as cohesive. So the gate
reliably catches fragmentation where the islands share nothing, but a determined
author can evade it by threading one common reference through both halves. This is
why cohesion is a heuristic backstop, not a proof; the exact direction gates (1
and 4) are the un-gameable half.

The obvious refinement was measured and rejected (#1080). Discounting a
connection that survives only through one shared declaration — flag a package
whose graph splits into two significant clusters once a single cut vertex is
removed — flags **50 of the 158** first-party packages that are green today,
including `pkg/platform`, `pkg/auth`, `pkg/middleware` and most toolkits. The cut
vertex is almost always the package's central type (`Handler`, `Toolkit`,
`Store`, `Config`) and the "split" is its methods separating from the free
functions around it: precisely the cohesive shape the shared-identifier edge
exists to admit. Weighting edges by the referenced symbol's kind (a shared named
type counting for more than an incidental value) remains the open avenue.

### 6. Exported-surface budget (`TestPackageExportedSurfaceBudget`)

The public-API counterpart to the LOC budget: where gate 3 bounds how much a
package *weighs*, this bounds how much of it is *exported*. A small public
surface is the idiomatic Go goal — minimal API, internals unexported — and
unlike an LOC cap it cannot be satisfied by reshuffling whitespace or splitting
files. The only way under the budget is to unexport helpers or move detail into
`internal/`, which is the behaviour we want to pressure toward.

`TestPackageExportedSurfaceBudget` (in `test/structure/pkg_surface_budget_test.go`) counts
**top-level exported identifiers** per `pkg/` package — exported package-scope
funcs, types, vars and consts, one unit per exported name (each name in a grouped
var/const block counts), regardless of a type's fields or methods — and fails any
package exporting more than **150**. The largest surfaces today are
`pkg/middleware` (138), `pkg/platform` (137) and `pkg/portal` (129), each with at
least twelve identifiers of headroom after #1077. Like the LOC budget it
is a **ceiling to ratchet down**: if a package hits it, shrink the public API
(unexport module-internal helpers, hide detail behind interfaces or in
`internal/`) rather than raising the constant. Run it with
`go test -run TestPackageExportedSurfaceBudget .`; `-v` logs the five largest
surfaces so the numbers above are reproducible from the gate itself.

**Scope: `pkg/` only, deliberately** (#1079). Unlike the size budget, this gate
does not cover `internal/`. It measures *public API*: under `pkg/` an exported
name is a semver commitment to consumers outside the module, while under
`internal/` it is merely module-visible and costs a consumer nothing. The
measurement supports that reading — the largest `internal/` surface is 11
identifiers against a ceiling of 150 here, so applying the gate to `internal/`
would be either decoration at 150 or a constant tripwire at 11. Revisit only if
an `internal/` package starts exporting a public-API-sized surface, which the
size budget would flag first.

### 7. Stability policy (`TestPublicSurfacePolicy`)

Gate 6 bounds how much a package exports; this one asks whether the package
should be under `pkg/` at all. The module is published at major version 1 with no
`/vN` suffix, so in Go semantics everything importable carries a compatibility
promise. [docs/library/stability.md](docs/library/stability.md) narrows that
promise to a named supported surface, and until #1076 nothing enforced the
narrowing — twenty-two packages had accumulated under `pkg/` that were
implementation detail with a single composition-root importer.

`TestPublicSurfacePolicy` (in `test/structure/pkg_stability_policy_test.go`) fails when a
package under `pkg/` is outside the supported surface **and** has at most one
distinct first-party importer. One importer means the package exists to serve
exactly one caller, which is the signature of an implementation seam. Two is the
threshold rather than one because a package genuinely shared between subsystems
is doing integration work even before an external consumer appears.

If it fires, in order of preference:

1. **Move it under `internal/`** — `internal/httpserver/...` for HTTP adapters the
   composition root mounts, `internal/platform/...` for facade seams, following
   the precedent of #894 and #1076. Go's own `internal/` rule then makes the
   boundary unforgeable rather than merely documented.
2. **Promote it** in `docs/library/stability.md`, if a library consumer could
   reasonably construct it directly, and say why in the pull request.
3. **Add a `stabilityAllowlist` entry** with a written justification and an exit
   condition. The existing entries are reference implementations of interfaces
   the supported surface exposes (the Postgres stores and provider adapters a
   consumer passes to `platform.WithSessionStore`, `WithQueryProvider` and their
   siblings), plus `pkg/admin` and `pkg/database/migrate`, which a consumer
   mounts and runs directly.

A stale entry fails the gate too, so an exemption cannot outlive the condition
that justified it. The supported-surface list in the test and the table in
`docs/library/stability.md` must be kept in step: the doc is the promise, the
test is the gate.

### 8. Area order (`TestAreaOrder`)

depguard (gate 1) fixes the direction between layers. This gate fixes it between
the product areas, which had grown to import each other in both directions
(#3203). An area imports the areas it can reach by following the arrows, and
none of the others:

```mermaid
flowchart LR
    sites --> applications --> endpoints --> scripts --> webhooks --> assets --> notifications --> projects --> resources
```

| Area | Holds |
| --- | --- |
| Resources | Managed files and folders: storing, scanning, finding and downloading them. |
| Projects | A project, its team, its links and its pages. |
| Notifications | What a person is told and how it reaches them: the queue, rendering, channels and preferences. |
| Assets | The portal's saved assets and collections, and sharing, feedback and the other portal surfaces over them. |
| Webhooks | Inbound sources: receiving an event, verifying it, storing it and reading it as a table. |
| Scripts | Managed scripts: writing, checking, scheduling and running them. |
| Endpoints | Scripts served over HTTP: bindings, calls and forms. |
| Applications | An application's parts, environments, releases and schemas. |
| Sites | Sites, their branches, domains, builds and serving. |

`test/structure/testdata/area_map.tsv` gives every first-party package an area,
or one of `composition`, `platform`, `connections`, `tools` and `shared`. The
longest matching path wins, and a package no entry covers fails, so a new
package is placed on purpose. Place it by what it holds: `appenv` sits under
`internal/application` and is scripts, because it is how a run finds its
version and variables.

- **Composition** packages (`cmd/`, `internal/httpserver`, `pkg/platform` and the
  wiring packages) may import any area, and no area may import them. Each entry
  carries the reason it is one.
- **Shared and platform** packages are classified, and their imports of the areas
  are not checked yet. Several are features without an area of their own:
  knowledge, approvals, prompts and the notify tool.

When the test refuses an import, either define an interface in the lower area
and implement it in the higher one, or move the type both use down. The imports
that went against the order when the gate was added are in `area_exceptions.tsv`,
each with the change that would remove it. The list takes no new entry: `make
ratchet-check` compares it with the merge base.

### 9. Import ceilings (`TestImportCeilings`)

The ratchet (gate 4) records a new import and never refuses one. This gate caps
how many first-party packages an ordinary package imports at **15**; the median
package imports three (#3202). A package already above that is listed in
`test/structure/testdata/import_ceilings.tsv` with its count.

- An import above the ceiling fails. Move the code that needs it to another
  package, or invert the dependency behind an interface.
- Removing an import fails until the ceiling is lowered to match, and at 15 or
  fewer the entry is removed.
- A ceiling never rises and no package is added to the list: `make
  ratchet-check` compares it with the merge base, and names the imports the
  branch added.

Composition packages, whose job is to import, have no ceiling. Their counts are
logged by `go test -v -run TestImportCeilings ./test/structure/`.

### 10. Suppression counts (`TestSuppressionCounts`)

`test/structure/testdata/suppression_counts.tsv` holds the number of `nolint`
directives in production code for each linter, and of `#nosec` (#3202). The test
holds it equal to the tree, and `make ratchet-check` refuses a count above the
merge base's. A change that has to add a suppression removes another one of the
same linter. After removing one, rewrite the table:

```bash
go test -run TestSuppressionCounts ./test/structure/ -args -update-suppressions
```

A `nolint` directive names its linters and gives its reason
(`//nolint:errcheck // the reason`), and `nolintlint` reports one that no
longer suppresses anything. Delete it, and lower the count in the same change.

The portal's lint has the same list in `ui/eslint-suppressions.json`. The rule
`local/no-one-off-control` refuses a button, field, table, overlay, browser
dialog or date and number format made outside `ui/src/components/ui`, and names
the shared part to use (#3267). After replacing one, run
`npx eslint --prune-suppressions` in `ui/`; `make ratchet-check` refuses a rule's
count above the merge base's.

`wrapcheck` is configured to accept an unwrapped error from a first-party
package, which already says what failed. An error from a third-party or standard
library package is still wrapped.

## Security

- Never commit secrets or credentials
- Run `gosec ./...` before submitting PRs
- Two Semgrep configurations run, and they are scoped differently. `.semgrep/`
  runs over the whole tree with the `p/golang` registry ruleset (`make semgrep`),
  because a finding there is a defect wherever it sits; `make semgrep-changed`
  runs both over the files your branch changed early in `make verify`, so a finding
  fails in seconds rather than in verify's static lane (#2145, #2339). `.semgrep-diff/` runs against the lines your branch changed
  (`make semgrep-diff`), because its rules refuse a syntactic shape that a
  diff-scoped CI check rejects with reasoning Semgrep does not have -- the
  allocation-size rule matches 55 places in this tree and CodeQL flags none of
  them. Add a rule to the first when the shape is always wrong, and to the
  second when it is wrong only where CI says so. `make semgrep-diff` runs every
  file in the directory: `go-alloc.yml` (CodeQL's allocation-size-overflow) and
  `go-relay.yml` (CodeQL's reflected-xss: a handler writing a recorded or
  upstream body, or copying another response's header map, #2018). A rule
  added there gets a case in `test/gates/semgrep_diff_test.go` holding it to
  the shape it was written for.
- Report security vulnerabilities via [SECURITY.md](SECURITY.md)
- Follow secure coding practices

## Releasing

A release is either tagged straight from `main`, or cut as one or more
release candidates and then a final tag on the same commit (#2012). A
candidate is a build being judged, not a release.

**Straight from `main`.** Run `make release-tag-check TAG=v1.140.1` on the
commit and push the tag. A final tag with no candidate passes the check.

**With candidates:**

1. **Gate the candidate.** On the commit to release, run `make verify-release`
   (CodeQL, mutation testing, and the acceptance suite with every ticket's
   recorded run). The release gates measure from the last final release, never
   from a candidate.
2. **Tag the candidate.** `make release-tag-check TAG=v1.139.0-rc1`, then push
   `v1.139.0-rc1`. The release workflow publishes it as a GitHub pre-release
   and a Docker image tagged `v1.139.0-rc1` only. `latest` and `v1` do not
   move, the Homebrew tap is not updated, and nothing is published to the MCP
   Registry.
3. **Run it on the staging deployment.** Upgrade staging to the candidate with
   its real configuration and soak it. A problem is fixed on `main` and released
   as the next candidate, `v1.139.0-rc2`, from step 1.
4. **Tag the final release on the candidate's commit.**
   `make release-tag-check TAG=v1.139.0` refuses a final tag on any commit other
   than the one its latest candidate was built from, so nothing that merged after
   the candidate reaches the release untested. Push `v1.139.0`. The workflow
   runs the same check, publishes `latest`, `v1` and the Homebrew formula, and
   writes the changelog against the previous final release, so it lists
   everything since then, not only what changed since the candidate.
5. **Write the release notes** against the final tag.

Once a version has a candidate, its final tag must be on the commit its
latest candidate was built from.

**The E2E Nightly** (#2036). A final tag is refused while the most recent E2E
Nightly run on `main` that passed or failed was a failure; the refusal names the
run and its failing tests. `make release-tag-check` reads it with `gh`, so it
needs `gh` signed in, and the release workflow reads it with its own token. Fix
the failure and dispatch the nightly again (`gh workflow run e2e-nightly.yml`).
To release over it anyway, tag with an annotation carrying a line
`release-without-nightly: <reason>`. A candidate is not held to the rule, since
it may carry the fix. A red night opens one issue titled "E2E Nightly is
failing" naming the failing tests, comments on it on each later red night, and
a green night closes it. A merge to main whose pull request closes that issue
dispatches the nightly on main at once (`e2e-nightly-on-fix.yml`), and when a
tag is refused over a red run that ran on an older commit than the tag's, the
refusal says so and names the run on a newer commit that is queued or running,
or that none is (#2310). A passing nightly on any branch whose commit has the tagged commit's
tree counts as the tag's own (#2487): a nightly-fix pull request runs the full
nightly on its branch before it merges, and the merge commit of an up-to-date
branch has the same tree, so the tag check accepts that run and names it,
unless a run on `main` that failed finished after it. The release job frees
the runner's disk before GoReleaser builds every platform (#2488).

A pull request that changes how the dev stack starts or how the suite is
launched (`dev/`, the `Makefile`, `scripts/acceptance*`,
`scripts/release-acceptance.sh`, the harness files under `test/acceptance/`,
or the two acceptance workflows) runs one acceptance group in CI on Linux
before it merges: the `worker-off` environment, with `make dev-smoke` first
(#2274). Its steps are `.github/workflows/acceptance-run.yml`, the workflow
every nightly acceptance job calls, so the two cannot drift apart.

A criterion that runs a binary with `exec.Command` runs only what that job
provides (#2398). `.github/acceptance-binaries.tsv` lists each binary the suite
runs and where the job gets it (`runner-image`, `step:<name>` naming a step of
`acceptance-run.yml`, or `darwin-only`), and
`TestAcceptanceExecsOnlyWhatCIProvides` (`test/structure`) fails on a binary
not listed, naming the file and line, on a `step:` the job does not have, on a
listed binary no criterion runs any longer, and on a `darwin-only` binary run
outside a function that branches on `runtime.GOOS`. The platform binary a
criterion builds with `go build` is not listed. Draw a fixture another way
before adding a tool to the job.

## Getting Help

- Open an issue for bugs or feature requests
- Check existing issues before creating new ones
- Join discussions in pull requests

## License

By contributing, you agree that your contributions will be licensed under the Apache License 2.0.
