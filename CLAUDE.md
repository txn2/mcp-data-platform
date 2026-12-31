# CLAUDE.md

Guidance for Claude Code in this repository.

**mcp-data-platform** is an MCP server that composes the txn2 MCP libraries (mcp-trino, mcp-s3) with its own data catalog as the semantic layer. Its distinguishing feature is **bidirectional cross-enrichment**: an answer from one service carries the context the others hold. It is semantic-first, composable, secure (OAuth 2.1, personas, audit) and extensible through a toolkit registry and a middleware chain.

## The hard line

Never release a known bug or a security failure. Everything below is judgment: think about the change in front of you, and use these to notice what you would otherwise miss.

## Principles

### Think

1. **Look for the failure first**: Before anything slow or hard to undo, ask what in this change could make it fail, and check that first by the quickest means. A migration or a removed option means the upgrade test (`make upgrade-test`) runs before the push.
2. **Follow what depends on it**: When behavior changes, find what relied on the old behavior: older acceptance tests, the portal, the docs, the built-in knowledge pages, records already stored, the other replica, the previous release.
3. **State what you verified**: Prose is held to the standard of code. Say what you read or ran, mark a guess as a guess, and leave out what you do not know. A description under review is a claim to check.
4. **Find the cause**: A failure without an explanation is not fixed, and a rerun that passes explains nothing. Fix the general rule in one place, not the reported case.
5. **Confirm the dependency**: Check that an upstream can do what the feature needs before building on it. If it cannot, say so then.

### Build

6. **Start from the person**: Name who uses this and for what, state what they will see, and trace that use through every surface. A feature has its place in the portal, or a written reason why there is nothing to see. A mockup is the portal's own page on made-up data, approved as pictures in `ui/e2e/approved/`; CI fails a page that differs from its picture (`docs/reference/development-rules.md`).
7. **Criteria before code**: Write the observable outcomes first, as `test/acceptance/issue_<n>_test.go`, and run them through the real client against a running platform. A criterion that did not run has not passed, and every tool a change registers is called by one. `.claude/rules/acceptance.md` has the details.
8. **Tests that can fail**: A test checks behavior through the wiring that ships, with real inputs and every form the schema admits. It does not depend on timing or order, and does not restate the code.
9. **Trace every secret**: For anything touching untrusted input, credentials, authorization, encryption, or what is stored, logged or served, write the threat model before the first edit: who is on each side of each boundary, every place a secret could land, and why it does not. Each "never" becomes a criterion that searches that place.
10. **One list per rule**: What is encrypted, redacted and sanitized reads one set of keys (`pkg/platform/fieldcrypt`). A second hand-kept copy drifts.
11. **Read it as an attacker**: After the correctness review, review the diff again looking for what can be read, opened or repeated that should not be.
12. **Nothing for later**: No package, table, interface or placeholder that the running application does not use. A noop is not an implementation.
13. **Idiomatic and simple Go**: Effective Go, small functions, one implementation of shared behavior. Fix a lint finding rather than suppress it.
14. **Sanitize what is logged**: A value that reaches a log goes through `internal/logsan.SanitizeForLog`, error text included.

### Finish

15. **Test what changed and what it reaches**: As each piece is written, name what it could break and run the older acceptance criteria of those areas with the new ones (`make acceptance ACCEPTANCE_TICKETS=<n>,<n>`). Before the push, `make pre-push` and one `make codeql`. CI then runs everything once; a push after a failed run runs what failed, what changed and the tickets its commit names (`Affects: #2705`). `docs/reference/development-rules.md` has the flow, the `verify` skill each step.
16. **A warning is a question**: A soft warning from a gate (docs, acceptance, portal surface, state readers) is answered before the work is called done.
17. **Cover the change**: New code is tested as it is written. The coverage gates are a floor, and a function nothing exercises is found by reading the report.
18. **Keep the docs true**: A change to behavior updates the docs that describe it, `docs/llms.txt` and `docs/llms-full.txt` with them. Diagrams are Mermaid.
19. **Pin what comes from outside**: Actions, images and tools are pinned by version and digest or commit.
20. **No tag over a security finding**: An open issue labeled `security` holds every tag. A code scanning alert is a review comment, not a failing check, so read the pull request's comments after each push.
21. **Epics run to release**: The maintainer decides an epic's tickets, questions and mockups at the start. From there it goes to release without stopping: verify, pull request, green CI, merge, tag, notes, rollout. Only a clean CI is merged. Outside an epic, a person commits.

## Where knowledge lives

- **An area's own knowledge**: a `CLAUDE.md` in that directory, loaded when a file there is read with the Read tool (a shell read does not load it). Read a file of the area before working in it.
- **Rules across directories**: `.claude/rules/*.md`, each with a `paths:` pattern.
- **Procedures**: `.claude/skills/verify/`.
- **Architecture and the middleware chain**: `pkg/middleware/CLAUDE.md`.
- **What each gate checks**: `docs/reference/development-rules.md`.

New knowledge goes there, not here. `pkg/` is the public API (`docs/library/stability.md`), `internal/` the implementation, `ui/` the portal, `test/` the gate suites.

## Commands

```bash
go build -o mcp-data-platform ./cmd/mcp-data-platform
./mcp-data-platform --config configs/platform.yaml      # stdio
./mcp-data-platform --transport http --address :8080    # SSE and Streamable HTTP
make dev                                                # local stack with the portal
make acceptance ISSUE=<n>                               # a ticket's criteria, against the stack
make lint                                               # the lint gate
make acceptance ACCEPTANCE_TICKETS=<n>,<n>              # the older criteria a change can affect
make pre-push                                           # before a push: the checks CI lacks, and the affected tests
make verify                                             # everything CI runs, on this machine
make upgrade-test                                       # the last release's data on this build
```

`AddReceivingMiddleware` makes each new layer the outermost, so the last one added runs first.
