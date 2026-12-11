# internal/secretscan/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/secretscan/`**: Credentials in text the platform is about to keep or send (#2820): credential shapes (PEM keys, bearer and provider tokens, JWTs, URL credentials, password assignments) and the deployment's own secret values as written and base64-, hex-, URL- and JSON-escaped; a finding names the field and kind, never the value
