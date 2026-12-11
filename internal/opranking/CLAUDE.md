# internal/opranking/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/opranking/`**: The relevance arithmetic both operation-ranking kinds score with: the lexical AND filter, the hybrid blend and its weight, and where a ranked result stops being relevant. Holds no record type — a caller ranks Candidates carrying an opaque id — which is what keeps the OpenAPI operation and the GraphQL operation out of it
