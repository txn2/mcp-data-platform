# internal/sqlrank/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/sqlrank/`**: One PostgreSQL statement ranking a candidate set the caller builds (#2500): every row its stored full-text column matches and every row whose blended semantic score reaches opranking.ScoreFloor, materialized and scored by exact distance (an HNSW scan filters after its nearest-neighbor step), paged with a count of all results. The portal's asset and collection searches rank through it
