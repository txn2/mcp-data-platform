# internal/botcheck/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/botcheck/`**: The named bot checks a bot_check endpoint picks from (#2173, #2259): the platform's proof-of-work challenge (signed with a key derived from the browser-session signing key, bound to one endpoint and one check, difficulty rising with the endpoint's recent rate), Cloudflare Turnstile and hCaptcha verified server side with a stored secret, the used-answer table every replica refuses a replay from, the `bot_checks` table (a check an endpoint names cannot be deleted) and the browser solver script
