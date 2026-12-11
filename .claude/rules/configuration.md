---
paths:
  - "pkg/platform/config*.go"
  - "configs/**"
  - "docs/server/configuration.md"
---

Moved here verbatim from the root CLAUDE.md (#2957); it loads when the platform's configuration code or reference is read.

## Configuration Reference

Configuration is loaded from YAML with environment variable expansion (`${VAR_NAME}`).

### Server Configuration
```yaml
server:
  name: mcp-data-platform
  transport: stdio          # stdio, http
  address: ":8080"
```

### Authentication
```yaml
auth:
  oidc:
    enabled: true
    issuer: "https://auth.example.com/realms/platform"
    client_id: "mcp-data-platform"
    audience: "mcp-data-platform"
    role_claim_path: "realm_access.roles"
    role_prefix: "dp_"
  api_keys:
    enabled: true
    keys:
      - key: "${API_KEY_ADMIN}"
        name: "admin"
        roles: ["admin"]
```

### Personas
```yaml
personas:
  analyst:
    display_name: "Data Analyst"
    roles: ["analyst", "data_engineer"]
    tools:
      # Prefer "*" with a targeted deny. An enumerated allow-list silently
      # loses every tool a later upgrade adds, and it drops the tools others
      # depend on: the search-first gate refuses trino_query until "search" is
      # called, and "fetch" is the only tool that dereferences a search result's
      # reference. See docs/personas/overview.md#some-tools-are-a-unit.
      allow: ["*"]
      deny: ["*_delete_*"]
    connections:
      allow: ["*"]
    context:
      description_prefix: "You are helping a data analyst."
  admin:
    display_name: "Administrator"
    roles: ["admin"]
    tools:
      allow: ["*"]
    connections:
      allow: ["*"]
```

`PersonasConfig.Definitions` is an inline map (`pkg/platform/config.go`), so
persona names go directly under `personas:` — not under a `definitions:` key.
Connections are deny-by-default (`pkg/persona/filter.go`), so every persona
needs its own `connections:` block; `personas.default_persona` was removed and
a config that still sets it is refused at startup (`pkg/platform/config.go`).

### Export to Asset
```yaml
portal:
  export:
    enabled: true             # auto-enabled when portal + trino are configured
    max_rows: 100000          # hard row cap per export
    max_bytes: 104857600      # hard byte cap (100 MB)
    default_timeout: "5m"     # default query timeout
    max_timeout: "10m"        # maximum allowed timeout
```
