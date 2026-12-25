---
description: What the Go module promises across minor releases. The supported import surface, the change policy for everything else under pkg/, how long a renamed configuration key keeps working, and what an upgrade from the last release is held to.
---

# API Stability

The module is published as `github.com/txn2/mcp-data-platform` at major version 1
with no `/vN` suffix. In Go semantics that promises compatibility across
everything importable. This page narrows that promise to a surface the project
can actually keep, and states the policy for everything outside it.

## Supported import surface

These packages are the intended integration points for building a custom server
on top of the platform. Breaking changes to their exported identifiers are made
only in a major release.

| Package | What you import it for |
|---------|------------------------|
| `pkg/platform` | The facade: construct, configure, and run the platform (options and lifecycle) |
| `pkg/toolkit` | Shared types every toolkit implements |
| `pkg/registry` | Register and manage toolkits |
| `pkg/semantic` | Semantic provider interface (swap the semantic layer) |
| `pkg/query` | Query execution provider interface (swap the query engine) |
| `pkg/middleware` | Request/response middleware contracts |
| `pkg/toolkits/*` | The toolkit adapters' exported config types (Trino, S3, and the others) |

## Everything else under `pkg/`

Other exported packages under `pkg/` are importable and you may build against
them, but they are implementation packages rather than a committed integration
surface. Their exported API may change in a minor release. When it does, the
change is called out in the release notes for that version, the same way a
breaking configuration change is (see below).

If you depend on one of these packages and want it promoted to the supported
surface, open an issue describing the use case. Pinning a specific version in
your `go.mod` is the reliable way to insulate a build from these changes.

The set is bounded rather than open-ended. A build gate
(`TestPublicSurfacePolicy`) fails when a package is added under `pkg/` that is
outside the table above and has a single first-party importer, since that shape
is an implementation seam rather than an integration point and belongs under
`internal/`. What remains under `pkg/` outside the supported table is a short,
justified list: reference implementations of the interfaces the supported
surface exposes — the Postgres stores and the Trino and S3 provider adapters you
pass to `platform.WithSessionStore`, `WithQueryProvider`, `WithStorageProvider`
and their siblings — plus `pkg/admin`, whose router you can mount on your own
server, and `pkg/database/migrate`, which carries the embedded schema
migrations you run against your own database.

## Facade-internal packages are not importable

The facade's private implementation seams (middleware assembly, field
encryption, the IAM resolver, session synchronization, the prompt and memory
layers, the background index consumers, MCP Apps support, and similar) live
under `internal/platform/`. The HTTP adapters the server mounts — the gateway
REST shim, the prompt attachment, version and mention endpoints, the portal
catalog API, the MCP transport auth gate, the persona access gate and the health
handlers — live under `internal/httpserver/`, and the portal's own seams under
`internal/portal/`: its domain types and store contracts, its PostgreSQL and
no-database stores, its authorization core, its feedback surface (threads,
activity, worklists, sign-off, validation), and its public-viewer templates,
rate limiter and share cache. Every name the portal's domain move touched is
aliased back in `pkg/portal`, so `portal.Asset`, `portal.Collection`,
`portal.User` and the store constructors are spelled exactly as before. Go's
`internal/` rule makes all of them unimportable from outside this module. They
were never a supported integration surface; the location now enforces that so
their evolution cannot break an external build.

What a connection kind does to reach an HTTP upstream is one of these seams:
`internal/upstreamauth` holds the outbound authenticator and every auth mode
(`none`, `bearer`, `api_key`, `basic`, `oauth`, `mtls`), the operator-owned
static headers and the header names a model may not claim, the connect and call
timeouts, the response read cap, and the TLS material the handshake presents.
It is shared rather than copied because a second HTTP-based connection kind
answers the same questions, and one copy is what keeps a fix to, say, the
token-fetch error scrubber from landing in one kind and not the other. The
generic readers that pull a typed value out of a stored connection's
`map[string]any` sit beside it in `internal/cfgmap`. The API gateway's own
names are aliased back, so `apigateway.Authenticator`,
`apigateway.NewAuthenticator`, `apigateway.ErrNeedsReauth` and the
`AuthMode*`, `CredentialPlacement*` and `OAuth2AuthStyle*` constants are
spelled exactly as before, and every configuration key and error message an
operator sees is unchanged.

If you were importing one of these while it still lived under `pkg/`, the
package moved but its API did not: the type and function names are unchanged,
and the functionality is reachable through the supported surface, which
assembles and mounts all of them. The move is called out in the release notes
for the version that introduces it. Open an issue if a specific one has no
equivalent for your use case.

## Configuration-file compatibility

A running deployment depends on its config file across upgrades, so a file the last release accepted starts this one.

- **Additive changes** (new optional keys, new default-on behavior behind a `*bool`) ship in minor releases and require no action.
- **A renamed or removed key is accepted for at least one more minor release.** The release that renames it still starts with the old key, uses its value where the new key has the same meaning, and logs a warning with `code=deprecated_key` naming the key and what to write instead. The same warning is counted in `config_validation_warnings_total{code="deprecated_key"}`, so a fleet can see which deployments still have it.
- **After that, a later minor release treats it as any unknown key**: ignored with an `unrecognized_keys` warning, or refused at startup under `config.strict: true`.

The release notes for the version that renames a key name the old key, the new key and what an unchanged file does.

`pkg/platform/testdata/config-keys.txt` lists every key the file accepts. `TestConfigKeys` fails when one disappears without a `retired` line, loads a file using each retired key and checks that it starts and says `deprecated_key`, and fails a key refused in the same minor release that retired it. The list covers the typed keys; what a connection's own settings under `toolkits` accept is checked by each toolkit.

## Upgrading from the last release

Every release is upgraded to from the final release before it, before it is published. `make upgrade-test` starts that release's image on an empty database, stores assets, a knowledge page, a memory, a persona, a script with a schedule and a connection with a secret, and then runs this version on the same database and config file. Everything stored has to read back, the schedule has to run, and the stored secret has to work without appearing in an answer, a log or, unencrypted, the database. The release workflow builds nothing when it fails.

### The database schema works for the release before it

A rolling upgrade runs both versions at once: the new one applies its migrations while replicas of the old one are still serving. So **a migration leaves the schema usable by the previous release**.

- **Expand first.** A release adds tables and columns. A new column is nullable or has a default, since the previous release does not write it.
- **Contract one release later.** A column, table or constraint the previous release reads or writes is dropped, renamed or made stricter only in a release after the one that stopped using it.

A migration also gives way to the calls of the previous release. A file that does not get a table within a tenth of a second is undone as a whole and begins again, for up to a minute, so that a call and a migration never wait for each other until PostgreSQL ends one of them. A file with `CREATE INDEX CONCURRENTLY` is not undone, so keep that statement in a file of its own.

`make upgrade-test` checks it by running both versions on one database: the previous release answers reads and writes without pause before, during and after the new one's migrations, and no call may fail. It covers the calls it makes; a migration that touches something else is held to the rule in review.

Going back to the previous release needs the backup taken before the upgrade, once the new version has removed something.

### What a release removes

Tools, their parameters and enumerated values, REST routes and configuration keys are compared with the last final release's. One that is gone, or a parameter that is newly required, fails the build unless `test/toolsurface/removed-surface.txt` names it with what replaces it. The "Removed" section of the release notes is written from that file. `make surface-check` compares the routes and configuration keys, and `make upgrade-test` the tools.
