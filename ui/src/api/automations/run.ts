import { useQuery } from "@tanstack/react-query";

import { apiFetch } from "../portal/client";
import { pathOf, put, RUNS } from "./keys";
import type { FullAutomation } from "./one";
import type { Failure, ListedRun, RunResult, StartedBy } from "./types";

// One run, and what it wrote, sent and printed (#3417).

export interface Output {
  name: string;
  destination?: string;
  asset_id?: string;
  asset_version?: number;
  resource_id?: string;
  resource_version?: number;
  /** Where a delivered file is. A key with no bucket is in the library. */
  bucket?: string;
  key?: string;
  bytes?: number;
  row_count?: number;
  /** Only the data of an asset was replaced. */
  refresh?: boolean;
  truncated?: boolean;
  limit_applied?: number;
  limit_unit?: string;
  /** The export that wrote it, if the code called one. */
  tool?: string;
  table_changes?: string[];
}

export interface Attempt {
  attempt: number;
  claimed_at?: string;
  ended_at?: string;
  outcome: string;
  error?: string;
  worker?: string;
}

/** What a run planned to send, and what went out. */
export interface Plan {
  calls?: number;
  items?: number;
  sent: number;
  sent_items: number;
  approved?: number;
}

export interface AskedFile {
  name: string;
  version: number;
  reference: string;
  approved: boolean;
}

export interface RunDetail {
  id: string;
  script_id: string;
  status: string;
  cause?: string;
  trigger: StartedBy;
  version: number;
  environment?: string;
  requested_by?: string;
  created_at: string;
  started_at?: string;
  finished_at?: string;
  /** The time it works for: the planned time of a schedule. */
  fire_time?: string;
  duration_ms?: number;
  attempt?: number;
  attempts?: Attempt[];
  liveness?: "executing" | "unresponsive" | "lease_expired";
  heartbeat_at?: string;
  locked_by?: string;
  progress?: ListedRun["progress"];
  cancel_requested?: boolean;
  cancel_requested_by?: string;
  error?: string;
  error_withheld?: boolean;
  looked_at?: string;
  looked_by?: string;
  looked_note?: string;
  /** This reader sees how it went, and not what it was given, printed and wrote. */
  withheld?: boolean;
  params?: Record<string, unknown>;
  result?: unknown;
  log?: string;
  log_truncated?: boolean;
  outputs?: Output[];
  files?: AskedFile[];
  /** The new version of a file that started it. */
  data?: { name: string; reference: string; version: number };
  /** What happened in a project that started it: how many changes, and where, unless they were in several. */
  project_event?: { changes: number; project?: { id: string; name: string } };
  plan?: Plan;
  request_id?: string;
  /** The run whose approval started this one. */
  continues_run_id?: string;
  state_read?: Record<string, unknown>;
  state_revision?: number;
  state_written?: Record<string, unknown>;
  state_checkpoint?: boolean;
  metrics?: { queries?: number; exports?: number; steps?: number; peak_memory_bytes?: number; slowest_statement?: { elapsed_ms: number; limit_ms?: number } };
  /** Connections whose calls are recorded without what was sent. */
  arguments_not_kept_on?: string[];
}

export interface RunMore {
  failure?: Failure;
  kept_days: number;
  kept_until?: string;
  /** A later run, and how it ended. */
  newest_id?: string;
  newest_status?: string;
  newest_looked?: boolean;
  /** Files it wrote that were deleted since. */
  gone_files?: string[];
}

export interface Recipient {
  person: string;
  email: "sent" | "queued" | "daily" | "failed" | "off";
  error?: string;
  access?: "held" | "given";
}

export interface Post {
  title: string;
  /** Empty for a message to people. */
  channel?: string;
  status: "sent" | "failed" | "queued";
  queued_at: string;
  sent_at?: string;
  deliveries: number;
  sent: number;
  failed: number;
  last_error?: string;
  opted_out?: number;
  recipients?: Recipient[];
  not_sent?: { person: string; reason: string }[];
  asset_id?: string;
  asset_version?: number;
  reply_to?: string;
  reply_to_from?: string;
  /** Why the address the code gave for answers was not used. */
  reply_to_refused?: string;
}

const NAMED: Record<string, RunResult> = { succeeded: "done", pending: "queued", skipped_overlap: "skipped", canceled: "stopped" };

/** What became of it, in the words the lists use. */
export function resultOf(run: Pick<RunDetail, "status" | "cause" | "liveness">): RunResult {
  if (run.status === "failed") return run.cause === "refused" ? "refused" : "failed";
  if (run.status === "running") return run.liveness === "unresponsive" || run.liveness === "lease_expired" ? "not_responding" : "running";
  return NAMED[run.status] ?? (run.status as RunResult);
}

const LIVE = 3_000;
const goesOn = (status: string | undefined) => status === "running" || status === "pending";
const one = (automation: string, run: string) => pathOf(automation, `/runs/${encodeURIComponent(run)}`);
const keyOf = (automation: string, run: string) => [...RUNS, "one", automation, run];

/** Follows the run while it goes on. */
export const useRun = (automation: string, run: string) =>
  useQuery({
    queryKey: keyOf(automation, run),
    queryFn: () => apiFetch<RunDetail>(one(automation, run)),
    refetchInterval: ({ state }) => (goesOn(state.data?.status) ? LIVE : false),
  });

/** What happened and what to do, asked for again when the run ends. */
export const useRunMore = (automation: string, run: string, status: string | undefined) =>
  useQuery({
    queryKey: [...keyOf(automation, run), "more", status],
    queryFn: () => apiFetch<RunMore>(`${one(automation, run)}/more`),
    enabled: status !== undefined,
    placeholderData: (was) => was,
  });

export const useRunPosts = (automation: string, run: string, status: string | undefined, enabled: boolean) =>
  useQuery({
    queryKey: [...keyOf(automation, run), "posts", status],
    queryFn: () => apiFetch<{ posts: Post[] }>(`${one(automation, run)}/posts`),
    enabled,
    placeholderData: (was) => was,
  });

export type Overlap = NonNullable<FullAutomation["contract"]["exclusive"]>;

export const saveOverlap = (automation: string, exclusive: Overlap) => put<{ exclusive: Overlap }>(pathOf(automation, "/exclusive"), { exclusive });
