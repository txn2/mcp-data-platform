import { useQuery } from "@tanstack/react-query";

import { homeZone } from "@/lib/fieldTime";
import { apiFetch } from "../client";

// The reader's own calls in numbers (#3310).

export interface CallTotals {
  calls: number;
  failed: number;
  /** What half of them took less than, and 19 of 20. */
  median_ms: number | null;
  p95_ms: number | null;
}

export interface SlowCall {
  event_id: string;
  session_id?: string;
  /** Its page, for a query or a request. */
  call_id?: string;
  tool: string;
  title: string;
  purpose?: string;
  at: string;
  duration_ms: number;
}

export interface ActivitySummary {
  from: string;
  to: string;
  step: "5m" | "hour" | "day";
  total: CallTotals;
  /** The same time before. Left out when it is older than what is kept. */
  before?: CallTotals | null;
  parts: (CallTotals & { from: string; to: string })[];
  tools: { tool: string; title: string; calls: number; failed: number }[];
  tool_count: number;
  slowest: SlowCall[];
  retention_days: number;
  /** false: this person never made a call. */
  ever: boolean;
}

export const useActivitySummary = (at: string) =>
  useQuery({
    queryKey: ["activity", "own", "summary", at],
    queryFn: () => apiFetch<ActivitySummary>(`/activity/summary?${new URLSearchParams({ "f.at": at, tz: homeZone() })}`),
    refetchInterval: 60_000,
  });
