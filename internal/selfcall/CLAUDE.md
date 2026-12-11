# internal/selfcall/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/selfcall/`**: A request to the platform's own HTTP API served in process for a caller the tool-call middleware authenticated (#2086): the platform-admin connection hands a saved script's token-less call to the assembled handler with the caller on the request context, which the admin and portal authenticators take as they take a token; also the late-bound Handler the server installs
