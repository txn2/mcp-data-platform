// Types matching Go response structs
//
// Audit events, aggregate statistics, and the knowledge insights /
// changesets domain.

// Matches Go audit.Event. Fields with omitempty in Go are optional here
// because the backend omits them when empty/nil.
export interface AuditEvent {
  id: string;
  timestamp: string;
  duration_ms: number;
  request_id: string;
  session_id: string;
  user_id: string;
  user_email?: string;
  persona?: string;
  /** Every persona the caller held, the first being persona (#2882). */
  personas?: string[];
  /** The held persona that allowed the call, when it was allowed (#2882). */
  allowed_by?: string;
  /** The address the caller signed in through, when it was an alias (#2883). */
  signed_in_email?: string;
  tool_name: string;
  toolkit_kind?: string;
  toolkit_name?: string;
  connection?: string;
  /**
   * The one sentence the caller gave for why this call was made (#1317).
   * Absent on tools the platform does not gate, on callers that cannot thread
   * arguments (MCP Apps, script runs, the REST shim), and on rows written
   * before the column existed.
   */
  purpose?: string;
  parameters?: Record<string, unknown>;
  /** The connection does not keep what callers send: parameters say what was called, not what was sent (#3183). */
  arguments_not_kept?: boolean;
  success: boolean;
  error_message?: string;
  /**
   * The bounded class of a failed call (#1892): one of the platform's error
   * categories (authentication_failed, authorization_denied, search_required,
   * rate_limited, user_declined, client_input, ...) or an upstream outcome
   * (upstream_4xx, ...). Absent on a success and on rows written before the
   * column existed.
   */
  error_category?: string;
  response_chars: number;
  request_chars: number;
  content_blocks: number;
  transport: string;
  source: string;
  enrichment_applied: boolean;
  authorized: boolean;
}

export interface TimeseriesBucket {
  bucket: string;
  count: number;
  success_count: number;
  error_count: number;
  avg_duration_ms: number;
  /** Calls that waited for an approval or an answer (#2819). */
  hold_count?: number;
}

export interface BreakdownEntry {
  dimension: string;
  count: number;
  /** Holds are left out of both sides (#2819). */
  success_rate: number;
  avg_duration_ms: number;
  /** Calls that waited for an approval or an answer (#2819). */
  hold_count?: number;
}

export interface AuditFiltersResponse {
  users: string[];
  tools: string[];
  toolkit_kinds: string[];
  connections: string[];
  sources: string[];
  user_labels?: Record<string, string>;
}
