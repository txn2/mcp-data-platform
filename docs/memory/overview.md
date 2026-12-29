---
description: Persistent memory for agent and analyst sessions. Accumulates preferences, corrections, domain knowledge, and institutional facts across sessions kept for the person who wrote them, with automatic cross-enrichment.
---

# Memory Layer

## The Problem

Stateless LLMs treat each session as a clean slate. Without memory, agents repeat mistakes humans already corrected, re-attach context at token cost, and cannot maintain continuity over multi-step workflows. The existing knowledge capture tools record institutional knowledge, but lack per-analyst personalization, temporal reasoning, and automatic surfacing of relevant context.

## How It Works

The memory layer stores everything agents accumulate across sessions in a single `memory_records` table backed by PostgreSQL with pgvector for semantic search. A memory belongs to the **user** who created it. Its **persona** decides whose assistants also get it beside a table it is about.

```mermaid
flowchart TB
    subgraph "During AI Session"
        A[Agent discovers knowledge] --> B[memory_capture]
        C[User shares context] --> D[memory_capture]
    end

    subgraph "PostgreSQL + pgvector"
        B --> E[(memory_records)]
        D --> E
    end

    subgraph "Automatic"
        E --> F[Cross-enrichment middleware<br/>attaches memories to<br/>toolkit responses]
        E --> G[Staleness watcher<br/>flags stale memories]
    end

    subgraph "Explicit Recall"
        H[search] --> E
    end

    subgraph "Admin Curation"
        E --> I[apply_knowledge<br/>promotes to the catalog]
    end
```

### Memory Types

![Knowledge: the Memory tab](../images/screenshots/light/user-knowledge-memory-light.webp#only-light)![Knowledge: the Memory tab](../images/screenshots/dark/user-knowledge-memory-dark.webp#only-dark)

The portal lists what has been captured under **Knowledge > Memory**: a list that
is searched and filtered, each memory with its kind, its state and the tables it
is about. One opens to be confirmed, corrected or forgotten.

Memories are classified by LOCOMO dimension for structured retrieval:

| Dimension | Purpose | Examples |
|-----------|---------|----------|
| `knowledge` | Factual/institutional | "We have two distinct selling seasons", "Test stores 9001-9099 are training environments" |
| `event` | Temporal/episodic | "On March 15 the analyst ran a Q1 sales rollup filtering out test stores" |
| `entity` | Entity attributes | "The customer_id column contains PII", "This table was migrated from Oracle in 2024" |
| `relationship` | Links between entities | "acme_legacy_sales is deprecated in favor of elasticsearch.sales" |
| `preference` | User preferences | "This analyst prefers SQL over natural language queries" |

### Scoping

| Axis | Field | Purpose |
|------|-------|---------|
| **User** | `created_by` (email) | Ownership. Users can only update, forget and consolidate their own memories; an administrator changes anybody's, and the author stays the same. |
| **Persona** | `persona` | Whose assistants get it with a result. A memory about a table, that is in use and does not wait for a review, is given to the assistants of people with the same persona when a result of theirs names the table. Nobody but its author, and administrators, can list it. |

## Tools

### memory_capture

The one way to create a memory record. Routed by `type` (sink-class): `personal_preference` and `episodic_event` are live for the capturer immediately; `business_knowledge`, `schema_entity`, and `operational_rule` are recorded as pending insights reviewed via `apply_knowledge`. Its description says what is worth capturing (a definition, a convention, an official figure's method, who owns a dataset, a trap that cost a retry) and what is not (a column name just corrected in one's own query, or anything the table's schema already says) (#2814).

Capture is **recall-first**, and it never waits on the embedder. The record is stored and returned at once, and its embedding is queued as a background index job (#1987). A slow embedding provider used to hold `memory_capture` open for minutes after the write had committed, so the client timed out and retried a capture that had been stored. When the job writes the record's vector, the recall check runs against the caller's records. Superseded rows are excluded from matching (a dead predecessor must not absorb a new capture's supersede); stale rows remain matchable, since a restatement is exactly how a stale record gets corrected. Of two records at or above the supersede threshold (0.9), the **newer** supersedes the older, whichever of them is embedded first, so a newer capture supersedes every record it restates. When the capture names entities (`entity_urns`), only records sharing an entity can match, so knowledge about one table never supersedes knowledge about another. Records that are similar but below the supersede bar (0.75 to 0.9) are written to the new record's metadata as `similar_existing` (id and score), so the owner can decide whether to consolidate. The record's `recall_check` metadata reads `pending` until the check has run and `done` after. The capture response's `recall_check` field says `pending` when the check will run, or `unavailable` when there is no embedding provider, in which case captures simply append. `memory_manage update` works the same way: changed content is written at once and re-embedded in the background.

### memory_manage

Lifecycle operations for existing memory records. Opt-in per persona (requires `memory_*` in `tools.allow`). Its description, and a baseline instruction line when the caller may call it, say that a memory relied on that proved wrong or outdated is corrected with `update` or retired with `forget`, so the next session is not misled by it (#2814).

| Command | Purpose |
|---------|---------|
| `update` | Revise content, category, tags on a memory of your own. An administrator updates anybody's |
| `forget` | Soft-delete (archive) a memory of your own. An administrator archives anybody's |
| `list` | Your own memories, with filters. An administrator gets everybody's |
| `review_stale` | List memories flagged as stale by the lineage watcher: an administrator sees every one, anyone else the ones they created |
| `review_duplicates` | List the caller's high-similarity active memory pairs for consolidation review |
| `consolidate` | Supersede a duplicate record by the record kept (`id` = keep, `duplicate_id` = supersede), both of one person: you, or anybody for an administrator |

`review_duplicates` is the backstop for near-duplicates the capture-time recall gate missed (captures made before dedup existed, or pairs scoring below the auto-supersede threshold). It lists the caller's own active pairs at or above 0.75 cosine similarity, highest first: memory content is per-user, so the listing shares the ownership boundary `consolidate`/`update`/`forget` enforce, keeping every listed pair actionable. `consolidate` completes the loop, preserving the correction chain via `metadata.superseded_by` rather than discarding the duplicate; both records must belong to the caller, or to one other person when an administrator consolidates them, and the record kept must be active (so the only live copy of a fact can never be retired behind a dead record). Requires the database-backed memory store with vector search.

The listing is **summary-first and byte-bounded**: each pair returns ids, similarity `score`, `status`, timestamps, owner, and a bounded `content_preview` (first ~200 characters per side) rather than the two full records, and the response never exceeds the MCP output budget. Read a record in full with `fetch mcp:memory:<id>` or `memory_manage list` before consolidating; the consolidation decision needs the preview plus score, not the full metadata payload.

It is **not offset-paginated**. The candidate set is small and score-ordered, and it shrinks from the top as you consolidate (a consolidated duplicate goes inactive and drops out of the active-pair scan), so positional offset paging over that moving set would silently skip pairs. Instead, `review_duplicates` returns the current highest-similarity pairs (at most `limit`, default 20), and when the byte budget or the page limit hides lower-scored pairs it sets `more_pairs: true`. The pagination is the review loop itself: **consolidate the surfaced pairs and re-run**, which always re-presents the current top pairs until none remain.

### Recall (via search)

Reading memory back is served by the universal `search` tool, which federates memory alongside insights, the catalog, prompts, assets, API endpoints, and connections. Within the memory source it draws on several retrieval methods:

| Method | How | LOCOMO Dimension |
|--------|-----|-----------------|
| Entity lookup | Direct URN match | Single-hop recall |
| Semantic | Hybrid vector + lexical ranking via pgvector, with automatic lexical-only fallback when the embedder is unavailable | Open-domain recall |
| Lexical | Postgres full-text keyword match (no embedding call) | Exact-term recall |
| Graph | Catalog lineage traversal + entity lookup | Multi-hop reasoning |

#### Hybrid ranking

The `semantic` strategy fuses two signals per record: the embedding cosine similarity and a lexical full-text match flag, blended as `0.6 * semantic + 0.4 * lexical`. This mirrors the api-gateway ranking precedent and materially improves recall on identifier-heavy content (entity URNs, column names, error codes) where pure vector search underweights an exact token. The vector arm is backed by an `hnsw` ANN index on `memory_records.embedding`; the lexical arm by a GIN index on `to_tsvector('english', fts_name_words(content))`. `fts_name_words` adds the text again with `-`, `_`, `.`, `/` and `:` read as spaces, so an identifier such as `orders-2024` matches "orders 2024" as well as itself (#2230). The same reading applies to the names, titles, paths, file names, tags and categories every other surface's full-text search matches: resources, assets and collections, prompts, knowledge pages, managed scripts and catalog datasets.

#### Graceful degradation

When no embedding provider is configured (or it is down), `semantic` recall no longer errors. It falls back to lexical-only matching and labels the response so the degradation is not silent:

```json
{
  "strategy": "semantic",
  "ranking": "lexical",
  "degraded": true,
  "note": "embedding provider unavailable; results are lexical-only (exact-term matches), not semantic",
  "memories": [ ... ]
}
```

Lexical search also surfaces rows whose embedding is `NULL` (saved during an outage) that vector search would skip entirely. It matches a record holding any word of the query and ranks the records holding more of them first, where the hybrid arm matches a record holding every word (#2838); the same rule holds for every lexical-only search on the platform. Every recall response carries a `ranking` field (`hybrid`, `lexical`, `entity`, or `graph`).

## Embedding Backfill

Memory is a consumer of the shared index-jobs framework (`source_kind = memory`), the same backfill queue the api-catalog and tools corpora use. The synchronous embed on write is preserved (a just-saved memory stays immediately recallable), and a periodic reconciler converges the gaps it cannot cover off the request path:

- A memory saved while the embedder was down (`embedding IS NULL`) is re-embedded automatically once the provider returns, with no manual re-save.
- A provider model swap re-embeds rows stamped with the previous model (`embedding_model` differs from the current model).
- **Admin > Dashboard > Indexing** has memory as a kind of its own, with how many of its records are indexed.

The write path stamps `embedding_model` and `embedding_text_hash` (SHA-256 of the content) alongside each vector, so a healthy row is never flagged as a gap and the worker's text-hash dedup skips re-embedding unchanged content.

### memory_capture (knowledge sink-classes)

Writes memory records to `memory_records` with insight-specific metadata (suggested_actions, related_columns). Generates embeddings via Ollama when available.

Ownership is keyed on the user's **email** (`created_by`), the same key `memory_manage` uses and the one the portal scopes by, so a person's insights and memories share an owner and both appear under **Knowledge** in the portal. Insights captured before this was unified were keyed on the OIDC subject; the `000056_knowledge_owner_email_backfill` migration rewrites those rows to the email last seen for that subject in `audit_logs` (stashing the original in `metadata.legacy_created_by` so it is reversible). Rows with no audit mapping are left unchanged.

### apply_knowledge (existing, refactored)

Reads from `memory_records` via an adapter. Promotes curated memories into durable knowledge in the [platform catalog](../server/catalog.md) (descriptions, context documents, glossary terms, tags, structured properties).

## Cross-Enrichment

The existing bidirectional enrichment middleware automatically attaches relevant memories to toolkit responses. When a Trino query, a catalog read, or an S3 operation returns results naming catalog datasets, the middleware recalls memories linked to those entities and appends them as a `memory_context` content block.

No explicit recall call is needed for this; it happens transparently on every enriched tool response.

Each rendered record carries the canonical reference the agent fetches the full record by, in the namespace `fetch` actually resolves it from: `mcp:memory:<id>` for a memory, `mcp:insight:<id>` for a knowledge-dimension record. Because this push path is persona-scoped rather than caller-scoped, it delivers records that other people with the same persona wrote about the table,. A preference that names no table, an insight that waits for a review, and a record that is out of date, replaced or forgotten are never delivered to somebody else, and a record written without a persona goes only to people without one. It cannot know whose a record is, so only an *applied* insight is given a reference — `fetch` serves an insight to its capturer or, once applied, to everyone, and a record that fits neither case is delivered with no reference rather than one that answers not-found.

An insight entry additionally carries a `verifiable` block naming the table and connection one query would settle its claim against, whenever the entity it is about resolves through the query provider — see [Knowledge: delivered insights say when they are checkable](../knowledge/overview.md#delivered-insights-say-when-they-are-checkable).

## Staleness Detection

A background watcher periodically checks active memories against the catalog's state for the entities they name. When the catalog marks one of them as deprecated, the memory is flagged as `stale` with a reason that names the table; a catalog that does not answer flags nothing. In the portal its owner says **Confirm**, corrects it or forgets it, and is not asked again about the same table. Stale memories are excluded from default recall and surfaced via `memory_manage(command='review_stale')`: an administrator reviews every stale memory, and anyone else reviews the stale memories they created. Changing a memory (`update`, `forget`, `consolidate`) is its creator's, matched by email, and an administrator's; anyone else whose identity carries no email changes none, and `list` and `review_stale` tell them why instead of listing anything. A change is refused when the memory was changed or reviewed between reading and writing it, and `update` does not change an insight that is approved or applied, for an administrator either: the correction is captured as a new one, and reviewed as well.

## Changes by an Administrator

An administrator corrects, archives and consolidates a memory that another person wrote, with `memory_manage` or, for correcting and archiving, with the [admin API](../knowledge/admin-api.md#correct-a-memory-record) (#3703). An administrator is a caller under the admin persona.

- The memory stays its author's: `created_by` does not change, and the author can correct, forget or restore it afterwards.
- Who changed it and when is written with the change, in `metadata.admin_changed_by` and `metadata.admin_changed_at`. The author reads both on the memory's page in the portal. Neither can be set through `metadata`.
- Two memories of two different people are not consolidated, because whoever wrote the duplicate could not read the one that replaces it. Update the duplicate, or forget it.
- New text is found by its words at once, and by its meaning when it is embedded again in the background.
- A memory that is out of date stays marked so after an administrator corrects it, until its owner confirms it.

## Correction Chains

When a memory is updated or superseded, the correction chain is tracked in `metadata.superseded_by`. This supports temporal reasoning: "X was said, then corrected to Y" has a clean signal path through the memory graph.

## Relationship to Knowledge Capture

Memory is the universal store. An insight (captured via `memory_capture` with a reviewed sink-class) is a subtype of memory: one that may carry proposed catalog changes. But knowledge is broader than catalog mutations. Domain context like "we have two selling seasons" is institutional knowledge that does not map to a catalog tag or description update. The `apply_knowledge` tool is where differentiation happens: it reviews memories and promotes the appropriate ones into durable DataHub entities.

Because knowledge capture now lives in the memory toolkit (`memory_capture`), it requires the memory layer to be enabled. Memory defaults on when a database is configured; setting `memory.enabled: false` disables capture entirely.
