# internal/textchunk/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/textchunk/`**: Cuts a text longer than an embedding provider's input into pieces that each fit, at the boundaries its kind has (a markdown heading, a Starlark definition), then blank lines, words and rune boundaries, so the whole text reaches the model (#1242, #2027). Shared by knowledge pages and managed scripts
