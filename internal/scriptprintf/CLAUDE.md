# internal/scriptprintf/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/scriptprintf/`**: A managed script's `%` and str.format as Python has them (#2048): printf flags, width, precision and `*`, the format-spec mini-language, and the syntax-tree rewrite scriptdialect.Formatting runs on every module a run compiles; CheckPercent/CheckFormat are what the authoring gates refuse a literal format string with
