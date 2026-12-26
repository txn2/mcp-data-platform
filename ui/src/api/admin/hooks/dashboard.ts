import { useQuery, useQueryClient } from "@tanstack/react-query";

import { homeZone } from "@/lib/fieldTime";
import { apiFetch } from "../client";

// The numbers of the Dashboard (#3435, #3436, #3437): what needs attention, the
// calls, the requests to connected APIs, and the running copies.

/** The part of the Dashboard that a problem leads to. */
export type AttentionTab = "mcp" | "api" | "health" | "indexing" | "deliveries";

/** Which fields a problem has depends on its kind. */
export interface AttentionItem {
  kind: string;
  tab: AttentionTab;
  count?: number;
  name?: string;
  at?: string;
  reason?: string;
  reason_name?: string;
  most_tries?: number;
  kept_days?: number;
  /** Why emails cannot leave: an administrator turned email off, or no server was ever set up. */
  mail_server?: "off" | "none";
  /** Copies that run beside the one named. */
  others?: number;
  tool?: { tool: string; title: string; calls: number; failed: number; usual: number };
  connection?: { connection: string; requests: number; failed: number; usual: number; since?: string };
}

export interface Attention {
  checked_at: string;
  items: AttentionItem[];
  not_checked: { what: "connections" | "copies" | "calls"; why: "no_metrics" | "no_answer" | "not_recorded" }[];
}

const DASHBOARD = ["dashboard"] as const;
const MINUTE = 60_000;

/** What needs attention now. `again` checks at once, and not what was found a minute ago. */
export function useAttention() {
  const qc = useQueryClient();
  const queryKey = [...DASHBOARD, "attention"];
  const read = useQuery({ queryKey, queryFn: () => apiFetch<Attention>("/dashboard/attention"), refetchInterval: MINUTE });
  const again = () => qc.fetchQuery({ queryKey, queryFn: () => apiFetch<Attention>("/dashboard/attention?fresh=true"), staleTime: 0 }).catch(() => undefined);
  return { ...read, again };
}

/** Numbers of a time: the reader's days are the reader's days. */
function useNumbers<T>(path: string, asked: Record<string, string | undefined>) {
  const q = new URLSearchParams({ tz: homeZone() });
  for (const [k, v] of Object.entries(asked)) if (v) q.set(k, v);
  return useQuery({ queryKey: [...DASHBOARD, path, q.toString()], queryFn: () => apiFetch<T>(`${path}?${q}`), refetchInterval: MINUTE });
}

export interface NumbersQuery<T> {
  data?: T;
  isPending: boolean;
  isError: boolean;
  error: unknown;
  dataUpdatedAt: number;
  refetch: () => unknown;
}

export interface CallNumbers {
  calls: number;
  failed: number;
  held: number;
  people: number;
  tools: number;
  /** Missing where nothing finished. */
  success_rate?: number;
  average_ms?: number;
  median_ms?: number;
  p95_ms?: number;
  /** The share of the answers that had descriptions and rules added. */
  enriched?: number;
}

export interface CallShare {
  value: string;
  name?: string;
  calls: number;
  failed: number;
}

export interface CallShares {
  items: CallShare[];
  /** How many more there are than the listed ones. */
  others: number;
  others_calls: number;
  others_failed: number;
}

export type CallsBy = "tool" | "reason" | "person" | "persona" | "source" | "kind";

export interface CallActivity {
  from: string;
  to: string;
  step: string;
  now: CallNumbers;
  before?: CallNumbers;
  steps: { at: string; worked: number; held: number; failed: number; median_ms?: number; p95_ms?: number }[];
  by: Record<CallsBy, CallShares>;
  kept_days: number;
  recording: boolean;
  /** How many tools there are. */
  tools: number;
  other: CallShare[];
}

export const useCallActivity = (at: string) => useNumbers<CallActivity>("/dashboard/mcp", { at });

export interface Rhythm {
  metrics: "on" | "off";
  hours: { at: string; count: number }[];
}

/** The last 7 days by hours, whatever time is chosen. */
export const useRhythm = (of: "calls" | "came_in") => useNumbers<Rhythm>("/dashboard/rhythm", { of });

export interface Answers {
  requests: number;
  answered: number;
  refused: number;
  failed_there: number;
  no_answer: number;
}

export interface ApiConnection extends Answers {
  name: string;
  kind?: string;
  description?: string;
  gone: boolean;
  gone_at?: string;
}

export interface ApiEndpoint extends Answers {
  /** "GET /v1/orders/{id}", "other" where the API catalog does not have it, "not-measured" for requests from before it was counted. */
  key: string;
  method?: string;
  /** Missing where the operation has no address of its own. */
  path?: string;
  operation?: string;
}

export interface ApiCaller extends Answers {
  kind: "key" | "people" | "script" | "unknown";
  /** Of a key. */
  name?: string;
}

export interface ApiTimes {
  half_ms?: number;
  p95_ms?: number;
  p99_ms?: number;
}

export interface ApiActivity {
  metrics: "on" | "off";
  from: string;
  to: string;
  step: string;
  now: Answers & ApiTimes & { came_in?: number };
  before?: Answers & ApiTimes & { came_in?: number };
  steps: (Answers & ApiTimes & { at: string; measured: boolean })[];
  connections?: ApiConnection[];
  personas: (Answers & { name: string })[];
  connection?: ApiConnection;
  endpoints?: ApiEndpoint[];
  endpoint?: ApiEndpoint;
  callers?: ApiCaller[];
  kept_days?: number;
}

export const useApiActivity = (at: string, connection?: string, endpoint?: string) => useNumbers<ApiActivity>("/dashboard/api", { at, connection, endpoint });

export interface HealthSystem {
  name: string;
  state: "answers" | "not_answering" | "not_set_up";
  since?: string;
}

export interface HealthCopy {
  name: string;
  state: "running" | "restarted" | "memory";
  version?: string;
  started_at: string;
  cpu?: number;
  cpu_limit?: number;
  memory_bytes?: number;
  memory_limit_bytes?: number;
  busy?: number;
  heap_bytes?: number;
  goroutines?: number;
}

export interface SiteTraffic {
  name: string;
  requests: number;
  server_errors: number;
  half_ms?: number;
  p95_ms?: number;
  p99_ms?: number;
  slow: boolean;
}

export interface Health {
  from: string;
  to: string;
  step: string;
  systems: HealthSystem[];
  metrics: "on" | "off" | "no_answer";
  copies: HealthCopy[];
  sites: { recording: boolean; copies: SiteTraffic[]; earlier?: SiteTraffic };
}

export const useHealth = (at: string) => useNumbers<Health>("/dashboard/health", { at });

export interface CopyHistory {
  step: string;
  name: string;
  steps: { at: string; cpu?: number; memory_bytes?: number }[];
}

export const useCopyHistory = (name: string, at: string) => useNumbers<CopyHistory>(`/dashboard/health/copies/${encodeURIComponent(name)}`, { at });

export interface InsightCounts {
  total_pending: number;
  by_category: Record<string, number>;
  by_status: Record<string, number>;
}

/** How many insights there are since the beginning. Every administrator may ask, whoever reviews them. */
export const useInsightCounts = () =>
  useQuery({ queryKey: ["insights", "counts"], queryFn: () => apiFetch<InsightCounts>("/knowledge/insights/stats") });
