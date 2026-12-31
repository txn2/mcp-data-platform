import { useQuery } from "@tanstack/react-query";

import { apiFetch } from "../portal/client";
import { one, pathOf, post, put } from "./keys";
import { basedOn } from "../changes";
import type { CallCondition, HandlerFailure } from "../admin/hooks/connectionHandlers";
import type { HandlerType } from "./types";

// What starts one automation, with all that is set (#3409 to #3414). Only its
// owner and administrators read it.

export type HandlerKind = "schedule" | "endpoint" | "webhook" | "data" | "project" | "policy" | "transform" | "watch";

export type SourceKind = "system" | "mailbox" | "database" | "form";

/** The file of a data event as it is now. */
export interface FileNow {
  kind: "resource" | "asset";
  id: string;
  name: string;
  owner?: string;
  version?: number;
  folder?: string;
  saved_at?: string;
}

/** "State is Blocked" */
export interface ProjectCondition {
  what: string;
  is: string;
}

/** What came in and started nothing since the last run. */
export interface NotRun {
  count: number;
  reason: string;
  /** Of events. */
  received_at?: string;
  /** Of versions of a file. */
  at?: string;
  version?: number;
}

/** One request that failed. The newest 20 are kept 7 days. */
export interface FailedRequest {
  id: string;
  method: string;
  status: number;
  error: string;
  duration_ms: number;
  created_at: string;
  version?: number;
}

export interface OfHandler {
  handler: string;
  type: HandlerType;
  kind: HandlerKind | "integration";
  enabled: boolean;
  environment?: string;
  created_at: string;
  created_by?: string;
  updated_at?: string;
  updated_by?: string;
  version: string;
  args?: Record<string, unknown>;
  cannot_run?: string;
  message?: string;
  runs?: { total: number; last?: { id: string; status: string; at: string } };
  calls?: { days: number; total: number; last?: string };
  // A schedule.
  cron?: string;
  timezone?: string;
  ends_on?: string;
  next_run_at?: string;
  missed_fires?: number;
  // An endpoint or a form.
  endpoint?: string;
  url?: string;
  auth_mode?: string;
  /** The version of a form that the save approved for people without a sign-in here. */
  approved_version?: number;
  callers?: string[];
  methods?: string[];
  checked_methods?: string[];
  path?: string;
  bot_check?: string;
  allowed_origins?: string[];
  response_mode?: string;
  rate_limit?: number;
  caller_rate_limit?: number;
  ip_rate_limit?: number;
  timeout_seconds?: number;
  max_body_bytes?: number;
  max_memory_bytes?: number;
  token_audiences?: string[];
  decrypt_personas?: string[];
  /** The address of the page, of a form or of an endpoint that answers with one. */
  page_url?: string;
  page_address?: string;
  /** Where the answers of a form are kept. */
  form?: { table: string; connection: string };
  failures?: FailedRequest[];
  /** What a save says beside its outcome. */
  warning?: string;
  page_cdns?: string[];
  page_connect_origins?: string[];
  page_form_origins?: string[];
  page_frame_origins?: string[];
  // A webhook.
  event_source?: string;
  source?: { kind: SourceKind; title?: string; enabled: boolean; waiting?: number; skipped?: number };
  events_not_run?: NotRun;
  // A data event.
  file?: string;
  file_now?: FileNow;
  file_name?: string;
  approvers?: string[];
  last_version?: { version: number; run_id: string; at: string };
  versions_not_run?: NotRun;
  // A project event (#3740).
  /** Left out: every project, which only an administrator sets. */
  project?: string;
  project_name?: string;
  sub_projects?: boolean;
  events?: string[];
  only_when?: ProjectCondition[];
  /** Why it was turned off: who set it may not have it any more. */
  stopped?: string;
  // A policy, a transform or a watch.
  connection?: string;
  operations?: string[];
  personas?: string[];
  users?: string[];
  everyone?: boolean;
  conditions?: CallCondition[];
  timeout_ms?: number;
  on_failure?: string;
  items_path?: string;
  writes?: Record<string, boolean>;
  order?: number;
  plan?: boolean;
  plan_margin?: number;
  protected?: string[];
  /** The version that an administrator approved for calls, 0 for none. */
  running_version?: number;
  approved_by?: string;
  /** A newer one that nobody approved yet. */
  waiting_version?: number;
  recent_failures?: HandlerFailure[];
  /** Of an integration: the task it does. */
  operation?: string;
}

export interface HandlersOf {
  handlers: OfHandler[];
  add: { kind: HandlerKind; allowed: boolean; reason?: string; contract?: string }[];
  /** Whether its code asks for the approval of a file. A library it uses may ask too. */
  asks_approval?: "yes" | "no" | "library";
  /** What an address of it could be. */
  endpoint?: {
    name?: string;
    is_form?: boolean;
    /** The version an address of it answers with. Older than the newest one while the release of its application is. */
    runs_version?: number;
    /** Where its answers are kept already, or where they could be. */
    form?: { table: string; connection: string };
    form_connections?: string[];
    page_address?: string;
    /** Why it cannot answer with a web page. */
    page_problem?: string;
  };
  sources?: string[];
  max_per_kind?: number;
  environments: string[];
}

export const handlersQuery = (id: string) => ({ queryKey: [...one(id), "handlers"], queryFn: () => apiFetch<HandlersOf>(pathOf(id, "/handlers")) });
export const useHandlersOf = (id: string, enabled = true) => useQuery({ ...handlersQuery(id), enabled });

export type HandlerSettings = Partial<Omit<OfHandler, "handler" | "type" | "version">> & {
  /** Approves `version`, and is refused when a newer one was saved meanwhile. */
  approve?: boolean;
  /** The version whose code was read. */
  version?: number;
};

export const addHandler = (automation: string, settings: HandlerSettings) => post<OfHandler>(pathOf(automation, "/handlers"), settings);
/** What is left out stays as it is. */
export const saveHandler = (id: string, version: string, settings: HandlerSettings) => put<OfHandler>(`/handlers/${encodeURIComponent(id)}`, settings, basedOn(version));
export const readHandler = (id: string) => apiFetch<OfHandler>(`/handlers/${encodeURIComponent(id)}`);

/** The calls on which its code broke, of 7 days. Only administrators read them. */
export const useCallFailures = (automation: string, id: string) =>
  useQuery({ queryKey: [...one(automation), "call-failures", id], queryFn: () => apiFetch<{ data: HandlerFailure[] | null }>(`/handlers/${encodeURIComponent(id)}/failures`).then((r) => r.data ?? []) });
