# CLAUDE.md

This file provides guidance to Claude Code when working with this project.

## Project Overview

**mcp-data-platform** is a semantic data platform MCP server that composes txn2 MCP libraries (mcp-trino, mcp-s3) with its own data catalog as the semantic layer. The key differentiator is **bidirectional cross-enrichment** where tool responses automatically include critical context from other services.

**Key Design Goals:**
- **Semantic-first**: All data access includes business context from the semantic layer
- **Composable**: Integrates multiple MCP toolkits (Trino, S3, gateways) with its own catalog into a unified platform
- **Secure**: OAuth 2.1 authentication, role-based personas, and comprehensive audit logging
- **Extensible**: Plugin-based toolkit registry with middleware chain architecture

## Where knowledge lives

This file holds the rules for every change. Everything else is scoped, and loads only when the work reaches it (#2957):

- **An area's own knowledge** (what a package does, its decisions, its incidents, its configuration): a `CLAUDE.md` in that directory, loaded when a file there is read with the Read tool. A shell read (`cat`, `grep`) does not load it, so read a file of the area before working in it.
- **Rules across directories**: `.claude/rules/*.md`, each with a `paths:` pattern: `acceptance.md` (rule 6 in full), `configuration.md` (the configuration reference).
- **Procedures**: `.claude/skills/verify/` (how the verify gate and the CI gates work).
- **Architecture, cross-enrichment and the middleware chain**: `pkg/middleware/CLAUDE.md`; the core interfaces beside each.

New text goes there, never here: `TestRootClaudeMdStaysScoped` fails when this file passes 20,000 bytes, and `TestClaudeMdCoversPkgDirectories` when a `pkg/` directory has no `CLAUDE.md` of its own.

`pkg/` is the public API (`docs/library/stability.md`), `internal/` the implementation, `ui/` the portal, `test/` the gate suites.

## CRITICAL - Factual Integrity (No Confabulation)

AI-generated prose (PR descriptions, commit messages, reviews, explanations) is held to the same verification standard as code. Unverified claims are as unacceptable as untested code.

1. **Never assert facts you haven't verified.** Before stating that a file contains X, a config is missing Y, or a system behaves in way Z — READ the file, CHECK the config, VERIFY the behavior. If you haven't looked, say "I haven't verified this" or say nothing.

2. **Every claim must be evidence-linked.** PR descriptions, commit messages, and work summaries may only include claims that are either: (a) directly visible in the diff, or (b) verified by reading a specific file (cite file:line). No exceptions.

3. **Never pad or embellish.** If you made two fixes, describe two fixes. Do not invent a third to make the work look more complete. Do not present hypotheses as confirmed diagnoses.

4. **Uncertainty must be explicit.** Use "I believe," "possibly," or "I haven't verified" when uncertain. Never upgrade a guess to a fact.

5. **When reviewing, verify claims against evidence.** Treat PR descriptions and commit messages as claims to be fact-checked, not trusted context.

6. **Omission over fabrication.** A gap stated honestly is better than a fabricated answer stated confidently. When in doubt, leave it out.

## CRITICAL - Security Design Before Code

v1.152.1 shipped a webhook auth mode that stored the secret it verified in every event (#2353), and the review that followed found eight more places a secret reached somewhere it should not (#2355-#2362). Every test was green each time. Tests check what a feature does; none of them asks where a secret goes. That question is answered at design time, written down, and then tested.

1. **Threat model first.** Any change that touches untrusted input, a credential or secret, authorization, encryption, or what is stored, logged, served or indexed starts with a threat model written in chat, before the first edit, so it can change the design. It answers:
   - the trust boundaries the change crosses, and who is on each side;
   - every secret the change receives, holds or derives, and every sink it could reach (database rows, object storage, the spool, logs, audit rows, the call catalog, the search and embedding index, script runs and recordings, API responses, error text, span attributes, metric labels), and why it does not reach each one;
   - what an unauthenticated caller, a caller with a weaker persona, and a caller who can write to a table the feature reads can make it do;
   - every documented promise the change must keep (write-only secrets, redaction on read, encryption at rest), checked against the docs, not memory.
2. **Every "never" is a criterion.** Each sink the threat model rules out becomes an acceptance criterion that searches that sink, through the real surface, for the secret (as written, base64, hex, URL- and JSON-escaped). A criterion that only checks the feature works does not count.
3. **A separate security review before `make verify`.** After the correctness review, review the diff again as an attacker holding the threat model: what can be read that should not be, what can be opened that was sealed for something else, what an error repeats. A finding a scanner, a reviewer or another agent reports after the PR is recorded as a miss of this review.
4. **No tag while a security finding is open.** An issue that reports a secret reaching a sink, an authorization bypass, or a decryption oracle carries the `security` label, and while any such issue is open `scripts/release-tag.py check` refuses every tag, candidate or final, in the release workflow and in `make release-tag-check` (#2550).
5. **One list per rule.** What is encrypted at rest, redacted when a connection is read and redacted in the config export all read the encryption layer's key sets (`pkg/platform/fieldcrypt`), and `TestSanitizeParametersCoversEveryEncryptedKey` fails when the audit sanitizer would store one of those keys' values. A second hand-kept copy is how `session_token` was described as encrypted and stored in clear (#2359).

## Code Standards

Which rule a gate enforces, and which is a human step, is listed in `docs/reference/development-rules.md`. `TestEveryRuleIsClassified` (`test/gates/claude_rules_test.go`) fails when this file gains a numbered rule or a CRITICAL section the table does not list, when a row names a gate that no longer exists, and on a rule classified as neither (#2550).

1. **Idiomatic Go**: All code must follow idiomatic Go patterns and conventions. Use `gofmt`, follow Effective Go guidelines, and adhere to Go Code Review Comments.

2. **Test Coverage**: Project must maintain ≥82% total unit test coverage (`COVERAGE_MIN` in the Makefile, matched by `codecov.yml` and the CI workflow). Build mocks where necessary to achieve this. Use table-driven tests where appropriate.
   - **New code must have >80% coverage**: Run `go test -coverprofile=coverage.out ./...` and verify new/modified functions meet the threshold
   - Use `go tool cover -func=coverage.out | grep <function_name>` to check specific functions
   - Framework callbacks (e.g., MCP handlers that require client connections) may be excluded if the actual logic is extracted and tested separately

3. **Testing Definition**: When asked to "test" or "testing" the code, this means running `make verify`, which executes the full CI-equivalent suite:

   How each step works, what it catches and the incident behind it, the diff-scoped and cached steps, and what runs outside it (CodeQL, mutation, fuzzing, allocation benchmarks): the `verify` skill, `.claude/skills/verify/SKILL.md`. Read it before running or debugging the gate.

   - All checks must pass locally before considering code "tested"

   **A GHAS finding is a review comment, not a failing check.** `gh pr checks` showed CodeQL `pass` on #1427 while `go/log-injection` was open against the diff. After every push, read `gh api repos/<owner>/<repo>/pulls/<n>/comments` and look for `github-advanced-security[bot]`; a green check list does not mean Advanced Security is clean.

   Sanitize every value that reaches a log sink with `internal/logsan.SanitizeForLog` — including `err.Error()`, since a wrapped error carries whatever caller-supplied names the layers below put in it.

4. **CRITICAL - Coverage Verification Before Completion**: Before declaring ANY implementation task complete:
   - Run `go test -coverprofile=coverage.out ./...` (note: `./...` not `./pkg/...` — covers `cmd/` too)
   - The gate is `make patch-coverage`: the lines a change touches must be ≥80% covered, as Codecov's patch check requires in CI
   - Per function is a human step on top of it: for every new function or method, run `go tool cover -func=coverage.out | grep <function_name>`, and add tests to any below 80% (or at 0.0%) before declaring done, since a well-covered change can still carry one untested function

5. **CRITICAL - Integration Tests for Cross-Component Behavior**: Unit tests are NOT sufficient for features that span multiple components (middleware chains, provider pipelines, context propagation). Before declaring such work complete:
   - **Write an integration test that exercises the real assembled system**, not just individual functions with hand-crafted inputs
   - For middleware: wire up the actual `mcp.Server` with all middleware via `AddReceivingMiddleware`, send a real request, and assert the end-to-end result (e.g., audit store received a complete event with non-empty fields)
   - For context propagation: verify that values set by one component are actually readable by downstream components through the real call chain
   - For provider enrichment: verify that cross-service enrichment actually produces enriched output, not just that the enrichment function works in isolation
   - **A unit test that passes because it manually constructs the correct input does NOT prove the system works.** The integration test must prove that component A's output actually reaches component B through the real wiring.
   - If you cannot write a full integration test (e.g., requires external services), document exactly what manual verification steps the human should perform before release, with expected outputs

6. **CRITICAL - Acceptance Criteria Before Implementation**: Before writing code for any feature or fix:
   - State the specific, observable acceptance criteria (e.g., "a tool call produces an audit_logs row with non-null user_id, duration_ms, and tool_name")
   - Write the test assertions FIRST, then implement the code to make them pass
   - The acceptance criteria must test the actual user-visible behavior, not internal implementation details
   - **The criteria state what a person sees and does in the portal, or why there is nothing to see (#2560).** A tool or setting that only an agent can reach is a feature a person cannot find, check or change; `make portal-surface-check` warns when a change registers a tool or adds a config section with no `ui/src` change, and `scripts/portal-surface-exempt.txt` holds the written reason for each that has none by design.
   - If you find yourself testing that "function X returns Y when given Z" but never testing that "Z actually arrives from the real system," the test is incomplete
   - **CRITICAL - The criteria are then executed through the real surface, locally, before `make verify`.** Write them as `test/acceptance/issue_<n>_test.go`: a real MCP client against a running platform, calling the tool or route a user calls, asserting the ticket's acceptance sentences.
   - **CRITICAL - The acceptance test sends every JSON form the schema admits.** MCP is JSON-RPC: `tools/call` params are JSON, and a parameter whose schema is untyped or `any` accepts more than one form (`api_invoke_endpoint.body` takes an object and a string of JSON).
   - **CRITICAL - A criterion that did not run blocks the PR.** It is not a paragraph in the transcript.
   - **CRITICAL - Every tool a ticket registers has a criterion that calls it through the real client.** #1277 registered three tools and closed with criteria for two, which is how `graphql_export` reached a release having never been called.
   - The whole rule, with every incident and how each check reads the diff, is in `.claude/rules/acceptance.md`, loaded when a file under `test/acceptance/` is read; read it before writing or recording a criterion.

7. **Epics Run to Release**: A person decides what an epic builds: its tickets, the answers to the agent's questions and the approved mockups, all given before the work starts. From there the agent takes the epic to release without stopping for anyone: `make verify` passes; it commits, pushes and opens the pull request; it fixes and pushes until CI is green; it merges on a clean CI, the one merge rule it never overrides; it tags the epic's version from main, writes the release notes and rolls the release out to the first deployment. Work outside an epic is committed by a person.

8. **Go Report Card**: The project MUST always maintain 100% across all categories on [Go Report Card](https://goreportcard.com/). This includes:
   - **gofmt**: All code must be formatted with `gofmt`
   - **go vet**: No issues from `go vet`
   - **gocyclo**: All functions must have cyclomatic complexity ≤10
   - **golint**: No lint issues
   - **ineffassign**: No ineffectual assignments
   - **license**: Valid license file present
   - **misspell**: No spelling errors in comments/strings

9. **Diagrams**: Use Mermaid for all diagrams. Never use ASCII art. `TestDocsDrawDiagramsInMermaid` (`test/gates/claude_rules_test.go`) fails on a box drawn in characters in a tracked Markdown file.

10. **Pinned Dependencies**: All external dependencies must be pinned to specific versions with SHA digests for reproducibility and security:
    - Docker base images: `alpine:3.21@sha256:...`
    - Compose service images: `trinodb/trino:453@sha256:...`
    - GitHub Actions: `actions/checkout@<40-hex commit>`
    - Go modules are pinned via `go.sum`
    - `TestDependenciesArePinnedByDigest` (`test/gates/claude_rules_test.go`) fails on an action, a Dockerfile `FROM` (other than `scratch`) or a compose image without one

11. **Documentation Updates**: When modifying documentation in `docs/`, also update the LLM-readable files:
    - `docs/llms.txt` - Index of documentation with brief descriptions
    - `docs/llms-full.txt` - Full documentation content for AI consumption
    These files follow the [llmstxt.org](https://llmstxt.org/) specification.

12. **CRITICAL - Documentation Completeness**: `make doc-check` warns when documentation-worthy changes (new packages, config changes, new toolkits, new CLI flags, new Makefile targets, new migrations) are present but `README.md`, `docs/`, `docs/llms.txt`, and `docs/llms-full.txt` were not updated. While this is a soft warning for human developers, **it is a blocking requirement for AI agents**: if `make doc-check` emits a WARNING, you MUST update the relevant documentation before declaring the task complete.

## Building and Running

```bash
# Build
go build -o mcp-data-platform ./cmd/mcp-data-platform

# Run with stdio transport (default)
./mcp-data-platform

# Run with config file
./mcp-data-platform --config configs/platform.yaml

# Run with HTTP transport (serves both SSE and Streamable HTTP)
./mcp-data-platform --transport http --address :8080
```

## Key Dependencies

- `github.com/modelcontextprotocol/go-sdk` - Official MCP SDK for Go (same as txn2 MCP ecosystem)
- `github.com/txn2/mcp-trino` - Trino MCP toolkit
- `github.com/txn2/mcp-s3` - S3 MCP toolkit
- `golang.org/x/crypto` - Cryptographic utilities (bcrypt for OAuth)
- `gopkg.in/yaml.v3` - YAML configuration parsing

## MCP Protocol Middleware

**IMPORTANT**: `AddReceivingMiddleware` wraps the current handler — each call makes the new middleware the **outermost** layer. The LAST middleware added runs FIRST. In `finalizeSetup()`, middleware is added innermost-first: The order and why each layer sits where it does: `pkg/middleware/CLAUDE.md`.

## Testing

```bash
# Run all tests with race detection
go test -race ./...

# Run linter
golangci-lint run ./...

# Run security scan
gosec ./...

# Run specific package tests
go test -race ./pkg/platform/...

# Run dead code analysis (informational)
make dead-code

# Run mutation testing (informational)
make mutate
```

## AI Verification Requirements

When AI (Claude Code or similar) contributes code, the following additional checks apply:

1. **No Tautological Tests**: Tests must verify behavior, not struct field assignment. A test that sets `x.Field = "value"` then asserts `x.Field == "value"` tests the Go compiler, not the application. Delete such tests on sight.

2. **Integration Tests for Multi-Component Features**: Unit tests alone are insufficient for features that span middleware chains, provider pipelines, or context propagation. Require an integration test that wires up the real assembled system (e.g., `mcp.Server` + `AddReceivingMiddleware` + in-memory transport + real `CallTool`).

3. **Mutation Survival Review**: After adding tests, run `make mutate` on the affected packages. Surviving mutants in security-critical paths (auth, audit, encryption) must be addressed with targeted tests. Informational mutants in logging or formatting may be deferred.

4. **Dead Code Audit**: `make verify` prints deadcode's report (`make dead-code`) and does not fail on it. Reading it is a human step: functions reported as dead are deleted or moved to test files, and public API functions may be false positives (library exports), ignored with justification.

5. **No Vaporware**: Every database migration table must have corresponding DML (INSERT/SELECT/UPDATE/DELETE) in non-test Go source code. Every Go package under `pkg/` must be imported by at least one non-test file. Every interface with a noop implementation must also have a real (non-noop) implementation. These invariants are enforced by three tests:
   - `TestMigrationTablesHaveConsumers` (`pkg/database/migrate/`) — no orphaned migration tables
   - `TestNoDeadPackages` (`test/structure/verify_test.go`) — no unimported packages
   - `TestNoopOnlyInterfaces` (`test/structure/verify_test.go`) — no interfaces where the only implementation is a noop

   Do not create migrations, packages, or interfaces "for future use" — code that isn't wired into the running application is dead code regardless of whether it has its own unit tests.

   The Noop Loophole, why a noop implementation passes every other gate: `test/structure/CLAUDE.md`.

6. **Dependency-First Verification**: Before implementing features that depend on external system capabilities (writing to DataHub, calling a third-party API, etc.), VERIFY that the dependency actually supports the required operations. If the upstream library lacks the needed functionality, that gap must be surfaced IMMEDIATELY — do not build scaffolding (handlers, stores, migrations, admin APIs) around a capability that doesn't exist. The correct order is:
   1. Verify the external dependency supports the required operations
   2. Implement or extend the client for those operations
   3. Build the feature on top of the working client

   Building top-down from handlers to stores to admin APIs while leaving the actual external integration as a noop is **prohibited**. If the external system can't do what the feature requires, stop and report the gap instead of building theater around it.
