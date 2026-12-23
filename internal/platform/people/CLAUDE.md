# internal/platform/people/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/platform/people/`**: Who a signed-in address is (#2269, #2883): an alias resolved to its person, assigned personas as reserved roles added to what the identity provider sent, never in place of it, and only for a verified address (`presented`, the one rule, #3561), No access as no roles, an unverified address matching nothing; each replica holds the three small tables and reloads on people_changed and once a minute
