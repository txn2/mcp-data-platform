# MCP Apps

MCP Apps provide interactive UI components that enhance tool results. Instead of raw JSON responses, users see sortable tables, charts and search rendered in the MCP host.

## How It Works

```mermaid
flowchart LR
    subgraph Host["MCP Host (Claude Desktop)"]
        TC[Tool Call<br/>trino_query] --> Server[MCP Server]
        Server --> Resource[UI Resource<br/>ui://query...]
        Resource --> iframe
        subgraph iframe[Interactive UI]
            Chart
            Table
            Search
        end
    end
```

1. User calls a tool (e.g., `trino_query`)
2. MCP server returns results with a UI resource reference
3. Host fetches the HTML app and renders it in an iframe
4. App receives tool results via `postMessage` and displays interactive UI

## Apps Calling Tools

An app can call tools itself, not just render the result that opened it. Those calls travel the same MCP transport as the agent's and meet the same gates, so when the session handle requirement is on, an app must call `platform_info` first and thread the `session_id` it returns on every subsequent call. Skipping the handshake produces a `SESSION_REQUIRED` refusal on the app's first data call.

`platform_info` itself is never gated, since it is the tool that mints the handle. See [Development](development.md#calling-tools-from-an-app) for the handshake, the expired-handle recovery path, and the response-correlation hazard on hosts that deliver results as notifications.

## Platform vs Apps

**MCP Data Platform provides:**

- MCP Apps infrastructure (resource serving, CSP, config injection)
- Protocol handling between host and apps
- Security controls (path traversal protection, sandboxing)

**You provide (for custom apps):**

- The actual HTML/JS/CSS apps
- Configuration mapping tools to apps

## Built-in App: platform-info

The platform ships with `platform-info` embedded in the binary. It registers automatically with zero configuration — no volume mounts, no `assets_path`, no `enabled: true` required.

`platform-info` renders a panel for the `platform_info` tool. It is written for
the person in the conversation: what they are connected to, as whom, and what
they can do next.

- The deployment's logo or name, with **Open portal**.
- The person's persona and its description. Somebody without a persona reads
  that the assistant cannot use anything for them yet, and whom to write to when
  `portal.support_contact` names somebody.
- **Needs your attention**: their failing automations, new comments on their assets
  and what was shared with them, each a link to its page in the portal. It is
  left out when nothing waits.
- **Try asking**: up to three questions. Pressing one puts it into the message
  box; where the program does not allow that, the question is copied.
- **What you can ask about**: the platform's description and the names of the
  connections the persona reaches.

![The platform-info app](../images/screenshots/light/app-platform-info-light.webp#only-light)![The platform-info app](../images/screenshots/dark/app-platform-info-dark.webp#only-dark)

**Instructions for the assistant** opens the standing guidance of the deployment, so
a person can read it:

![The platform-info app with what the assistant was told](../images/screenshots/light/app-platform-info-agent-instructions-light.webp#only-light)![The platform-info app with what the assistant was told](../images/screenshots/dark/app-platform-info-agent-instructions-dark.webp#only-dark)

The panel renders from the `platform_info` result, the mandatory first call of
every session, and asks the server for nothing else. The names of the
connections, the questions, the contact and the names of people travel in the
result's `_meta["mcp-data-platform/tile"]`. The MCP Apps contract gives `_meta`
to the app and keeps it out of the model's context, so none of it costs the
assistant anything.

### Branding and questions

Operators can inject custom branding and questions via config without touching any HTML:

```yaml
mcpapps:
  apps:
    platform-info:
      config:
        brand_name: "ACME Data Platform"
        brand_url: "https://data.acme.com"
        logo_svg: "<svg ...>"
        questions:
          - "Which stores sold most last week?"
          - "What does the column cust_id mean?"
```

All fields are optional. Without a logo the header shows the brand name, and without a brand name the server's name. `questions` takes the place of the ones the panel otherwise offers from the prompts of the caller's persona; the first three are shown. The panels above are captured with a `brand_name` set, which is where the header's title comes from.

`platform-info` is the only app built into the binary. An operator `mcpapps.apps.prompt-browser` entry configures nothing: startup logs a `deprecated_key` configuration warning and skips it. The prompt library is browsed on the portal's Prompts page, and an agent reaches prompts through `manage_prompt` (`use`, `list`).

## Example App: query-results

The repository includes a community example app at `apps/query-results/` that shows the rows of `trino_query` and `trino_execute`. It is not built into the binary — operators deploy it as a custom app by mounting the assets directory. See [Configuration](configuration.md) for details.

![The query-results example app](../images/screenshots/light/app-query-results-light.webp#only-light)![The query-results example app](../images/screenshots/dark/app-query-results-dark.webp#only-dark)

- The rows can be sorted by a column, searched when there are more than eight,
  and opened one at a time. Several rows with a number can be shown as a chart.
- Rows with the same name are added up only for a column that may be summed; the
  chart says when it added rows up or left some out.
- When the query found more rows than the answer holds, the panel says so and
  offers to save all of them as an asset.
- **The query** opens the SQL, when it ran, on which connection and how long it
  took. A query that failed shows its reason and its id.
- A whole number past 2^53 and an amount of more than 15 digits keep every
  digit, whether shown, sorted, added up or copied.
- Copying the rows needs `csp.clipboard_write: true` in some programs.

Both apps load nothing from another host, and follow the program's light or dark
look.

!!! warning "Replace a mounted copy"
    A deployment that mounts its own copy of `apps/query-results` or
    `apps/platform-info` replaces it with the one of the release it runs. The
    app no longer loads Chart.js: remove `chartCDN` and the entry for its host
    in `csp.resource_domains`. `defaultChartType` and `maxTableRows` are read by
    nothing.

## Next Steps

- [Configuration](configuration.md) - Enable MCP Apps and configure your apps
- [Development](development.md) - Create and test your own apps
