import { useEffect } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { basedOn, undoChange, type BulkResult, type UndoTicket } from "@/api/changes";
import { listQuery, useServerList, type ListPlace, type ServerList } from "@/api/list";
import type { PickItem } from "@/lib/picker";
import type { ListState } from "@/lib/list";
import { apiFetch } from "../client";
import type { ChangeKind } from "./knowledgeChanges";

// Insights (#3338, #3339): what people and their assistants found out about
// the data, and what reviewers decided about it.

/** Whose insights a list shows: the reader's own, what waits, or everything. */
export type InsightsOf = "mine" | "review" | "everyone";
export type InsightStatus = "waiting" | "approved" | "applied" | "declined" | "outdated";
export type InsightKind = "correction" | "business_context" | "data_quality" | "usage_guidance" | "relationship" | "enhancement" | "general";
export type Sureness = "high" | "medium" | "low";
export type Decision = "approve" | "decline" | "outdated";

export interface TableRef {
  reference: string;
  name: string;
}

/** What somebody decided about an insight, and when. */
export interface Said {
  by: string;
  at?: string;
  note?: string;
}

export interface Insight {
  id: string;
  /** Its first sentence. */
  name: string;
  status: InsightStatus;
  kind: InsightKind;
  sure: Sureness;
  tables: TableRef[];
  /** Tables on connections the reader does not reach. */
  hidden_tables: number;
  found_by: string;
  found_at: string;
  /** Since when it waits: later than `found_at` when it was sent again. */
  since: string;
  /** The change it was written with was undone, and it waits again. */
  came_back: boolean;
  version: string;
  reviewed_by?: string;
}

/** A page, a table or a term that something was written into. */
export interface Target {
  reference?: string;
  kind: ChangeKind;
  name: string;
  state?: "trash" | "deleted";
  deleted_at?: string;
}

export interface InsightDetail extends Insight {
  text: string;
  /** The name says all of it, so the text would only repeat it. */
  name_is_all: boolean;
  columns: { urn: string; column: string; relevance: string }[];
  /** Changes proposed with it. Approving makes none of them. */
  suggested: { action_type: string; target: string; detail: string; query_sql?: string }[];
  decision?: Said;
  /** The earlier no, of one that was sent again. */
  declined_before?: Said;
  written?: { at?: string; by?: string; where: Target[]; change?: string; undone?: { by: string; at?: string; reason?: string } };
  /** Its fields are empty when the reader may not open it. */
  replaced_by?: { reference?: string; kind?: string; name: string };
  session?: string;
  may: { correct: boolean; take_back: boolean; approve: boolean; decline: boolean; outdate: boolean };
  decided_soon: boolean;
  undo?: UndoTicket;
}

export interface Waiting {
  count: number;
  oldest_at?: string;
  over_30_days: number;
}

export interface TableNow extends TableRef {
  state: "exists" | "deleted" | "unknown";
  rows?: number;
  deleted_at?: string;
}

export interface TablesNow {
  items: TableNow[];
  hidden: number;
  /** The text names a number of rows that is far from the number now. */
  different?: { table: TableRef; said: number; now: number };
}

export interface RelatedPage {
  id: string;
  title: string;
  heading?: string;
  text?: string;
  cut?: boolean;
  changed_by: string;
  changed_at: string;
}

const INSIGHTS = ["insights"] as const;
const PATH = "/knowledge/insights";
const at = (id: string, rest = "") => `${PATH}/${encodeURIComponent(id)}${rest}`;

const REFRESH = 60_000;

export const useInsights = (state: ListState, of: InsightsOf) =>
  useServerList<Insight, { waiting?: Waiting }>({
    queryKey: INSIGHTS,
    path: `${PATH}/list?of=${of}`,
    state,
    people: ["found_by", "reviewed_by"],
    refetchInterval: of === "review" ? REFRESH : undefined,
  });

/** How many insights wait for a review. Only somebody who reviews may ask. */
export function useWaitingInsights(enabled: boolean): number {
  const { data } = useQuery({
    queryKey: [...INSIGHTS, "waiting"],
    queryFn: () => apiFetch<ServerList<Insight> & { waiting?: Waiting }>(`${PATH}/list?of=review&per_page=1`),
    enabled,
    staleTime: REFRESH,
    refetchInterval: REFRESH,
  });
  return enabled ? (data?.waiting?.count ?? 0) : 0;
}

const oneKey = (id: string) => [...INSIGHTS, "one", id];

const oneInsight = (id: string) => ({ queryKey: oneKey(id), queryFn: () => apiFetch<InsightDetail>(at(id)), retry: tryAgain });
export const useInsight = (id: string) => useQuery(oneInsight(id));

/** Nothing there, or not for this reader, stays so when it is asked again. */
function tryAgain(count: number, error: unknown) {
  return (error as { status?: number }).status !== 404 && count < 2;
}

/** What a place is asked in: the list, without the page it was opened from. */
const listOf = (of: InsightsOf, state: ListState) => `of=${of}&${listQuery({ ...state, page: 1 })}`;
const askPlace = (id: string, list: string) => apiFetch<ListPlace>(at(id, `/place?${list}`));

const placeOf = (id: string, list: string) => ({ queryKey: [...INSIGHTS, "place", id, list], queryFn: () => askPlace(id, list), retry: tryAgain });

/**
 * Where an insight stands in the list it was opened from. Nothing when the list does not hold it any more.
 * The next one is read ahead, so that somebody who reviews many of them does not wait for each.
 */
export function useInsightPlace(id: string, of: InsightsOf, state: ListState, enabled = true): ListPlace | undefined {
  const qc = useQueryClient();
  const list = listOf(of, state);
  const place = useQuery({ ...placeOf(id, list), enabled }).data;
  const next = enabled ? place?.next : undefined;
  useEffect(() => {
    if (!next) return;
    void qc.prefetchQuery(oneInsight(next));
    void qc.prefetchQuery(placeOf(next, list));
  }, [qc, next, list]);
  return place;
}

export const useInsightTables = (id: string, enabled: boolean) =>
  useQuery({ queryKey: [...INSIGHTS, "tables", id], queryFn: () => apiFetch<TablesNow>(at(id, "/tables")), enabled, retry: false });

export const useInsightPages = (id: string, enabled: boolean) =>
  useQuery({ queryKey: [...INSIGHTS, "pages", id], queryFn: () => apiFetch<{ items: RelatedPage[] }>(at(id, "/pages")), enabled, retry: false });

/** Everything that shows insights is read again: the lists, their numbers and the one that is open. */
export function useRefreshInsights() {
  const qc = useQueryClient();
  return () => {
    void qc.invalidateQueries({ queryKey: INSIGHTS });
    // An insight is also a memory of the person who found it.
    void qc.invalidateQueries({ queryKey: ["memories"] });
  };
}

/** Puts the answer to a change where the page reads it, so that it shows at once. */
function useAnswered() {
  const qc = useQueryClient();
  const refresh = useRefreshInsights();
  return (insight: InsightDetail) => {
    qc.setQueryData(oneKey(insight.id), insight);
    refresh();
  };
}

export interface Decide {
  insight: Pick<Insight, "id" | "version">;
  decision: Decision;
  note?: string;
  replaced_by?: string;
}

/** Approves, declines or marks as outdated. The next one in the list is asked for before, because the change takes this one out of it. */
export function useDecide(of: InsightsOf, state: ListState) {
  const answered = useAnswered();
  return useMutation({
    mutationFn: async ({ insight: { id, version }, ...body }: Decide) => {
      const place = await askPlace(id, listOf(of, state)).catch(() => undefined);
      const insight = await apiFetch<InsightDetail>(at(id, "/decision"), { method: "POST", headers: basedOn(version), body: JSON.stringify(body) });
      return { insight, next: place?.next ?? place?.previous };
    },
    onSuccess: ({ insight }) => answered(insight),
  });
}

export interface Correction {
  text: string;
  kind: InsightKind;
  tables: string[];
}

export function useCorrectInsight() {
  const answered = useAnswered();
  return useMutation({
    mutationFn: ({ insight, ...body }: Correction & { insight: Pick<Insight, "id" | "version"> }) =>
      apiFetch<InsightDetail>(at(insight.id), { method: "PUT", headers: basedOn(insight.version), body: JSON.stringify(body) }),
    onSuccess: answered,
  });
}

export function useTakeBack() {
  const refresh = useRefreshInsights();
  return useMutation({
    mutationFn: (id: string) => apiFetch<{ id: string; undo?: UndoTicket }>(at(id, "/take-back"), { method: "POST" }),
    onSuccess: refresh,
  });
}

export type ManyDecided = BulkResult & { undo?: UndoTicket };

/** Insights by id, each with the version that was on the screen when it was chosen. */
export type Picked = ReadonlyMap<string, string>;

/** Decides about several, each as it was read: one that was corrected since is left out. */
export function useDecideMany() {
  const refresh = useRefreshInsights();
  return useMutation({
    mutationFn: ({ picked, decline }: { picked: Picked; decline?: string }) =>
      apiFetch<ManyDecided>(`${PATH}/bulk`, {
        method: "POST",
        body: JSON.stringify({ action: decline === undefined ? "approve" : "decline", ids: [...picked.keys()], versions: Object.fromEntries(picked), args: decline === undefined ? undefined : { reason: decline } }),
      }),
    onSuccess: refresh,
  });
}

/** Reads one as it is now, and shows it so wherever it is on the screen. */
export function useReadAgain() {
  const answered = useAnswered();
  return async (id: string) => {
    const now = await apiFetch<InsightDetail>(at(id));
    answered(now);
    return now;
  };
}

export const undoOf = (ticket: UndoTicket | undefined) => ticket && (() => undoChange(ticket));

const asked = (path: string, text: string, signal: AbortSignal) => apiFetch<{ items: { reference?: string; id?: string; name?: string; title?: string; path?: string }[]; total: number }>(`${path}${path.includes("?") ? "&" : "?"}${new URLSearchParams({ q: text, per_page: "20" })}`, { signal });

/** Tables a person may name, found by what they type. */
export async function findTables(text: string, signal: AbortSignal): Promise<{ items: PickItem[]; total: number }> {
  const { items, total } = await asked("/catalog/tables/list", text, signal);
  return { items: items.map((t) => ({ id: t.reference!, name: t.name!, detail: t.path })), total };
}

/** Pages and other insights that may say the same, side by side. */
export async function findReplacement(not: string, text: string, signal: AbortSignal): Promise<{ items: PickItem[] }> {
  const [pages, insights] = await Promise.all([asked("/knowledge-pages/list", text, signal), asked(`${PATH}/list?of=everyone`, text, signal)]);
  return {
    items: [
      ...pages.items.map((p) => ({ id: `mcp:knowledge_page:${p.id}`, name: p.title ?? p.name ?? "", group: "Knowledge pages" })),
      ...insights.items.filter((i) => i.id !== not).map((i) => ({ id: `mcp:insight:${i.id}`, name: i.name ?? "", group: "Insights" })),
    ],
  };
}
