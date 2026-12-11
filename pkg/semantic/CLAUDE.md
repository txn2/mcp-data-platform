# pkg/semantic/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`pkg/semantic/`**: Semantic layer abstraction; the platform catalog implements it (internal/platform/catalogsemantic)

## Configuration: Semantic Layer

With a database, the platform catalog (`pkg/catalog`, `internal/platform/catalogstore`, `docs/server/catalog.md`) is the semantic provider and needs no `semantic:` block; `noop` turns the layer off. A configuration that still names DataHub starts (`pkg/platform/config_datahub.go`, #2124): the DataHub `toolkits.datahub` names is imported into the catalog after the first catalog scan, once (`internal/platform/catalogimport`, Admin > Catalog > Import), nothing else of DataHub runs, and the DataHub settings are accepted, strict parsing included, and logged as `deprecated_key`; the next release refuses them.
```yaml
semantic:
  provider: noop                   # Optional: turn the semantic layer off

enrichment:
  trino_semantic_enrichment: true
  unwrap_json: true                # Auto-unwrap single-row VARCHAR-of-JSON results (default: true)
  column_context_filtering: true   # Only enrich columns referenced in SQL (default: true)
  lineage_inheritance: true        # Issue #2130: columns borrow upstream curation along catalog lineage (default: true)
  semantic_fallback: false         # Issue #444: fall back to similarity search on a lookup miss (default: false)
  semantic_fallback_top_k: 1       # Suggested matches per miss (default: 1, clamped to [1,10])
```

## Core interface: SemanticMetadataProvider
```go
type Provider interface {
    Name() string
    GetTableContext(ctx context.Context, table TableIdentifier) (*TableContext, error)
    GetColumnContext(ctx context.Context, column ColumnIdentifier) (*ColumnContext, error)
    GetColumnsContext(ctx context.Context, table TableIdentifier) (map[string]*ColumnContext, error)
    GetLineage(ctx context.Context, table TableIdentifier, direction LineageDirection, maxDepth int) (*LineageInfo, error)
    GetGlossaryTerm(ctx context.Context, urn string) (*GlossaryTerm, error)
    SearchTables(ctx context.Context, filter SearchFilter) ([]TableSearchResult, error)
    Close() error
}
```
