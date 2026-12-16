# internal/unarchive/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/unarchive/`**: The members of a zip, gzip or gzipped tar as streams (#1879): format by magic bytes, zip-slip/encryption/method refusals, the resources.managed.extract limits (member, total, entries, ratio) checked before the first member where the format allows, and a two-block range-read cache so a zip is opened where it is stored. Knows nothing about where members go; resourcewrite.Extractor lands them

`List` (#3092) is the listing `fetch` answers for an archive held in memory: a zip from its central directory (nothing decompressed), an uncompressed tar, or a tar.gz read only up to `DefaultListBytes` (32 MiB) decompressed, with `StoppedEarly` when that bound or a broken part ended it. It names the first `DefaultListMembers` (200) and counts the rest. A gzip of one file is not listed. `Open` does not read an uncompressed tar, so `FormatTar` is listed and not extracted.
