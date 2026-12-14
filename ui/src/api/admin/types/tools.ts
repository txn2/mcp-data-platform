import type { PortalAccess } from "@/lib/portalAccess";

// Types matching Go response structs
//
// Tool schemas & execution, personas, tool master-detail, and the
// known-users directory.

// ---------------------------------------------------------------------------
// Tools — Schema & Execution
// ---------------------------------------------------------------------------

/** JSON Schema property for a single tool parameter. */
export interface ToolParameterSchema {
  type: "string" | "integer" | "boolean";
  description: string;
  format?: "sql" | "urn";
  enum?: string[];
  default?: string | number | boolean;
}

/**
 * The behavior hints a tool advertises in tools/list, after any per-deployment
 * override (#1706). The keys are the MCP ones, unchanged. destructiveHint and
 * openWorldHint default to true in the MCP specification when absent, so an
 * absent key is not the same as false.
 */
export interface ToolAnnotations {
  readOnlyHint: boolean;
  destructiveHint?: boolean;
  idempotentHint: boolean;
  openWorldHint?: boolean;
}

/** Full schema for a tool including input parameters. */
export interface ToolSchema {
  name: string;
  title?: string;
  kind: string;
  description: string;
  parameters: {
    type: "object";
    required: string[];
    properties: Record<string, ToolParameterSchema>;
  };
  /** Absent when the tool advertises no annotations. */
  annotations?: ToolAnnotations;
}

/** Batch response from GET /tools/schemas. */
export interface ToolSchemaMap {
  schemas: Record<string, ToolSchema>;
}

/** Request body for POST /tools/call. */
export interface ToolCallRequest {
  tool_name: string;
  connection: string;
  parameters: Record<string, unknown>;
}

/** A content block in the MCP response. */
export interface ToolContentBlock {
  type: "text";
  text: string;
}

/** Response from POST /tools/call. Mirrors MCP CallToolResult. */
export interface ToolCallResponse {
  content: ToolContentBlock[];
  is_error: boolean;
  duration_ms: number;
}

// ---------------------------------------------------------------------------
// Personas
// ---------------------------------------------------------------------------

export interface PersonaContextOverrides {
  description_prefix?: string;
  description_override?: string;
  agent_instructions_suffix?: string;
  agent_instructions_override?: string;
}

export interface PersonaSummary {
  name: string;
  display_name: string;
  description?: string;
  roles: string[];
  tool_count: number;
  source?: "file" | "database" | "both";
  /** A persona for people outside the organization (#2092). */
  external?: boolean;
}

/**
 * One per-(connection, method, path) rule for the HTTP API gateway. Layered on
 * top of the connection grant: a connection no rule names keeps the
 * connection-level decision as its only gate.
 */
export interface APIRouteRule {
  /** Glob matched against the connection name. Required. */
  connection: string;
  /** HTTP method globs, uppercase. Empty or absent matches any method. */
  methods?: string[];
  /**
   * Path globs. Each is matched against both the path a call reaches
   * ("/v1/orders/42") and the catalog path the operation declares
   * ("/v1/orders/{id}"), so naming the declared path governs that one
   * operation. Empty or absent matches any path.
   */
  paths?: string[];
  /** "allow" (the default) or "deny". Deny wins. */
  action?: "allow" | "deny";
}

export interface PersonaDetail {
  name: string;
  display_name: string;
  description?: string;
  roles: string[];
  priority: number;
  allow_tools: string[];
  deny_tools: string[];
  allow_connections?: string[];
  deny_connections?: string[];
  tools: string[];
  context?: PersonaContextOverrides;
  source?: "file" | "database" | "both";
  /** Always an array, never null. */
  api_routes: APIRouteRule[];
  /**
   * The persona an automated caller signs in under: its calls are audited but
   * not added to Calls, and the records it already wrote are removed.
   */
  service_account: boolean;
  /**
   * The persona's portal block, every area resolved (#2225), as stored: the
   * limits External sets are not applied, so the editor saves back what the
   * administrator chose (#2257).
   */
  portal: PortalAccess;
  /** What the persona's people get in the portal, External's limits applied. */
  effective_portal?: PortalAccess;
  /** The areas External lowered from portal. */
  capped_by_external?: string[];
  /** A persona for people outside the organization (#2092). */
  external?: boolean;
  /** The persona's people may share what they own (#2241). */
  allow_sharing?: boolean;
  /** The persona's people may send messages and reports to others by name (#3044). */
  message_people?: boolean;
}

export interface PersonaListResponse {
  personas: PersonaSummary[];
  total: number;
}

export interface PersonaCreateRequest {
  name: string;
  display_name: string;
  description?: string;
  roles: string[];
  allow_tools: string[];
  deny_tools?: string[];
  allow_connections?: string[];
  deny_connections?: string[];
  priority?: number;
  description_prefix?: string;
  description_override?: string;
  agent_instructions_suffix?: string;
  agent_instructions_override?: string;
  /** Replaces the persona's route rules wholesale. Absent leaves it with none. */
  api_routes?: APIRouteRule[];
  /** Absent is false. */
  service_account?: boolean;
  /** One setting per portal area (#2225); an area left out resolves from the persona's tools. */
  portal?: PortalAccess;
  /** Absent is false. */
  external?: boolean;
  /** Absent is true, which allows sharing. */
  allow_sharing?: boolean;
  /** Absent is false. */
  message_people?: boolean;
}

/** One api-kind connection and every operation its catalog declares. */
export interface APIRouteConnection {
  name: string;
  description?: string;
  base_url?: string;
  auth_mode?: string;
  catalog_id?: string;
  /**
   * The connection's whole index, narrowed by no persona. Empty for a
   * connection with no catalog, whose rules can be written as patterns but not
   * selected.
   */
  operations: APIRouteOperation[];
}

/** One operation a rule can be written against. */
export interface APIRouteOperation {
  operation_id: string;
  method: string;
  /** The path as the catalog declares it, placeholders included. */
  path: string;
  summary?: string;
  tags?: string[];
  spec?: string;
}

export interface APIRouteConnectionList {
  connections: APIRouteConnection[];
  total: number;
}

// --- Tools master-detail (issue #340) ---

export type PersonaAccessSource = "allow" | "deny" | "default";

export interface ToolPersonaAccess {
  persona: string;
  /** End-to-end: tool rule allows AND connection rule allows. */
  allowed: boolean;
  matched_pattern?: string;
  /** Source of the tool-rule decision (not the connection check). */
  source: PersonaAccessSource;
  /** Independent: whether this persona allows the tool's connection. */
  connection_allowed: boolean;
}

export interface ToolActivityAggregate {
  window_seconds: number;
  call_count: number;
  /** Holds are left out of both sides (#2819). */
  success_rate: number;
  avg_duration_ms: number;
  /** Calls that waited for an approval or an answer (#2819). */
  hold_count?: number;
}

export interface ToolDetail {
  name: string;
  title?: string;
  description: string;
  toolkit_kind: string;
  toolkit_name?: string;
  connection?: string;
  input_schema?: unknown;
  /** Absent when the tool advertises no annotations. */
  annotations?: ToolAnnotations;
  personas: ToolPersonaAccess[];
  hidden_by_global_deny: boolean;
  global_deny_pattern?: string;
  hidden_by_persona?: Record<string, boolean>;
  description_overridden: boolean;
  override_author?: string;
  activity?: ToolActivityAggregate;
  enrichment_rule_count: number;
}

/**
 * Two questions share the test-access route: `tool_name` asks whether the
 * persona may call a tool, `connection` + `method` + `path` whether it may
 * invoke that operation.
 */
export interface PersonaTestAccessRequest {
  tool_name?: string;
  connection?: string;
  method?: string;
  path?: string;
}

export interface PersonaTestAccessResult {
  allowed: boolean;
  matched_pattern?: string;
  source: PersonaAccessSource;
  /** The rule that decided an API route question. Absent for the tool case. */
  matched_rule?: APIRouteRule;
}

export interface ToolVisibilityRequest {
  hidden: boolean;
}

export interface ToolVisibilityResponse {
  tool_name: string;
  hidden: boolean;
  deny: string[];
}

// --- Known-users directory (#614) ---

export interface DirectoryUser {
  email: string;
  first_name: string;
  last_name: string;
  source: string; // "auth" | "admin"
  confirmed: boolean;
  added_by?: string;
  last_seen_at?: string;
  /**
   * The roles the identity provider last said this person holds, recorded at
   * every real sign-in. An API key issued against their account carries these,
   * so the admin key form fills its roles from here (#1759). Empty for somebody
   * an admin pre-added who has never signed in.
   */
  roles?: string[];
  /** When `roles` was last recorded. */
  roles_seen_at?: string;
  /** The persona `roles` resolve to (#2290). */
  persona?: string;
  /** The persona is for people outside the organization (#2290). */
  external?: boolean;
  created_at: string;
  updated_at: string;
}

export interface UserListResponse {
  users: DirectoryUser[];
  total: number;
}

export interface UserCreateRequest {
  email: string;
  first_name?: string;
  last_name?: string;
}

export interface UserUpdateRequest {
  first_name?: string;
  last_name?: string;
}
