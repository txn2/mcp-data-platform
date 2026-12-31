# Development Rules

`CLAUDE.md` states the principles every change to this repository is held to.
Some are enforced: a Makefile target, a Go test or a CI job fails a change that
breaks them. The rest are steps only a person (or the agent doing the work)
can take, such as writing a threat model or reviewing a diff. This page says
which is which, so a rule that reads as binding is never mistaken for one with
a check behind it.

`TestEveryRuleIsClassified` (`test/gates/claude_rules_test.go`) reads this
table and `CLAUDE.md` together. It fails when `CLAUDE.md` gains a
principle this table does not list, when the table lists a
principle `CLAUDE.md` no longer states, when a row names a gate that does not exist,
and when a rule is classified as anything other than **enforced** or
**human**. A rule with no gate either gains one or is marked a human step;
there is no third class.

A gate in the last two columns is one of:

- `make <target>`: a Makefile target, most of them steps of `make verify`;
- `Test...`: a Go test, run by `make verify` (or by the CI job its package runs in);
- a path: the script or configuration file that holds the rule.

## From a change to a merge

Everything is tested once per change (#3726).

**While it is written.** For each piece, say which areas it can break, and run
the older acceptance criteria of those areas with the new ones, on a running
stack: `make acceptance ACCEPTANCE_TICKETS=2705,2908`. Which they are is a
judgment about the change, and it is written in the pull request. What they
find is fixed before anything is pushed.

**Before the push.** `make pre-push`: the checks CI does not have, lint, and the
tests of the changed packages and of those importing them. `make codeql` runs
once beside it, in a checkout of its own. `make upgrade-test` when the change
has a migration, and `make release-check` when the release configuration or the
image changed. `make verify` runs all that CI runs on one machine; it is not
required.

**On the pull request.** The first run of the E2E Nightly runs every acceptance
criterion once, in groups of about the same length
(`scripts/acceptance-plan.py`, `test/acceptance/durations.tsv`). A push after it
runs the criteria that have not passed, those whose files it changed, and those
of the tickets a commit of it names:

```
fix(comments): the reply keeps its draft (#3724)

Affects: #2705, #2908
```

`Affects: none, <why>` says that no older ticket is reached. A push that changes
product code and says neither is refused. One that changes a migration, sign-in,
permissions, encryption, a dependency, the stack or the suite itself runs
everything again, and so does one after main has moved. The job
`E2E Nightly (pre-merge)` passes when every criterion has passed on the pull
request, an earlier run's counted. Nobody merges without it; the branch
protection of main requires Lint, Test and Build.

**What fails by chance** is run again alone, and then fixed or deleted in the
same pull request. Nothing is repeated on a pull request. The Acceptance Repeat
(`acceptance-repeat.yml`) runs the time-sensitive criteria, and those main
changed in the last two days, five times each once a day, and lists the ones
that both failed and passed in the issue "Flaky criteria".

## A mockup is the page

A page is approved before its server is built, and the mockup is the page itself
(#3741).

1. Make the page in `ui/`, from the portal's components, on made-up data
   (`VITE_MSW=true`). What only the mockup needs is behind `isMockups()`
   (`VITE_MOCKUPS=true`).
2. Name each state in `ui/e2e/approved/states.ts`: the ticket, the address, what
   is pressed or typed, and a text that is on the page once it has loaded. For
   each page that is the empty state, one and many, the longest text, an error,
   and a reader who may not change anything.
3. `make approved-pictures ARGS=--update-snapshots=missing` draws the pictures at
   1440 and 390 pixels, in the browser image CI uses. They are what is approved.
4. Commit the pictures, and name that commit in the epic, on a line that says
   ``Approved pictures: `<commit>` ``. The pull request names the epic
   (`Epic: #<n>`).
5. Build the server behind the page.

CI compares every state with its picture (`make approved-pictures`) and every
changed picture with the commit the epic names (`scripts/approved-commit.py`). A
picture is never made again to pass: a change of the page is a new approval.

## The rules

| Rule | Section | Status | Gate | What the gate checks |
|---|---|---|---|---|
| Look for the failure first | Principles | human | `make upgrade-test` | The upgrade test runs before every release build and in the E2E Nightly; running it before the push is a person's step. |
| Follow what depends on it | Principles | human | `make state-readers-check` `make builtin-pages-check` `make acceptance-copy-check` `make e2e-copy-check` `make surface-check` | Each reports one kind of dependent; finding the rest is a person's step. |
| State what you verified | Principles | human | | Every claim in prose is checked against the diff, a file or a command's output. |
| Find the cause | Principles | human | | What a failure means is a person's call. |
| Confirm the dependency | Principles | human | | That an upstream supports an operation is checked before anything is built on it. |
| Start from the person | Principles | human | `make portal-surface-check` | A tool or configuration section with no portal change is reported; whether a person can finish the task is a person's call. |
| Criteria before code | Principles | enforced | `make acceptance-check` | A changed acceptance file with no recorded pass fails, as does a registered tool no criterion calls; writing them before the code is a human step. |
| Tests that can fail | Principles | enforced | `make schedule-lane` `make acceptance` `make mutate-diff` | Changed tests run repeatedly on one and two CPUs, an acceptance run needs its `// Wire forms:` comment, and a surviving mutant in a security package fails. |
| Trace every secret | Principles | human | `make security-diff` | gosec reads the change; the threat model is a person's work. |
| One list per rule | Principles | enforced | `TestSanitizeParametersCoversEveryEncryptedKey` | The audit sanitizer redacts every key the encryption layer encrypts. |
| Read it as an attacker | Principles | human | `make security-diff` `make semgrep-diff` | gosec and the diff-scoped Semgrep rules run on the change; the attacker's reading is a person's. |
| Nothing for later | Principles | enforced | `TestMigrationTablesHaveConsumers` `TestNoDeadPackages` `TestNoopOnlyInterfaces` | Every migration table has DML, every package an importer, and no interface only a noop. |
| Idiomatic and simple Go | Principles | enforced | `make fmt` `make lint` `TestSuppressionCounts` | gofmt, the linters `.golangci.yml` enables, and a suppression count that only falls. |
| Sanitize what is logged | Principles | human | | GitHub code scanning reports an unsanitized value on the pull request. |
| Test what changed and what it reaches | Principles | human | `make pre-push` `TestVerifyRunsTheCheapestStepFirst` `TestAPushOfProductCodeSaysWhatItAffects` | `make pre-push` runs the checks CI does not have and the affected packages' tests; a push after a failed run is refused when it changes product code and names no affected ticket. Which older criteria a change reaches is a person's judgment. |
| A warning is a question | Principles | human | `make doc-check` `make acceptance-check` `make portal-surface-check` | Each prints its warning; answering it is a person's step. |
| Cover the change | Principles | enforced | `make coverage` `make patch-coverage` `TestCoverageExclusionsAgree` | Total coverage at least `COVERAGE_MIN`, changed lines at least 80%, by the unit tests and the RealDB tests together. |
| Keep the docs true | Principles | enforced | `make doc-check` `TestDocsDrawDiagramsInMermaid` | A change that needs docs and has none is reported; a box drawn in characters fails. |
| Pin what comes from outside | Principles | enforced | `TestDependenciesArePinnedByDigest` | Every action, base image and compose image carries a digest or commit. |
| No tag over a security finding | Principles | enforced | `scripts/release-tag.py` `make release-tag-check` `TestReleaseTag_AnOpenSecurityIssueHoldsEveryTag` | Every tag is refused while an open issue carries the `security` label. |
| Epics run to release | Principles | human | | The maintainer sets an epic's scope up front; the agent merges only on a clean CI. |

## Coupling and suppressions

These rules are not in `CLAUDE.md`. `CONTRIBUTING.md` ("Structural
maintainability gates") describes each one and what to do when it fails.

| Rule | Gate | What the gate checks |
|---|---|---|
| A product area imports only the areas before it | `TestAreaOrder` `make ratchet-check` | The order is resources, projects, notifications, assets, webhooks, scripts, endpoints, applications, sites. No area imports composition, every package has an area, and the list of exceptions only gets shorter. |
| An ordinary package imports at most 15 first-party packages | `TestImportCeilings` `make ratchet-check` | A package already above 15 has its count as its ceiling, and a ceiling only goes down. Composition packages have none. |
| Lint suppressions only decrease | `TestSuppressionCounts` `make ratchet-check` | The count of `nolint` directives in production code for each linter, and of `#nosec`, equals a checked-in table and is no higher than at the merge base. |

The tests hold each table equal to the tree. `make ratchet-check`, a step of
`make verify` and of CI, compares the tables with the merge base, so a change
that edits a table together with the code still fails.

## Upgrades

[API Stability](../library/stability.md#upgrading-from-the-last-release) states
these to operators.

| Rule | Gate | What the gate checks |
|---|---|---|
| A database the last release wrote works in this one | `make upgrade-test` | The last final release's image writes one of each thing a deployment stores; this tree's build reads it all back, runs the schedule and uses the stored secret, which is then searched for in every answer, both logs and a dump of the database. In the release workflow before anything is built, and in the E2E Nightly. |
| A migration leaves the schema usable by the previous release | `make upgrade-test` | The previous release answers reads and writes while this one's migrations apply beside it, and after, with no call failing. |
| A release removes nothing unlisted | `make surface-check` `make upgrade-test` | Routes, configuration keys and tools against the last final release, less what `test/toolsurface/removed-surface.txt` names. |
| A configuration key is accepted for one more minor release after it is renamed | `TestConfigKeys` | Every key the file accepts is in `pkg/platform/testdata/config-keys.txt`; one that goes needs a `retired` line, and a file using it has to start and say `deprecated_key`. |
