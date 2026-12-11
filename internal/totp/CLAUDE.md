# internal/totp/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/totp/`**: The RFC 6238 one-time code an authenticator app shows (#2065): the seed and its parameters read from an otpauth://totp URI or a bare base32 seed, and the code for a period. A totp secret holds the seed; {{totp:<name>}} is filled with the code
