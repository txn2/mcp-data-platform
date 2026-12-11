# internal/pmtiles/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/pmtiles/`**: PMTiles version 3 read and write, and the extract of a bounding box and zoom range from a remote archive by range reads, streamed to any writer with its exact size known first (#2068). Its own copy rather than go-pmtiles, whose Extract reads through http.DefaultClient into a local file and whose one package imports the cloud SDKs
