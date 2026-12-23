import { http, HttpResponse } from "msw";
import type { GraphQLSchemaInfo } from "@/api/admin/hooks";
import type {
  ConnectionInstance,
  EnrichmentRule,
  EnrichmentRuleBody,
  DryRunRequest,
  DryRunResponse,
} from "@/api/admin/types";
import {
  mockConnectionInstances,
  mockConnectionsOAuthHealth,
  mockConnectionOAuthStatus,
  mockConnectionAuthEvents,
  mockGatewayConnectionStatus,
  mockGraphQLSchemaState,
  mockAppDBMigrations,
} from "../data/connections";
import { mockShippingConnections } from "../data/secrets";
import { waitingSecrets } from "./secrets";

// ADMIN_BASE mirrors handlers.ts. These handlers only cover the
// connection endpoints that are currently UNHANDLED there:
//   GET    /connection-instances                      (list)
//   GET    /connection-instances/:kind/:name          (detail)
//   PUT    /connection-instances/:kind/:name          (set)
//   DELETE /connection-instances/:kind/:name          (delete)
//   GET    /connections/oauth-health                  (bulk badge health)
//   GET    /connections/:kind/:name/oauth-status       (status card)
//   GET    /connections/:kind/:name/auth-events        (history timeline)
//   POST   /connections/:kind/:name/oauth-start
//   POST   /connections/:kind/:name/reacquire-oauth
//   POST   /connections/:kind/:name/register-oauth
//   GET    /connection-instances/graphql/:name/schema   (schema state)
//   POST   /connection-instances/graphql/:name/refresh-schema
//   GET    /connection-instances/appdb/:name/migrations   (migrations, #2404)
//   POST   /connection-instances/appdb/:name/migrations/plan
//   GET    /gateway/connections/:name/status
//   POST   /connection-instances/:kind/:name/test         (unified test)
//   POST   /gateway/connections/:name/test
//   POST   /gateway/connections/:name/refresh
//   POST   /gateway/connections/:name/reacquire-oauth
//   POST   /gateway/connections/:connection/enrichment-rules            (create)
//   PUT    /gateway/connections/:connection/enrichment-rules/:id        (update)
//   DELETE /gateway/connections/:connection/enrichment-rules/:id        (delete)
//   POST   /gateway/connections/:connection/enrichment-rules/:id/dry-run
//
// The GET list endpoints /connections and /connection-instances/effective, and
// GET /gateway/connections/:connection/enrichment-rules, are already handled in
// handlers.ts and are intentionally NOT duplicated here.
const ADMIN_BASE = "/api/v1/admin";

function findInstance(kind: string, name: string): ConnectionInstance | undefined {
  return mockConnectionInstances.find((c) => c.kind === kind && c.name === name);
}

// What the page has saved since it loaded, so a save reads back as the server's
// does: in the effective list the editor opens from, and in the OAuth status.
const savedConfigs = new Map<string, Record<string, unknown>>();

export function withSavedConfigs<T extends { kind: string; name: string }>(list: T[]): T[] {
  return list.map((c) => {
    const config = savedConfigs.get(`${c.kind}/${c.name}`);
    return config ? { ...c, config } : c;
  });
}

// registrationRefused answers a save the platform could not register for: a
// server under vendor.example.com registers nobody, as the server says it (#3249).
function registrationRefused(config: Record<string, unknown>) {
  const endpoint = String(config["endpoint"] ?? "");
  if (config["oauth_registration"] !== "automatic" || !URL.canParse(endpoint)) return null;
  const { hostname } = new URL(endpoint);
  if (!hostname.endsWith("vendor.example.com")) return null;
  return HttpResponse.json(
    {
      type: "urn:mcp-data-platform:problem:registration-not-offered",
      title: "Bad Request",
      status: 400,
      detail: `${hostname} offers no client registration and does not accept a client metadata document. Register the platform with the vendor, choose Client id and secret, and enter what they give you.`,
    },
    { status: 400 },
  );
}

export const connectionInstanceHandlers = [
  // --- Connection instances (DB-managed) ---
  http.get(`${ADMIN_BASE}/connection-instances`, () =>
    HttpResponse.json(mockConnectionInstances),
  ),

  http.get(`${ADMIN_BASE}/connection-instances/:kind/:name`, ({ params }) => {
    const kind = String(params["kind"]);
    const name = decodeURIComponent(String(params["name"]));
    const instance = findInstance(kind, name);
    if (!instance) return new HttpResponse(null, { status: 404 });
    return HttpResponse.json(instance);
  }),

  http.put(
    `${ADMIN_BASE}/connection-instances/:kind/:name`,
    async ({ params, request }) => {
      const kind = String(params["kind"]);
      const name = decodeURIComponent(String(params["name"]));
      const body = (await request.json().catch(() => ({}))) as {
        config?: Record<string, unknown>;
        description?: string;
      };
      const refused = registrationRefused(body.config ?? {});
      if (refused) return refused;
      const existing = findInstance(kind, name);
      const saved: ConnectionInstance = {
        kind,
        name,
        config: body.config ?? {},
        description: body.description ?? "",
        created_by: existing?.created_by ?? "admin@acme.example.com",
        updated_at: new Date().toISOString(),
      };
      savedConfigs.set(`${kind}/${name}`, saved.config);
      return HttpResponse.json(saved);
    },
  ),

  http.delete(`${ADMIN_BASE}/connection-instances/:kind/:name`, () =>
    new HttpResponse(null, { status: 204 }),
  ),

  // --- Application database migrations (#2404) ---
  http.get(
    `${ADMIN_BASE}/connection-instances/appdb/:name/migrations`,
    ({ params }) => {
      const report = mockAppDBMigrations[decodeURIComponent(String(params["name"]))];
      if (!report) return new HttpResponse(null, { status: 404 });
      return HttpResponse.json(report);
    },
  ),

  // The plan of the fixture's one pending migration, which adds a column. A
  // schema no application holds is refused as the server refuses it (#2539).
  http.post(
    `${ADMIN_BASE}/connection-instances/appdb/:name/migrations/plan`,
    ({ params, request }) => {
      const report = mockAppDBMigrations[decodeURIComponent(String(params["name"]))];
      if (!report) return new HttpResponse(null, { status: 404 });
      const schema = new URL(request.url).searchParams.get("schema") ?? report.schema;
      if ((report.unheld_schemas ?? []).some((u) => u.schema === schema)) {
        const detail =
          `appdb: schema "${schema}" on connection "${report.connection}" belongs to no application, and a schema's ` +
          "migrations are added, planned and applied only inside the application that holds it. Add it first: " +
          `manage_application add_part with your application, kind "schema" and part_id "${report.connection}/${schema}". ` +
          "Then add its migrations here and release the application.";
        return HttpResponse.json({ status: 400, detail }, { status: 400 });
      }
      const pending = report.migrations.filter((m) => m.state === "pending").map((m) => m.version);
      return HttpResponse.json({
        migrations: pending,
        changed: pending.length ? ["public.orders", "public.orders.note"] : [],
        locks: pending.length ? [{ relation: "public.orders", mode: "AccessExclusiveLock" }] : [],
        unplanned: [],
      });
    },
  ),

  // --- GraphQL connection schemas ---
  // The state a graphql connection's Schema card reads. Both fixtures carry an
  // error: one holds a schema whose last re-read the endpoint refused, the
  // other holds none at all.
  http.get(
    `${ADMIN_BASE}/connection-instances/graphql/:name/schema`,
    ({ params }) => {
      const name = decodeURIComponent(String(params["name"]));
      const info = mockGraphQLSchemaState[name];
      if (!info) return new HttpResponse(null, { status: 404 });
      return HttpResponse.json(info);
    },
  ),

  // One route, both ways a schema arrives, as the real one works: an empty
  // body re-reads the endpoint, and a body is the schema itself. Neither
  // fixture's endpoint answers introspection, so a re-read is the upstream's
  // refusal, recorded beside whatever the connection holds and answered as
  // that state with a 200 (#1704); a pasted schema is accepted and becomes
  // what the connection holds, with nothing beside it.
  http.post(
    `${ADMIN_BASE}/connection-instances/graphql/:name/refresh-schema`,
    async ({ params, request }) => {
      const name = decodeURIComponent(String(params["name"]));
      const info = mockGraphQLSchemaState[name];
      if (!info) return new HttpResponse(null, { status: 404 });
      const body = (await request.text().catch(() => "")).trim();
      if (body === "") {
        const refused: GraphQLSchemaInfo = {
          ...info,
          error: info.error ?? "graphql: the endpoint refused the introspection query",
        };
        mockGraphQLSchemaState[name] = refused;
        return HttpResponse.json(refused);
      }
      const applied: GraphQLSchemaInfo = {
        connection: name,
        schema_hash: `a1b2c3d4e5f6${String(body.length).padStart(4, "0")}`,
        source: "upload",
        fetched_at: new Date().toISOString(),
        // The operation count is the schema's root fields; the fixture counts
        // the SDL's root-level field lines rather than parsing it.
        operation_count: Math.max(1, (body.match(/^\s{2}\w+\(/gm) ?? []).length),
      };
      mockGraphQLSchemaState[name] = applied;
      return HttpResponse.json(applied);
    },
  ),

  // --- Unified OAuth (any connection kind) ---
  http.get(`${ADMIN_BASE}/connections/oauth-health`, () =>
    HttpResponse.json(mockConnectionsOAuthHealth),
  ),

  http.get(
    `${ADMIN_BASE}/connections/:kind/:name/oauth-status`,
    ({ params }) => {
      const kind = String(params["kind"]);
      const name = decodeURIComponent(String(params["name"]));
      const status = mockConnectionOAuthStatus[`${kind}/${name}`];
      if (status) {
        const off = savedConfigs.get(`${kind}/${name}`)?.["oauth_pkce"] === false;
        return HttpResponse.json(off ? { ...status, pkce_off: true } : status);
      }
      // Not an OAuth connection: report unconfigured so the card hides itself.
      return HttpResponse.json({
        configured: false,
        token_acquired: false,
        has_refresh_token: false,
      });
    },
  ),

  http.get(
    `${ADMIN_BASE}/connections/:kind/:name/auth-events`,
    ({ params }) => {
      const kind = String(params["kind"]);
      const name = decodeURIComponent(String(params["name"]));
      return HttpResponse.json(mockConnectionAuthEvents[`${kind}/${name}`] ?? []);
    },
  ),

  http.post(
    `${ADMIN_BASE}/connections/:kind/:name/oauth-start`,
    ({ params }) => {
      const kind = String(params["kind"]);
      const name = decodeURIComponent(String(params["name"]));
      const state = `mock-state-${kind}-${name}-${Date.now()}`;
      return HttpResponse.json({
        authorization_url: `https://auth.acme.example.com/oauth2/authorize?client_id=${kind}-${name}&state=${state}`,
        state,
        redirect_uri: `${window.location.origin}/api/v1/admin/connections/${kind}/${name}/oauth-callback`,
        expires_at: new Date(Date.now() + 10 * 60 * 1000).toISOString(),
      });
    },
  ),

  // A new client: the sign-in goes with the old one.
  http.post(
    `${ADMIN_BASE}/connections/:kind/:name/register-oauth`,
    ({ params }) => {
      const key = `${String(params["kind"])}/${decodeURIComponent(String(params["name"]))}`;
      const status = mockConnectionOAuthStatus[key];
      if (!status?.registration) {
        return HttpResponse.json(
          { status: 409, detail: "this connection's client id and secret were entered by hand, so there is no registration to repeat" },
          { status: 409 },
        );
      }
      const registration = {
        ...status.registration,
        client_id: `c_${Date.now().toString(16).slice(-8)}`,
        registered_at: new Date().toISOString(),
        registered_by: "admin@acme.example.com",
        needs_registration: false,
      };
      mockConnectionOAuthStatus[key] = {
        configured: true,
        token_acquired: false,
        has_refresh_token: false,
        needs_reauth: true,
        token_url: status.token_url,
        scope: status.scope,
        registration,
      };
      return HttpResponse.json(registration);
    },
  ),

  http.post(
    `${ADMIN_BASE}/connections/:kind/:name/reacquire-oauth`,
    () => new HttpResponse(null, { status: 204 }),
  ),

  // --- Gateway (mcp) runtime status + lifecycle ---
  http.get(`${ADMIN_BASE}/gateway/connections/:name/status`, ({ params }) => {
    const name = decodeURIComponent(String(params["name"]));
    const status = mockGatewayConnectionStatus[name];
    if (status) return HttpResponse.json(status);
    return HttpResponse.json({
      name,
      healthy: false,
      auth_mode: "none",
      tools: [],
    });
  }),

  // The unified connection test. A connection named so the fixture can show
  // the failing half answers 503 with the upstream's own words, which is the
  // state the panel exists to render.
  http.post(`${ADMIN_BASE}/connection-instances/:kind/:name/test`, ({ params }) => {
    const kind = String(params["kind"]);
    const name = decodeURIComponent(String(params["name"]));
    const shipping = mockShippingConnections(waitingSecrets()).find((c) => c.kind === kind && c.name === name);
    if (shipping?.waiting_for?.length) {
      const error = `Not tested: ${shipping.waiting_for[0]} has no value yet`;
      return HttpResponse.json({ kind, name, ok: false, error }, { status: 503 });
    }
    if (!shipping && !findInstance(kind, name)) {
      return HttpResponse.json(
        {
          kind,
          name,
          ok: false,
          detail: `connection "${name}" could not be opened`,
          error: `no ${kind} connection named ${name} is served by this process`,
        },
        { status: 503 },
      );
    }
    return HttpResponse.json({
      kind,
      name,
      ok: true,
      detail: "the query engine answered SELECT 1",
    });
  }),

  http.post(`${ADMIN_BASE}/gateway/connections/:name/test`, ({ params }) => {
    const name = decodeURIComponent(String(params["name"]));
    const status = mockGatewayConnectionStatus[name];
    const tools = status?.tools ?? ["probe_tool_a", "probe_tool_b"];
    return HttpResponse.json({
      healthy: true,
      tools: tools.map((t) => ({
        name: t,
        local_name: `${name}_${t}`,
        description: `Proxied ${t} from ${name}.`,
      })),
    });
  }),

  http.post(`${ADMIN_BASE}/gateway/connections/:name/refresh`, ({ params }) => {
    const name = decodeURIComponent(String(params["name"]));
    const status = mockGatewayConnectionStatus[name];
    return HttpResponse.json({
      healthy: true,
      tools: status?.tools ?? [],
    });
  }),

  http.post(
    `${ADMIN_BASE}/gateway/connections/:name/reacquire-oauth`,
    ({ params }) => {
      const name = decodeURIComponent(String(params["name"]));
      const status = mockGatewayConnectionStatus[name];
      if (status) return HttpResponse.json(status);
      return HttpResponse.json({
        name,
        healthy: true,
        auth_mode: "oauth",
        tools: [],
      });
    },
  ),

  // --- Enrichment-rule mutations (GET is handled in handlers.ts) ---
  http.post(
    `${ADMIN_BASE}/gateway/connections/:connection/enrichment-rules`,
    async ({ params, request }) => {
      const connection = decodeURIComponent(String(params["connection"]));
      const body = (await request.json().catch(() => ({}))) as EnrichmentRuleBody;
      const nowIso = new Date().toISOString();
      const rule: EnrichmentRule = {
        id: `enr-${connection}-${Date.now()}`,
        connection_name: connection,
        tool_name: body.tool_name,
        when_predicate: body.when_predicate,
        enrich_action: body.enrich_action,
        merge_strategy: body.merge_strategy,
        description: body.description,
        enabled: body.enabled,
        created_by: "admin@acme.example.com",
        created_at: nowIso,
        updated_at: nowIso,
      };
      return HttpResponse.json(rule, { status: 201 });
    },
  ),

  http.put(
    `${ADMIN_BASE}/gateway/connections/:connection/enrichment-rules/:id`,
    async ({ params, request }) => {
      const connection = decodeURIComponent(String(params["connection"]));
      const id = String(params["id"]);
      const body = (await request.json().catch(() => ({}))) as EnrichmentRuleBody;
      const rule: EnrichmentRule = {
        id,
        connection_name: connection,
        tool_name: body.tool_name,
        when_predicate: body.when_predicate,
        enrich_action: body.enrich_action,
        merge_strategy: body.merge_strategy,
        description: body.description,
        enabled: body.enabled,
        created_by: "admin@acme.example.com",
        created_at: "2025-01-08T14:22:00Z",
        updated_at: new Date().toISOString(),
      };
      return HttpResponse.json(rule);
    },
  ),

  http.delete(
    `${ADMIN_BASE}/gateway/connections/:connection/enrichment-rules/:id`,
    () => new HttpResponse(null, { status: 204 }),
  ),

  http.post(
    `${ADMIN_BASE}/gateway/connections/:connection/enrichment-rules/:id/dry-run`,
    async ({ params, request }) => {
      const id = String(params["id"]);
      const body = (await request.json().catch(() => ({}))) as DryRunRequest;
      const response: DryRunResponse = {
        // Echo the caller's sample response with an enrichment appended so the
        // preview shows a plausible merged result.
        response: {
          ...(typeof body.response === "object" && body.response !== null
            ? (body.response as Record<string, unknown>)
            : { input: body.response }),
          semantic: {
            source: "catalog",
            owners: ["data-platform@acme.example.com"],
            glossary_terms: ["CustomerAccount"],
          },
        },
        warnings: [],
        fired: [
          {
            rule_id: id,
            source: "catalog",
            op: "get_dataset",
            duration_ms: 34,
          },
        ],
      };
      return HttpResponse.json(response);
    },
  ),
];
