# internal/headless/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/headless/`**: The platform's client for the headless Chrome every thumbnail is drawn in (#1787): a hand-written DevTools-protocol client over one WebSocket, and Render, which draws one page in a fresh browser context behind a dead proxy, answers every request the page, its frames and its workers make (its own files in-process, a public URL through internal/egressguard), removes the socket constructors before any script runs, and screenshots it once the page reports itself drawn, at the place its address's fragment scrolled it to (#3034)
