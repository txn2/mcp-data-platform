import { useQuery, type QueryClient } from "@tanstack/react-query";

import { bulk } from "@/api/changes";
import { useServerList, type ServerList } from "@/api/list";
import type { ListState } from "@/lib/list";
import { homeZone } from "@/lib/fieldTime";
import { apiFetch as adminFetch } from "../admin/client";
import { apiFetch } from "../portal/client";
import { pathOf, post, put, RUNS } from "./keys";
import type { ListedRun } from "./types";

// Runs of all automations or of one (#3401, #3416), and the numbers of them.

export const isOpen = (result: string) => ["running", "queued", "waiting"].includes(result);
const LIVE = 5_000;

export interface RunFigures {
  runs?: number;
  worked?: number;
  failed?: number;
  usual_ms?: number;
}

export const useRuns = (state: ListState, automation?: string, enabled = true) =>
  useServerList<ListedRun, { figures?: RunFigures; kept_days?: number }>({
    queryKey: RUNS,
    path: automation ? pathOf(automation, "/runs/list") : "/scripts/runs/list",
    state,
    people: ["owner"],
    grows: true,
    enabled,
    refetchInterval: (answer) => (answer?.items.some((r) => isOpen(r.result)) ? LIVE : false),
  });

/** Looks for a run of one automation by its day, its result or what it failed at. */
export const findRuns = (qc: QueryClient, automation: string, q: string, signal: AbortSignal) =>
  qc.fetchQuery({ queryKey: [...RUNS, "find", automation, q], queryFn: () => apiFetch<ServerList<ListedRun>>(pathOf(automation, `/runs/list?${new URLSearchParams({ q, per_page: "25" })}`), { signal }) });

export const stopRun = (r: { id: string; automation: { id: string } }) => post<{ outcome?: string; message?: string }>(pathOf(r.automation.id, `/runs/${encodeURIComponent(r.id)}/cancel`));
export const markLooked = (automation: string, run: string, note: string) => put<object>(pathOf(automation, `/runs/${encodeURIComponent(run)}/looked`), { note });
export const bulkLooked = (ids: Iterable<string>, note: string) => bulk("/scripts/runs/bulk", "looked", ids, { note });
export const runAgain = (automation: string, run: string, sent: { values?: Record<string, unknown>; with_event?: boolean } = {}) =>
  post<{ run_id?: string; id?: string }>(pathOf(automation, `/runs/${encodeURIComponent(run)}/again`), sent);

export interface RunPart {
  id: string;
  name: string;
  display_name: string;
  runs?: number;
  failed?: number;
  missed?: number;
  planned?: number;
  usual_ms?: number;
  longest_ms?: number;
}

export interface RunTotals {
  runs: number;
  failed: number;
  skipped: number;
  usual_ms?: number;
  most_ms?: number;
}

export interface RunNumbers {
  from: string;
  to: string;
  before_from?: string;
  before_to?: string;
  step: "5m" | "15m" | "hour" | "day";
  now: RunTotals;
  before: RunTotals;
  running: number;
  queued: number;
  steps: { start: string; done: number; skipped: number; other: number; failed: number }[];
  failed_most: RunPart[];
  most_runs: RunPart[];
  longest: RunPart[];
  missed: RunPart[];
}

/** The runs of the whole platform in numbers, for administrators. */
export const useRunNumbers = (at: string, enabled: boolean) =>
  useQuery({
    queryKey: [...RUNS, "numbers", at],
    queryFn: () => adminFetch<RunNumbers>(`/scripts/runs/numbers?${new URLSearchParams({ at, tz: homeZone() })}`),
    enabled,
    placeholderData: (was) => was,
    refetchInterval: 60_000,
  });

/** What an earlier run was given, and what is missing to give it again. Secrets are named and never sent. */
export interface AgainValues {
  values?: Record<string, unknown>;
  /** Values that hold a secret: they are typed again. */
  enter?: string[];
  /** Questions that the earlier run did not have. */
  new?: string[];
  /** Values that nobody asks for any more. */
  gone?: string[];
  /** Values that do not fit now, and why. */
  wrong?: { name: string; reason: string }[];
  run_version?: number;
  version?: number;
  event?: { id: string; kind: "webhook" | "data" | "project"; source?: string; received_at?: string };
  /** Why it cannot run now. */
  refusal?: string;
}

export const useAgain = (automation: string, run?: string) =>
  useQuery({ queryKey: [...RUNS, "again", automation, run], queryFn: () => apiFetch<AgainValues>(pathOf(automation, `/runs/${encodeURIComponent(run!)}/again`)), enabled: run !== undefined, staleTime: 0, gcTime: 0 });

export const startRun = (automation: string, params: Record<string, unknown>) => post<{ run_id?: string; id?: string }>(pathOf(automation, "/runs"), { params });

/** How many runs it has had. */
export const useRunCount = (automation: string, enabled: boolean) =>
  useQuery({ queryKey: [...RUNS, "count", automation], queryFn: async () => (await apiFetch<{ all?: number; total: number }>(pathOf(automation, "/runs/list?per_page=1"))).total, enabled });
