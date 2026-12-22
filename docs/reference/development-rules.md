# Development Rules

`CLAUDE.md` states the rules every change to this repository is held to. Some
are enforced: a Makefile target, a Go test or a CI job fails a change that
breaks them. The rest are steps only a person (or the agent doing the work)
can take, such as writing a threat model or reviewing a diff. This page says
which is which, so a rule that reads as binding is never mistaken for one with
a check behind it.

`TestEveryRuleIsClassified` (`test/gates/claude_rules_test.go`) reads this
table and `CLAUDE.md` together. It fails when `CLAUDE.md` gains a numbered
rule or a CRITICAL section this table does not list, when the table lists a
rule `CLAUDE.md` no longer states, when a row names a gate that does not exist,
and when a rule is classified as anything other than **enforced** or
**human**. A rule with no gate either gains one or is marked a human step;
there is no third class.

A gate in the last two columns is one of:

- `make <target>`: a Makefile target, most of them steps of `make verify`;
- `Test...`: a Go test, run by `make verify` (or by the CI job its package runs in);
- a path: the script or configuration file that holds the rule.

## The rules

| Rule | Section | Status | Gate | What the gate checks |
|---|---|---|---|---|
| CRITICAL - Factual Integrity (No Confabulation) | Factual Integrity | human | | Every claim in prose (a pull request, a commit message, a review) is checked against the diff or a file by the person writing it. |
| Never assert facts you haven't verified | Factual Integrity | human | | Read the file or check the behavior before stating it. |
| Every claim must be evidence-linked | Factual Integrity | human | | Each claim is visible in the diff or cites a file and line. |
| Never pad or embellish | Factual Integrity | human | | Describe the work that was done, and no more. |
| Uncertainty must be explicit | Factual Integrity | human | | A guess is written as a guess. |
| When reviewing, verify claims against evidence | Factual Integrity | human | | A description under review is a claim to check, not context. |
| Omission over fabrication | Factual Integrity | human | | A gap stated honestly, rather than an answer invented. |
| CRITICAL - Security Design Before Code | Security Design | human | | The threat model, the criteria it yields and the attacker's review are a person's work; rules 4 and 5 below have gates. |
| Threat model first | Security Design | human | | Written in chat before the first edit: trust boundaries, every secret and every sink. |
| Every "never" is a criterion | Security Design | human | `make acceptance-check` | The criteria a threat model yields run through the real surface like any other; what they search is the threat model's call. |
| A separate security review before `make verify` | Security Design | human | `make security-diff` `make semgrep-diff` | gosec and the diff-scoped Semgrep rules run on the change; the attacker's reading of the diff is a person's. |
| No tag while a security finding is open | Security Design | enforced | `scripts/release-tag.py` `make release-tag-check` `TestReleaseTag_AnOpenSecurityIssueHoldsEveryTag` | Every tag, candidate or final, is refused while an open issue carries the `security` label, in the release workflow and locally. |
| One list per rule | Security Design | enforced | `TestSanitizeParametersCoversEveryEncryptedKey` | The audit sanitizer redacts every key the encryption layer encrypts. |
| Idiomatic Go | Code Standards | enforced | `make fmt` `make lint` | gofmt, and golangci-lint with the linters `.golangci.yml` enables, on the changed lines. |
| Test Coverage | Code Standards | enforced | `make coverage` `make patch-coverage` `TestCoverageExclusionsAgree` | Total coverage at least `COVERAGE_MIN`, changed lines at least 80%, and the local and Codecov exclusions describing one set of files. |
| Testing Definition | Code Standards | enforced | `make verify` `TestVerifyRunsTheCheapestStepFirst` | `make verify` is the gate, and its steps run in the measured order the table records. |
| CRITICAL - Coverage Verification Before Completion | Code Standards | enforced | `make patch-coverage` | Changed lines at least 80% covered; coverage of each new function is a human step on top of it. |
| CRITICAL - Integration Tests for Cross-Component Behavior | Code Standards | human | | Which change spans components, and the test that assembles them, are a person's call. |
| CRITICAL - Acceptance Criteria Before Implementation | Code Standards | enforced | `make acceptance-check` | Production Go changed with no acceptance file is reported (blocking for an agent); writing the assertions before the code is a human step. |
| CRITICAL - The criteria are then executed through the real surface, locally, before `make verify` | Code Standards | enforced | `make acceptance-check` | A changed acceptance file with no passing run recorded fails. |
| CRITICAL - The acceptance test sends every JSON form the schema admits | Code Standards | enforced | `make acceptance` `make acceptance-check` | A run fails without the file's `// Wire forms:` comment, and the check fails without the transcript; that every form is sent is a human step. |
| CRITICAL - A criterion that did not run blocks the PR | Code Standards | enforced | `make acceptance-check` | Every criterion of a changed acceptance file needs a recorded pass; absent, skipped and failed are one verdict. |
| CRITICAL - Every tool a ticket registers has a criterion that calls it through the real client | Code Standards | enforced | `make acceptance-check` | A tool the diff registers that no changed acceptance file calls fails. |
| Epics Run to Release | Code Standards | human | | A person sets an epic's tickets, answers and mockups up front; the agent then merges only on a clean CI, which the agent checks. Work outside an epic is committed by a person. |
| Go Report Card | Code Standards | enforced | `make fmt` `make lint` `.golangci.yml` | gofmt, go vet, gocyclo, ineffassign and misspell run as linters; the license file is checked by Go Report Card itself. |
| Diagrams | Code Standards | enforced | `TestDocsDrawDiagramsInMermaid` | No tracked Markdown file draws a box in characters. |
| Pinned Dependencies | Code Standards | enforced | `TestDependenciesArePinnedByDigest` | Every GitHub Action is pinned to a commit, and every Dockerfile base image and compose image to a digest. |
| Documentation Updates | Code Standards | enforced | `make doc-check` `scripts/doc-check.sh` | A change to `docs/` without `docs/llms.txt` and `docs/llms-full.txt` is reported (blocking for an agent). |
| CRITICAL - Documentation Completeness | Code Standards | enforced | `make doc-check` | A documentation-worthy change with no documentation change is reported (blocking for an agent). |
| No Tautological Tests | AI Verification | human | | Whether a test checks behavior is a reviewer's call. |
| Integration Tests for Multi-Component Features | AI Verification | human | | As Integration Tests for Cross-Component Behavior above. |
| Mutation Survival Review | AI Verification | enforced | `make mutate-diff` | The pull request's Mutation (changed lines) job fails on a survivor in a package `scripts/mutation-security-packages.txt` lists. |
| Dead Code Audit | AI Verification | human | `make dead-code` | `make verify` prints deadcode's report; which entries are library-export false positives is a person's call. |
| No Vaporware | AI Verification | enforced | `TestMigrationTablesHaveConsumers` `TestNoDeadPackages` `TestNoopOnlyInterfaces` | Every migration table has DML, every package has an importer, and no interface has only a noop implementation. |
| Dependency-First Verification | AI Verification | human | | That an upstream supports an operation is checked before anything is built on it. |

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
