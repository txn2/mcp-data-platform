# internal/exportstream/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/exportstream/`**: The streaming plumbing api_export's page walk writes through: the JSON array written item by item into the pipe a storage upload reads, and the reader that bounds that upload (extracted from pkg/toolkits/apigateway for its size budget, #2057)
