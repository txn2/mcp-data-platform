import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import type { BulkResult } from "@/api/changes";
import { useServerList } from "@/api/list";
import { homeZone } from "@/lib/fieldTime";
import type { ListState } from "@/lib/list";
import { apiFetch } from "../client";

// What search finds by meaning, and what could not be indexed for it (#3438).

export interface IndexFailure {
  /** Names it to the platform: its kind and its id. */
  key: string;
  kind: string;
  /** Of one: "Resource". */
  kind_name: string;
  id: string;
  /** Empty for an item that is gone. */
  name: string;
  reason: string;
  reason_name: string;
  /** What the service said. */
  error: string;
  tries: number;
  first_at: string;
  last_at: string;
  /** It is being tried again, or waits for it. */
  now?: "pending" | "running" | "";
  /** When the platform tries it again itself. */
  next_at?: string;
}

export type RunResult = "succeeded" | "running" | "pending" | "failed";

export interface IndexRun {
  /** The number of the run. */
  id: number;
  kind: string;
  kind_name: string;
  /** The item in its kind. */
  item_id: string;
  name: string;
  result: RunResult;
  result_name: string;
  trigger: string;
  trigger_name: string;
  tries: number;
  parts: number;
  at: string;
  reason?: string;
  reason_name?: string;
  error?: string;
  next_at?: string;
}

export interface IndexKind {
  kind: string;
  /** Of all: "Resources". */
  name: string;
  indexed: number;
  expected: number;
  /** Whether `expected` is known. */
  known: boolean;
  missing: number;
  failed: number;
  left: number;
  last_at?: string;
}

export interface IndexReason {
  value: string;
  name: string;
  count: number;
  /** How many of them are being tried again. */
  again: number;
  newest: IndexFailure[];
}

export interface Indexing {
  service: { state: "ready" | "not_answering" | "none"; service?: string; model?: string; last_at?: string };
  failed: number;
  reasons: IndexReason[];
  kinds: IndexKind[];
  work: { running: number; waiting: number; now: IndexRun[]; retrying: IndexRun[]; most_tries: number };
}

const INDEXING = ["indexing"] as const;
const BUSY = 5_000;
const CALM = 30_000;

export const useIndexing = () =>
  useQuery({
    queryKey: [...INDEXING, "overview"],
    queryFn: () => apiFetch<Indexing>("/index-jobs/overview"),
    refetchInterval: ({ state: { data } }) => (data && data.work.running + data.work.waiting > 0 ? BUSY : CALM),
  });

export const useIndexRuns = (state: ListState) => useServerList<IndexRun>({ queryKey: [...INDEXING, "runs"], path: "/index-jobs/runs/list", state, admin: true, perPage: 25, grows: true });

/** What ended in a time, and how long it took. The times are missing where nothing was indexed. */
interface Ended {
  indexed: number;
  failed: number;
  median_ms?: number;
  p95_ms?: number;
}

export interface IndexEnded {
  now: Ended;
  steps: (Ended & { at: string })[];
  step: string;
  /** How many days a run is kept, 0 for always. */
  kept_days: number;
}

/** The runs that ended, counted from the runs that the platform keeps. */
export const useIndexEnded = (at: string) =>
  useQuery({ queryKey: [...INDEXING, "ended", at], queryFn: () => apiFetch<IndexEnded>(`/index-jobs/ended?${new URLSearchParams({ at, tz: homeZone() })}`), placeholderData: keepPreviousData, refetchInterval: 60_000 });

function useIndexingChanged() {
  const qc = useQueryClient();
  return () => Promise.all([qc.invalidateQueries({ queryKey: INDEXING }), qc.invalidateQueries({ queryKey: ["dashboard", "attention"] })]);
}

export type FailedChange = { action: "retry" | "remove"; keys: string[] } | { action: "retry"; reason: string };

/** Tries what failed again, or takes it off the list. */
export function useFailedAgain() {
  const changed = useIndexingChanged();
  return useMutation({
    mutationFn: (body: FailedChange) => apiFetch<BulkResult & { done: number }>("/index-jobs/failed/bulk", { method: "POST", body: JSON.stringify(body) }),
    onSettled: changed,
  });
}

/** Indexes everything of one kind that search does not find by meaning. */
export function useIndexMissing() {
  const changed = useIndexingChanged();
  return useMutation({
    mutationFn: (kind: string) => apiFetch<{ count: number }>("/index-jobs/reindex", { method: "POST", body: JSON.stringify({ kind }) }),
    onSettled: changed,
  });
}

export interface RulesRun {
  started_at: string;
  finished_at?: string;
  result?: { examined: number; changed: number; cleared: number };
  error?: string;
}

/** How resources are searched: in full, by their details, or not at all. */
export interface ResourceSearch {
  counts: { full: number; metadata: number; none: number; explicit: number; content_bytes: number; folders: number };
  last_run?: RulesRun;
  /** Why applying the rules indexes nothing here. */
  no_index_reason?: string;
}

const RESOURCES = [...INDEXING, "resources"];

export const useResourceSearch = (enabled: boolean) =>
  useQuery({
    queryKey: RESOURCES,
    queryFn: () => apiFetch<ResourceSearch>("/resources/index"),
    enabled,
    refetchInterval: ({ state: { data } }) => (data?.last_run && !data.last_run.finished_at ? 2_000 : CALM),
  });

export function useApplyRules() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => apiFetch<RulesRun>("/resources/index/reclassify", { method: "POST" }),
    onSettled: () => qc.invalidateQueries({ queryKey: RESOURCES }),
  });
}

export interface Caller {
  user_id: string;
  user_email?: string;
  persona: string;
  records: number;
  /** Of all recorded calls, from 0 to 1. */
  share: number;
  /** Its calls are not recorded any more. */
  service_account: boolean;
  excluded_by_config: boolean;
}

export interface TopCallers {
  total: number;
  principals: Caller[];
  counted_at: string;
}

/** Who wrote the recorded calls. The server counts them every five minutes. */
export const useTopCallers = (enabled: boolean) =>
  useQuery({ queryKey: ["calls", "top-callers"], queryFn: () => apiFetch<TopCallers>("/calls/top-callers"), enabled, refetchInterval: 60_000 });
