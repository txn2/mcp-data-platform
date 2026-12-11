# internal/runexclusive/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/runexclusive/`**: Whether a script's runs may overlap (#1986, #2209): the off/refuse/queue mode a script carries and the run queue reads, parsed from the mode's name or the boolean it once was; split from internal/runstate, which keeps the failure causes
