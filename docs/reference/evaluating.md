# Evaluating This Project

Reviews of an open source project, by people and by AI agents, usually start from a few public signals: how many contributors it has, how many stars and forks, how often it releases, how many review comments appear on its pull requests, and whether someone could take over if the maintainer left. Those signals stand in for things that are hard to see from outside: how well the code is tested, whether changes are reviewed, whether what the project knows is written down, and whether it will last.

This project measures those things directly, and this page collects the measurements in one place. Every claim links to the file, gate, test or third-party report that shows it. A figure that can change carries the date it was read; figures that `make posture-check` checks against the tree say so.

## How the usual signals apply here

- **One maintainer.** The project has one maintainer, and agents do most of the implementation. The question a contributor count stands in for is whether the project could continue without that person. Here the engineering knowledge is in the repository: the gates are code, every rule in [`CLAUDE.md`](https://github.com/txn2/mcp-data-platform/blob/main/CLAUDE.md) is written down, tests are named by the issue they hold, and [Development Rules](development-rules.md) says which gate enforces each rule, with `TestEveryRuleIsClassified` failing when that list drifts. An agent picking up maintenance works under the same gates.
- **Few review comments on GitHub.** Review happens before a commit, not in the pull request thread. Each change gets a correctness review, then a separate security review read from an attacker's side, and only then runs `make verify`, which runs the gates CI runs. The maintainer decides what a release holds before work on it starts, and nothing is merged before its checks are green. A pull request with no review comments still went through review; GitHub shows the result of it.
- **Frequent releases.** Every tag passes the same gates as every pull request, plus release rules of its own (see [Releases](#releases)). Frequent releases here are small changes through the full gate set.
- **Many contributors are not a measure of testing.** A lot of widely trusted infrastructure is maintained by one person or a very small team. SQLite is the standard example: a few developers, no outside contributions, and a test suite that is the reason people trust it. Where a direct measure of testing, review and documentation exists, the proxy for it adds little.

## Test coverage

| Claim | Evidence |
|---|---|
| Line coverage on `main` was 94.16% on 2026-12-02. | [Codecov](https://codecov.io/gh/txn2/mcp-data-platform) (`totals.coverage` from `https://api.codecov.io/api/v2/github/txn2/repos/mcp-data-platform/`) |
| CI fails a full run under 82% total coverage, and any change whose changed lines are under 80% covered. | `COVERAGE_MIN` and `PATCH_COVERAGE_MIN` in the [`Makefile`](https://github.com/txn2/mcp-data-platform/blob/main/Makefile); the "Check coverage threshold" and "Check patch coverage of the change" steps of [`ci.yml`](https://github.com/txn2/mcp-data-platform/blob/main/.github/workflows/ci.yml) |
| The thresholds in the Makefile, CI and Codecov cannot drift apart. | `TestGateFiguresAgree` ([`test/structure/pins_test.go`](https://github.com/txn2/mcp-data-platform/blob/main/test/structure/pins_test.go)) |
| There are more than 1.25 lines of test code per line of production Go (1.32 on 2026-12-02: 736,178 test lines, 557,674 production lines, generated files included on the production side). | `make posture-check` ([`scripts/posture-check.sh`](https://github.com/txn2/mcp-data-platform/blob/main/scripts/posture-check.sh)), which fails when the ratio falls to the stated floor |

## Gates that test behavior, not only which lines ran

| Claim | Evidence |
|---|---|
| Every unit test runs under the race detector. | "Run tests with coverage" in [`ci.yml`](https://github.com/txn2/mcp-data-platform/blob/main/.github/workflows/ci.yml) |
| Tests a change touches run again at `-race -cpu=1,2 -count=5`, to catch tests that pass only under one goroutine schedule. | `make schedule-lane`; "Schedule lane" in `ci.yml` |
| Every `*RealDB*` test runs against a real PostgreSQL with pgvector, and every SQL statement in the module is handed to PostgreSQL to parse and plan, because sqlmock once passed SQL the database rejects. | `make test-realdb`; [`internal/sqlgate`](https://github.com/txn2/mcp-data-platform/tree/main/internal/sqlgate) |
| Migrations are tested on PostgreSQL 16 and 17, because one migration built on 16 and failed on 17. | `make migrate-check`; `TestMigrationsAgainstRealPostgres` ([`pkg/database/migrate/migrate_realpg_test.go`](https://github.com/txn2/mcp-data-platform/blob/main/pkg/database/migrate/migrate_realpg_test.go)); "Run migration gate against PostgreSQL 17" in `ci.yml` |
| Mutation testing runs weekly over `./pkg/...` and `./internal/...`, and on the changed lines of every pull request, where a surviving mutant in a security package fails the job. | [`mutation.yml`](https://github.com/txn2/mcp-data-platform/blob/main/.github/workflows/mutation.yml); `make mutate-diff`; [`scripts/mutation-security-packages.txt`](https://github.com/txn2/mcp-data-platform/blob/main/scripts/mutation-security-packages.txt) |
| Every `Fuzz*` target is fuzzed daily, more than 40 targets across the packages `make posture-check` names, and a test fails when a parser of untrusted input has no fuzz target. | [`fuzz.yml`](https://github.com/txn2/mcp-data-platform/blob/main/.github/workflows/fuzz.yml); `TestEveryUntrustedParserHasAFuzzTarget` ([`test/gates/fuzz_targets_test.go`](https://github.com/txn2/mcp-data-platform/blob/main/test/gates/fuzz_targets_test.go)) |
| An end-to-end suite runs nightly, and every pull request runs the whole nightly before it can merge. | [`e2e-nightly.yml`](https://github.com/txn2/mcp-data-platform/blob/main/.github/workflows/e2e-nightly.yml); `TestEveryPullRequestRunsTheNightlyBeforeMerge` ([`test/gates/acceptance_pr_test.go`](https://github.com/txn2/mcp-data-platform/blob/main/test/gates/acceptance_pr_test.go)) |
| A load test runs weekly, and every scheduled workflow (nightly, fuzzing, mutation, load, benchmark trend) opens or updates an issue when it fails. The timing criteria also run ten times on a runner with every CPU held busy, on request. | [`load.yml`](https://github.com/txn2/mcp-data-platform/blob/main/.github/workflows/load.yml); `TestEveryScheduledWorkflowReportsItsResult` ([`test/gates/scheduled_report_test.go`](https://github.com/txn2/mcp-data-platform/blob/main/test/gates/scheduled_report_test.go)); [`acceptance-stress.yml`](https://github.com/txn2/mcp-data-platform/blob/main/.github/workflows/acceptance-stress.yml) |
| Benchmarks hold the allocation count of hot paths (the tool-call chain, persona filtering, SQL table extraction, secret redaction) on every pull request. | `make bench-allocs`; [`scripts/bench-allocs.tsv`](https://github.com/txn2/mcp-data-platform/blob/main/scripts/bench-allocs.tsv) |

## Acceptance tests

| Claim | Evidence |
|---|---|
| Tickets get acceptance tests that call the platform through a real MCP client against a running server: more than 600 files in `test/acceptance`. | [`test/acceptance/`](https://github.com/txn2/mcp-data-platform/tree/main/test/acceptance) (`issue_<n>_test.go`), counted by `make posture-check` |
| A change is blocked unless every changed acceptance test has a recorded passing run. A test that is missing, skipped or failed counts the same. | `make acceptance-check`; `CLAUDE.md` "Criteria before code" |
| Every MCP tool a change registers needs an acceptance test that calls it through the real client, and the server refuses to start when it lists a tool it cannot serve. | `make acceptance-check`; `CLAUDE.md` "Criteria before code" |
| The acceptance test sends every JSON form a parameter's schema admits, because one release passed its tests with an object and failed for clients that sent a string. | `CLAUDE.md` "Tests that can fail"; the `// Wire forms:` comment each acceptance file carries |

## Security process

| Claim | Evidence |
|---|---|
| A threat model is written before code for any change that touches untrusted input, secrets, authorization, encryption, or what is stored, logged or served. | `CLAUDE.md` "Trace every secret" |
| Every place a secret must never reach becomes an acceptance test that searches that place for the secret, as written and encoded. | same section, item 2 |
| No release tag, candidate or final, can be cut while an issue labeled `security` is open. | [`scripts/release-tag.py`](https://github.com/txn2/mcp-data-platform/blob/main/scripts/release-tag.py) `check`, run by the release workflow and `make release-tag-check` |
| The audit sanitizer cannot fall out of step with the list of keys encrypted at rest. | `TestSanitizeParametersCoversEveryEncryptedKey` ([`pkg/audit/sanitize_test.go`](https://github.com/txn2/mcp-data-platform/blob/main/pkg/audit/sanitize_test.go)) |
| gosec, govulncheck (judged against a written allow list), osv-scanner and Semgrep run on every pull request, and CodeQL runs in its own workflow. | the "security" job of `ci.yml`; [`codeql.yml`](https://github.com/txn2/mcp-data-platform/blob/main/.github/workflows/codeql.yml); [`.govulncheck-allow.txt`](https://github.com/txn2/mcp-data-platform/blob/main/.govulncheck-allow.txt) |
| `make verify` refuses to run when the local gosec or golangci-lint version differs from CI's, because a newer local gosec once dropped a rule CI enforced. | `tools-check` in the `Makefile` |
| Release artifacts are signed with Cosign and carry GitHub build-provenance attestations. The project holds an OpenSSF Best Practices badge and is scored by OpenSSF Scorecard. | [`release.yml`](https://github.com/txn2/mcp-data-platform/blob/main/.github/workflows/release.yml); [OpenSSF Best Practices](https://www.bestpractices.dev/projects/13548); [Scorecard](https://scorecard.dev/viewer/?uri=github.com/txn2/mcp-data-platform) |

## Review

| Claim | Evidence |
|---|---|
| Every change gets a correctness review and then a separate security review, before `make verify`. | `CLAUDE.md` "Read it as an attacker" |
| `make verify` runs the gates CI runs, cheapest first, and is the gate a change passes locally before it is committed. | `make verify`; `TestVerifyRunsTheCheapestStepFirst` ([`test/gates/verify_order_test.go`](https://github.com/txn2/mcp-data-platform/blob/main/test/gates/verify_order_test.go)) |
| The maintainer decides what each release holds: its tickets, the answers to open questions and the approved mockups. Work outside a planned release is committed by a person. Nothing is merged before its checks are green. | `CLAUDE.md` "Epics run to release" |
| Each development rule is classified as enforced by a named gate or as a human step, and the list cannot drift from `CLAUDE.md`. | [Development Rules](development-rules.md); `TestEveryRuleIsClassified` ([`test/gates/claude_rules_test.go`](https://github.com/txn2/mcp-data-platform/blob/main/test/gates/claude_rules_test.go)) |

## Releases

| Claim | Evidence |
|---|---|
| The first release, v0.1.0, was tagged on 2026-01-21. There were 420 release tags by 2026-12-02. | `git tag`; [releases](https://github.com/txn2/mcp-data-platform/releases) |
| A final tag is refused while the most recent E2E Nightly on `main` failed, unless the tag's annotation gives a reason under `release-without-nightly:`. 10 of the 420 tags carried one. | [`scripts/release-tag.py`](https://github.com/txn2/mcp-data-platform/blob/main/scripts/release-tag.py); `git tag -l --format='%(contents)'` |
| Before a tag, `make verify-release` runs `make verify`, CodeQL, mutation testing, osv-scanner over every advisory, and a check that every acceptance file changed since the last tag has a passing recorded run. | `verify-release` and `acceptance-release-check` in the `Makefile` |
| Of the 316 issues labeled `bug` closed as completed between 2026-04-26 and 2026-12-01, half were closed within 7.5 hours of being opened; three quarters within 13 hours, nine in ten within 24. | `gh issue list --label bug --state closed`, time from opened to closed |

## Documentation

| Claim | Evidence |
|---|---|
| The documentation has more than 110 pages and more than 400,000 words (118 pages, 438,278 words on 2026-12-03). | [`docs/`](https://github.com/txn2/mcp-data-platform/tree/main/docs), counted by `make posture-check` |
| The docs state where the design stops as well as what it does: what the authorization model does not enforce, the API stability promise, and what each deployment shape leaves out. | [Authorization](../concepts/authorization.md), [API Stability](../library/stability.md), [Deployment Shapes](../server/deployment-shapes.md) |
| A test holds the public Go API to the surface the stability page promises. | `TestPublicSurfacePolicy` ([`test/structure/pkg_stability_policy_test.go`](https://github.com/txn2/mcp-data-platform/blob/main/test/structure/pkg_stability_policy_test.go)) |
| The benchmarks publish their method, carry Zenodo DOIs, and recompute every figure from committed raw data. | [`bench/README.md`](https://github.com/txn2/mcp-data-platform/blob/main/bench/README.md); [Knowledge-Layer Benchmark](benchmarks.md) |
| People and agents can get oriented from the repository alone. | [`CLAUDE.md`](https://github.com/txn2/mcp-data-platform/blob/main/CLAUDE.md), [`llms.txt`](https://mcp-data-platform.txn2.com/llms.txt), [`llms-full.txt`](https://mcp-data-platform.txn2.com/llms-full.txt) |

## Stewardship

Security reports are handled as [`SECURITY.md`](https://github.com/txn2/mcp-data-platform/blob/main/SECURITY.md) describes.
