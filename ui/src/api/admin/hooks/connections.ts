import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { apiFetch, apiFetchRaw } from "../client";
import type { ConnectionInstance, ConnectionTestResult } from "../types";
import { REFETCH_INTERVAL } from "./shared";

// ---------------------------------------------------------------------------
// Connection Instances (DB-managed)
// ---------------------------------------------------------------------------

export function useConnectionInstances() {
  return useQuery({
    queryKey: ["connection-instances"],
    queryFn: () => apiFetch<ConnectionInstance[]>("/connection-instances"),
  });
}

export function useConnectionInstance(kind: string, name: string) {
  return useQuery({
    queryKey: ["connection-instances", kind, name],
    queryFn: () => apiFetch<ConnectionInstance>(`/connection-instances/${kind}/${name}`),
    enabled: !!kind && !!name,
  });
}

// useConnectionKindKeys is the keys a kind's config takes, from its schema
// (#3248); undefined until it is read, and for a kind with no schema.
export function useConnectionKindKeys(kind: string) {
  return useQuery({
    queryKey: ["connection-kinds", kind],
    queryFn: async () => {
      const doc = await apiFetch<{ config_schema?: { properties?: Record<string, unknown> } }>(`/connection-kinds/${kind}`);
      return Object.keys(doc.config_schema?.properties ?? {});
    },
    enabled: !!kind,
    staleTime: Infinity,
  });
}

export function useSetConnectionInstance() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ kind, name, ...body }: { kind: string; name: string; config: Record<string, unknown>; description?: string }) =>
      // A save answers with warnings beside the connection, such as an api
      // connection saved with no catalog (#2271); the Connections list and
      // the connection's page show the same state from the effective list.
      apiFetch<ConnectionInstance & { warnings?: string[] }>(`/connection-instances/${kind}/${name}`, {
        method: "PUT",
        body: JSON.stringify(body),
      }),
    onSuccess: (_saved, { kind, name }) => {
      void qc.invalidateQueries({ queryKey: ["connection-instances"] });
      void qc.invalidateQueries({ queryKey: ["connections"] });
      // The status card reports what the save just changed (PKCE, the scope,
      // the token URL), not what it said before.
      void qc.invalidateQueries({ queryKey: ["connection-oauth-status", kind, name] });
      void qc.invalidateQueries({ queryKey: ["connection-auth-events", kind, name] });
    },
  });
}

export function useDeleteConnectionInstance() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ kind, name }: { kind: string; name: string }) =>
      apiFetchRaw(`/connection-instances/${kind}/${name}`, { method: "DELETE" }).then((res) => {
        if (!res.ok) throw new Error("Failed to delete");
      }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["connection-instances"] });
      void qc.invalidateQueries({ queryKey: ["connections"] });
    },
  });
}

// useTestConnectionInstance opens a stored connection and reports whether its
// upstream answered.
//
// It reads the body on both outcomes rather than letting a failure throw: a
// connection that did not answer replies 503 carrying the reason, and that
// reason is the entire point of the button. The gateway kind keeps its own
// richer test, which can also probe a config that has not been saved yet.
export function useTestConnectionInstance() {
  return useMutation({
    mutationFn: async ({ kind, name }: { kind: string; name: string }) => {
      const res = await apiFetchRaw(`/connection-instances/${kind}/${name}/test`, { method: "POST" });
      const body = (await res.json().catch(() => ({}))) as Partial<ConnectionTestResult> & { detail?: string };
      if (res.status !== 200 && res.status !== 503) {
        throw new Error(body.detail ?? `Test failed with status ${res.status}`);
      }
      return { kind, name, ok: body.ok === true, detail: body.detail, error: body.error } as ConnectionTestResult;
    },
  });
}

// ---------------------------------------------------------------------------
// Gateway-specific endpoints (test/refresh + enrichment rules)
// ---------------------------------------------------------------------------

export function useTestGatewayConnection() {
  return useMutation({
    mutationFn: ({ name, config }: { name: string; config: Record<string, unknown> }) =>
      apiFetch<import("../types").GatewayTestResponse>(
        `/gateway/connections/${name}/test`,
        { method: "POST", body: JSON.stringify({ config }) },
      ),
  });
}

export function useRefreshGatewayConnection() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (name: string) =>
      apiFetch<import("../types").GatewayRefreshResponse>(
        `/gateway/connections/${name}/refresh`,
        { method: "POST" },
      ),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["connections"] });
      void qc.invalidateQueries({ queryKey: ["tools"] });
    },
  });
}

export function useGatewayConnectionStatus(name: string, enabled = true) {
  return useQuery({
    queryKey: ["gateway-status", name],
    queryFn: () =>
      apiFetch<import("../types").GatewayConnectionStatus>(
        `/gateway/connections/${name}/status`,
      ),
    enabled: enabled && !!name,
    refetchInterval: REFETCH_INTERVAL,
  });
}

export function useReacquireGatewayOAuth() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (name: string) =>
      apiFetch<import("../types").GatewayConnectionStatus>(
        `/gateway/connections/${name}/reacquire-oauth`,
        { method: "POST" },
      ),
    onSuccess: (_, name) => {
      void qc.invalidateQueries({ queryKey: ["gateway-status", name] });
    },
  });
}

// useStartConnectionOAuth kicks off the authorization_code flow for
// the given kind ("mcp", "api", future kinds). The backend dispatches
// on the kind path parameter to the corresponding OAuthKindHandler.
// Replaces the prior per-kind useStartGatewayOAuth /
// useStartAPIGatewayOAuth hooks that targeted divergent routes against
// divergent token stores — every kind now shares one
// /connections/{kind}/{name}/oauth-start route backed by the unified
// connoauth.Store.
export function useStartConnectionOAuth(kind: string) {
  return useMutation({
    mutationFn: ({ name, returnURL }: { name: string; returnURL?: string }) =>
      apiFetch<import("../types").GatewayOAuthStartResponse>(
        `/connections/${kind}/${name}/oauth-start`,
        {
          method: "POST",
          body: JSON.stringify({ return_url: returnURL ?? "" }),
        },
      ),
  });
}

// useStartGatewayOAuth is the MCP-kind specialization of
// useStartConnectionOAuth. Kept as a named export so the existing MCP
// gateway form callsite is unchanged through this refactor.
export function useStartGatewayOAuth() {
  return useStartConnectionOAuth("mcp");
}

// useStartAPIGatewayOAuth is the API-kind specialization of
// useStartConnectionOAuth. Kept as a named export so the existing
// HTTP API gateway form callsite is unchanged through this refactor.
export function useStartAPIGatewayOAuth() {
  return useStartConnectionOAuth("api");
}

// useConnectionsOAuthHealth polls the bulk OAuth-health endpoint on
// a 10-second cadence. Returns one row per connection with the bits
// the connection-list view needs to render a per-row badge without
// fanning out N per-row /oauth-status calls. Polling interval
// matches useConnectionOAuthStatus so a long-stale failure surface
// is bounded the same way the per-connection card is.
export function useConnectionsOAuthHealth() {
  return useQuery({
    queryKey: ["connections-oauth-health"],
    queryFn: () =>
      apiFetch<import("../types").ConnectionsOAuthHealthResponse>(
        `/connections/oauth-health`,
      ),
    refetchInterval: 10000,
  });
}

// useConnectionOAuthStatus returns the unified OAuth status snapshot
// for ANY connection kind. Renders the status card in both the MCP
// gateway and HTTP API gateway connection views.
export function useConnectionOAuthStatus(kind: string, name: string, enabled = true) {
  return useQuery({
    queryKey: ["connection-oauth-status", kind, name],
    queryFn: () =>
      apiFetch<import("../types").ConnectionOAuthStatus>(
        `/connections/${kind}/${name}/oauth-status`,
      ),
    enabled: enabled && !!kind && !!name,
    refetchInterval: 10000,
  });
}

// useConnectionAuthEvents returns the most recent 30 OAuth-lifecycle
// events for the given connection. Powers the History panel under the
// OAuth status card so operators can see why a token vanished without
// reading pod logs.
export function useConnectionAuthEvents(kind: string, name: string, enabled = true) {
  return useQuery({
    queryKey: ["connection-auth-events", kind, name],
    queryFn: () =>
      apiFetch<import("../types").ConnectionAuthEvent[]>(
        `/connections/${kind}/${name}/auth-events`,
      ),
    enabled: enabled && !!kind && !!name,
    refetchInterval: 30000,
  });
}

// useRegisterConnectionClient registers a new client for an mcp connection the
// platform registered itself for (#3249). The one it had and the sign-in are
// deleted, so everything that reports the connection is read again.
export function useRegisterConnectionClient() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ kind, name }: { kind: string; name: string }) =>
      apiFetch<import("../types").ClientRegistration>(
        `/connections/${kind}/${name}/register-oauth`,
        { method: "POST" },
      ),
    onSuccess: (_r, { kind, name }) => {
      for (const queryKey of [
        ["connection-oauth-status", kind, name],
        ["connection-auth-events", kind, name],
        ["connections-oauth-health"],
        ["connection-instances"],
        ["connections"],
      ]) {
        void qc.invalidateQueries({ queryKey });
      }
    },
  });
}

// useReacquireConnectionOAuth forces a refresh-token exchange for ANY
// connection kind. Useful from the admin status card to verify the
// persisted refresh token still works against the IdP.
export function useReacquireConnectionOAuth() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ kind, name }: { kind: string; name: string }) =>
      apiFetch<void>(`/connections/${kind}/${name}/reacquire-oauth`, {
        method: "POST",
      }),
    onSuccess: (_, { kind, name }) => {
      void qc.invalidateQueries({
        queryKey: ["connection-oauth-status", kind, name],
      });
    },
  });
}

export function useEnrichmentRules(connection: string, enabled = true) {
  return useQuery({
    queryKey: ["enrichment-rules", connection],
    queryFn: () =>
      apiFetch<import("../types").EnrichmentRule[]>(
        `/gateway/connections/${connection}/enrichment-rules`,
      ),
    enabled: enabled && !!connection,
  });
}

export function useCreateEnrichmentRule(connection: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: import("../types").EnrichmentRuleBody) =>
      apiFetch<import("../types").EnrichmentRule>(
        `/gateway/connections/${connection}/enrichment-rules`,
        { method: "POST", body: JSON.stringify(body) },
      ),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["enrichment-rules", connection] });
    },
  });
}

export function useUpdateEnrichmentRule(connection: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, ...body }: { id: string } & import("../types").EnrichmentRuleBody) =>
      apiFetch<import("../types").EnrichmentRule>(
        `/gateway/connections/${connection}/enrichment-rules/${id}`,
        { method: "PUT", body: JSON.stringify(body) },
      ),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["enrichment-rules", connection] });
    },
  });
}

export function useDeleteEnrichmentRule(connection: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) =>
      apiFetchRaw(`/gateway/connections/${connection}/enrichment-rules/${id}`, {
        method: "DELETE",
      }).then((res) => {
        if (!res.ok) throw new Error("Failed to delete enrichment rule");
      }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["enrichment-rules", connection] });
    },
  });
}

export function useDryRunEnrichmentRule(connection: string) {
  return useMutation({
    mutationFn: ({ id, body }: { id: string; body: import("../types").DryRunRequest }) =>
      apiFetch<import("../types").DryRunResponse>(
        `/gateway/connections/${connection}/enrichment-rules/${id}/dry-run`,
        { method: "POST", body: JSON.stringify(body) },
      ),
  });
}

// ---------------------------------------------------------------------------
// GraphQL connection schemas (kind=graphql)
// ---------------------------------------------------------------------------

// GraphQLSchemaInfo is what the platform holds for one graphql connection:
// which schema version, where it came from, when it was read, how many
// operations it exposes, and — when it holds none — why.
export interface GraphQLSchemaInfo {
  connection: string;
  schema_hash?: string;
  source?: string;
  fetched_at?: string;
  operation_count: number;
  error?: string;
}

export function useGraphQLSchema(name: string, enabled: boolean) {
  return useQuery({
    queryKey: ["graphql-schema", name],
    queryFn: () =>
      apiFetch<GraphQLSchemaInfo>(`/connection-instances/graphql/${name}/schema`),
    enabled: enabled && !!name,
  });
}

// useRefreshGraphQLSchema re-reads a connection's schema. With no schema
// argument the platform reads it from the endpoint by introspection; with one,
// the text is taken as the schema itself (SDL or a saved introspection
// result), which is the path for an endpoint that disables introspection.
//
// The route answers with the state it left, including a re-read the endpoint
// refused (200 with `error` filled, #1704), so that state is written to the
// schema query at once: the card compares the button's outcome with what the
// connection records, and the two must be the same answer.
export function useRefreshGraphQLSchema(name: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (schema?: string) =>
      apiFetch<GraphQLSchemaInfo>(
        `/connection-instances/graphql/${name}/refresh-schema`,
        {
          method: "POST",
          headers: { "Content-Type": "text/plain" },
          body: schema ?? "",
        },
      ),
    onSuccess: (info) => {
      qc.setQueryData(["graphql-schema", name], info);
      void qc.invalidateQueries({ queryKey: ["graphql-schema", name] });
      void qc.invalidateQueries({ queryKey: ["connections"] });
    },
  });
}

// ---------------------------------------------------------------------------
// Application database migrations (kind=appdb, #2404)
// ---------------------------------------------------------------------------

// AppDBMigration is one migration the platform keeps for a connection's
// schema, with where it stands in the target's ledger: applied, pending, or
// drift when the ledger and the platform disagree.
export interface AppDBMigration {
  connection: string;
  schema: string;
  version: number;
  name: string;
  up: string;
  down?: string;
  transactional: boolean;
  checksum: string;
  author?: string;
  created_at: string;
  updated_at: string;
  state: "applied" | "pending" | "drift";
  applied_at?: string;
  applied_by?: string;
}

// AppDBMigrationEvent is one entry of the migrations' history.
export interface AppDBMigrationEvent {
  connection: string;
  schema: string;
  version: number;
  event: "added" | "edited" | "applied" | "reverted" | "failed";
  actor?: string;
  checksum?: string;
  duration_ms: number;
  detail?: string;
  at: string;
}

export interface AppDBMigrationReport {
  connection: string;
  schema: string;
  ledger: string;
  current_version: number;
  migrations: AppDBMigration[];
  drift: { version: number; reason: string }[];
  events: AppDBMigrationEvent[];
  /** The application holding the schema, "" for none (#2539). */
  application?: string;
  /**
   * Every schema of the connection with migrations that no application holds,
   * whose migrations are refused until one does; add_part is the one call
   * that adds it.
   */
  unheld_schemas?: AppDBUnheldSchema[];
}

/** A schema with migrations that no application holds (#2539). */
export interface AppDBUnheldSchema {
  schema: string;
  add_part: string;
}

// AppDBMigrationPlan is what applying the pending migrations would do, from a
// run of them in a transaction that was rolled back.
export interface AppDBMigrationPlan {
  migrations: number[];
  changed: string[];
  locks: { relation: string; mode: string }[];
  unplanned: number[];
}

export function useAppDBMigrations(name: string, schema: string, enabled: boolean) {
  return useQuery({
    queryKey: ["appdb-migrations", name, schema],
    queryFn: () =>
      apiFetch<AppDBMigrationReport>(
        `/connection-instances/appdb/${name}/migrations?schema=${encodeURIComponent(schema)}`,
      ),
    enabled: enabled && !!name,
  });
}

export function usePlanAppDBMigrations(name: string, schema: string) {
  return useMutation({
    mutationFn: () =>
      apiFetch<AppDBMigrationPlan>(
        `/connection-instances/appdb/${name}/migrations/plan?schema=${encodeURIComponent(schema)}`,
        { method: "POST" },
      ),
  });
}
