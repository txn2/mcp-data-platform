---
paths:
  - "test/acceptance/**"
  - "scripts/acceptance*"
---

# Acceptance criteria

How "Criteria before code" and "Tests that can fail" in the root `CLAUDE.md` are carried out here. This loads when a file under `test/acceptance/` is read.

## Writing them

- One file per ticket, `test/acceptance/issue_<n>_test.go`, with a `func TestIssue<n>_...` for each criterion: a real MCP client against a running platform, calling the tool or route a user calls and asserting the ticket's own sentences ("a tool call produces an `audit_logs` row with a non-null `user_id`").
- They say what a person sees and does in the portal, or why there is nothing to see. `scripts/portal-surface-exempt.txt` holds the reason for a tool or setting that has no page by design.
- A parameter whose schema admits more than one JSON form is sent in each, as literal params, with one result asserted for all: `api_invoke_endpoint.body` takes an object and a string of JSON, and a file that sent only objects passed while clients failed (#1548). The file's `// Wire forms:` comment names the forms sent.
- Every tool the ticket registers is called. A tool with no criterion reached a release having never been called (#1277).
- Where the platform works with an upstream the deployments run (the api-test and mcp-test fixtures, SeaweedFS, Trino, Keycloak), the criterion uses that upstream, not a stand-in written for the test.

## Running them

- Start the stack (`make dev`; `make e2e-up` when Trino or S3 are involved), then `make acceptance ISSUE=<n>`. It writes `build/<n>/acceptance.md`, whose first line is the `// Wire forms:` comment (a missing one fails), and records the run at `build/<n>/acceptance.jsonl`.
- `make acceptance-check` fails unless every criterion of each changed file has a pass in that record: absent, skipped and failed are one verdict. It also fails when the change registers a tool no changed file calls, and warns when production Go changed with no acceptance file.
- When the upstream cannot be started, the pull request waits for it. Unit, integration and real-database coverage do not stand in for a criterion that did not run (#1663, #1675).
- Beside the new criteria run the older ones of every area the change can break: `make acceptance ACCEPTANCE_TICKETS=<n>,<n>`. Name them in the pull request. Of the 8 criteria that failed on #3719's pull request, 5 were in areas it touched and had not been run (#3726).
- The pull request's first run runs every criterion once. A later push runs what failed, what it changed and the tickets its commits name (`Affects: #2705`, or `Affects: none, <why>`). A criterion that fails by chance is run again alone, then fixed or deleted in the same pull request.
- `make verify-release` asks the same of every file changed since the last tag (`acceptance-release-check`). The whole suite runs in the E2E Nightly, and a tag needs that nightly green.

At start the platform compares each toolkit's `Tools()` with the tools its MCP server holds and refuses to start on a name it cannot serve, so a dependency wired too late is a failed start, not a tool that is listed and cannot be called.
