# internal/scripthash/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/scripthash/`**: The `hash` module a script is given (#2049): md5/sha1/sha256/sha512, the HMACs, crc32 and fnv64, computed in Go; callable, so `hash(x)` stays Starlark's own
