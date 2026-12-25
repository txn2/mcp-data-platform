import { keepPreviousData, useQuery } from "@tanstack/react-query";

import { apiFetch } from "@/api/portal/client";
import type { TimeRange } from "@/lib/chartTime";
import { homeZone } from "@/lib/fieldTime";
import { query, siteKey, sitePath } from "./base";

// How much a site is asked for, and how it answers (#3395). Which pages people
// open and where they come from is not recorded anywhere.

export interface TrafficTotals {
  requests: number;
  /** By the first figure of the answer: "2xx", "3xx", "4xx", "5xx", "other". */
  classes: Partial<Record<"2xx" | "3xx" | "4xx" | "5xx" | "other", number>>;
  cached: number;
  /** Turned away because there were too many at once. They are part of 5xx. */
  refused: number;
  /** Missing when there was no request to time. */
  p50_ms?: number;
  p95_ms?: number;
  p99_ms?: number;
}

export type TrafficStep = TrafficTotals & { at: string; /** Nothing was recorded, which is not a quiet time. */ unmeasured?: boolean };

export interface TrafficFigures {
  from: string;
  to: string;
  recording: boolean;
  total: TrafficTotals;
  /** The time before, as long. */
  before?: TrafficTotals;
  not_compared?: "not_kept" | "not_measured" | "too_new";
  steps: TrafficStep[];
  /** How many steps were not recorded. */
  unmeasured: number;
  environments: Record<string, TrafficTotals>;
  failing?: { environment: string; since: string; failed: number; release?: number };
  kept_days: number;
}

const timeOf = (range: TimeRange) => (range.key === "own" ? { from: range.from, to: range.to } : { range: range.key });

export const useTraffic = (site: string, range: TimeRange, environment: string) =>
  useQuery({
    queryKey: [...siteKey(site), "traffic", range, environment],
    queryFn: ({ signal }) => apiFetch<TrafficFigures>(sitePath(site, `/traffic/figures${query({ ...timeOf(range), environment, tz: homeZone() })}`), { signal }),
    placeholderData: keepPreviousData,
    refetchInterval: 60_000,
  });
