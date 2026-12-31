# internal/pagewalk/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/pagewalk/`**: The api gateway's page walk behind `paginate` (#1535): pagination-signal detection, the address a walk moves (path+query, or the util fetch body url), the follow step, the Retry-After pause, and the loop over a Requester the gateway supplies. A next link is followed as it is written, its query in `Target.RawQuery` (#3728), and `Target.Ruled` is its path as a route rule reads it; a page parameter is moved where the caller wrote it, in the query of `path` or in `query_params`
