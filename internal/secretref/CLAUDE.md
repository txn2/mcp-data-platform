# internal/secretref/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/secretref/`**: A stored secret's `{{secret:<name>}}` placeholder (#2051): filling a request's path, headers, query and body at send time, and the Redactor (and the http.RoundTripper over every api connection client) that replaces the values from whatever comes back

A value is filled into a path by `FillPath` and into the query written after one by `FillQuery` (#3728), percent-encoded for the place. The Redactor records every spelling a value is sent in, the route rules' one included.
