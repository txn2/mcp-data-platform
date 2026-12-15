# internal/headless/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/headless/`**: The platform's client for the headless Chrome every thumbnail is drawn in (#1787): a hand-written DevTools-protocol client over one WebSocket, and Render, which draws one page in a fresh browser context behind a dead proxy, answers every request the page, its frames and its workers make (its own files in-process, a public URL through internal/egressguard), removes the socket constructors before any script runs, and screenshots it once the page reports itself drawn, at the place its address's fragment scrolled it to (#3034)

axe/ holds axe-core 4.14.1 (MPL-2.0, vendored minified with its licenses and SOURCE.md: version, npm integrity, upgrade steps) and reads its findings into a bounded report (#3076): Shot runs it after the picture in an isolated world of the main frame, so the page's CSP and scripts cannot stop or read it; selectors are bounded, control characters stripped and [value=...] parts removed. report.go also keeps a capture's loaded-files list (#3075), addresses shown as ListedURL shows them, tokens as "…".
