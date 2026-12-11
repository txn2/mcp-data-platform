# internal/standalone/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/standalone/`**: An HTML or JSX asset as one HTML file that opens offline (#2530): the served runtimes, declared images and fonts and files on other hosts inlined, a JSX asset compiled and bundled with esbuild against /portal/vendor/jsx/, a platform data read refused with the reasons; internal/httpserver/standalonehttp serves it at .../standalone beside the content routes, other hosts through an egress guard admitting no private address
