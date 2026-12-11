# internal/platform/thumbworker/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

## Configuration: Thumbnails

The platform draws every asset, resource and collection tile itself, in a headless Chrome (`chromedp/headless-shell`, pinned by digest) that runs as a second container in the platform's pod (#1787). Enabled by default (`*bool`); the default renderer address is the container beside it, so a deployment sets nothing.

```yaml
thumbnails:
  enabled: false                        # opt out; stored tiles keep serving
  renderer_url: "http://127.0.0.1:9222" # default
```

The platform dials the renderer and answers every request a page makes (its own routes in-process, public URLs through `internal/egressguard`); the renderer is never given an address to call. With no renderer answering, tiles keep their content-type icons. A document that cannot be drawn is recorded (`thumbnail_failure`) and held until it changes or its owner clears the tile. Every claim charges an attempt (`thumbnail_attempts`); an attempt that does not finish (renderer gone mid-render, stored file unreadable) holds the row back with backoff and, at `max_attempts`, records it as not drawable (#1868). Pages load with their animation timeline stopped and are settled before capture. `concurrency`, `render_timeout`, `batch`, `lease`, `poll`, `max_attempts` and `retry_backoff` pace the worker. `max_source_bytes` (default 1 MB) and `large_source_bytes` (default 32 MB, PDF/CSV/TSV) bound the document a tile is drawn from; a file past its bound is never claimed and every asset and resource read reports `thumbnail_skipped: "over_source_limit"` with `thumbnail_source_limit` (#2072). `make dev` runs the renderer as the `renderer` service in `dev/docker-compose.yml`.
