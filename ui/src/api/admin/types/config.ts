// Types matching Go response structs
//
// Admin-scoped assets, DB-managed connection instances, and prompts.

// ---------------------------------------------------------------------------
// Assets (admin-scoped)
// ---------------------------------------------------------------------------

export { type Asset, type ShareSummary } from "@/api/portal/types";

export interface AdminAssetListResponse {
  data: import("@/api/portal/types").Asset[];
  total: number;
  limit: number;
  offset: number;
  share_summaries?: Record<string, import("@/api/portal/types").ShareSummary>;
}

// Asset collections across every owner (#1292). The rows are the same
// Collection the portal serves; only the scope of the list differs.
export interface AdminCollectionListResponse {
  data: import("@/api/portal/types").Collection[];
  total: number;
  limit: number;
  offset: number;
  share_summaries?: Record<string, import("@/api/portal/types").ShareSummary>;
}

// ---------------------------------------------------------------------------
// Connection Instances (DB-managed)
// ---------------------------------------------------------------------------

// ConnectionTestResult is what POST /connection-instances/{kind}/{name}/test
// reports: the platform opened the connection and asked its upstream one
// harmless question. `detail` describes what answered on success and what was
// attempted on failure; `error` carries the upstream's own words.
export interface ConnectionTestResult {
  kind: string;
  name: string;
  ok: boolean;
  detail?: string;
  error?: string;
}

export interface ConnectionInstance {
  kind: string;
  name: string;
  config?: Record<string, unknown>;
  description?: string;
  created_by?: string;
  updated_at?: string;
}

// ---------------------------------------------------------------------------
// Prompts
// ---------------------------------------------------------------------------

interface PromptArgument {
  name: string;
  description: string;
  required: boolean;
}

export interface Prompt {
  id: string;
  name: string;
  display_name: string;
  description: string;
  content: string;
  arguments: PromptArgument[];
  category: string;
  scope: "global" | "persona" | "personal" | "system";
  personas: string[];
  tags: string[];
  status: "draft" | "approved" | "deprecated" | "superseded";
  approved_by?: string;
  approved_at?: string;
  deprecated_at?: string;
  superseded_by?: string;
  review_requested?: boolean;
  requested_scope?: string;
  requested_personas?: string[];
  owner_email: string;
  source: string;
  enabled: boolean;
  /** Collection the prompt belongs to (at most one); absent = uncollected. */
  collection_id?: string;
  /** Number of the snapshot the live row currently serves (#1009). */
  version?: number;
  created_at: string;
  updated_at: string;
}
