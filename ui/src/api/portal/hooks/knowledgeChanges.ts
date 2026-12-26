import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { useServerList } from "@/api/list";
import type { ListState } from "@/lib/list";
import { apiFetch } from "../client";
import type { InsightStatus, Target } from "./insights";

// Knowledge changesets (#3340): what assistants wrote into pages, tables and
// terms from approved insights, and undoing it.

export type ChangeKind = "page" | "table" | "term" | "tag" | "domain" | "data_product" | "instructions" | "other";
export type ChangeStatus = "in_place" | "changed_later" | "deleted" | "undone";

export interface KnowledgeChange {
  id: string;
  name: string;
  kind: ChangeKind;
  /** How many things it changed beside the one named. */
  more: number;
  /** "Description of amount changed" */
  how: string;
  at: string;
  changed_by: string;
  approved_by: string;
  status: ChangeStatus;
  /** Missing when it can be undone. */
  cannot?: "deleted" | "changed_later" | "prompt" | "old_catalog" | "read_only";
  targets: Target[];
}

export interface ChangePart {
  label: string;
  /** The section of a page. */
  heading?: string;
  before: string;
  after: string;
  /** Tags or owners: a list of words in place of a text. */
  words: boolean;
  added?: string[];
  removed?: string[];
  kept?: string[];
  cut?: boolean;
}

export interface KnowledgeChangeDetail extends KnowledgeChange {
  insights: { id: string; name: string; status: InsightStatus; gone: boolean }[];
  block?: { why: NonNullable<KnowledgeChange["cannot"]>; by?: string; at?: string; change?: string; change_undone?: boolean; prompt?: string };
  undone?: { by: string; at?: string; reason?: string };
  /** trash: undoing moves the new page to Trash. restore: what was there before comes back. */
  undoing: "trash" | "restore";
  parts: ChangePart[];
  parts_total: number;
}

const CHANGES = ["knowledge-changes"] as const;
const PATH = "/knowledge/changes";
const at = (id: string, rest = "") => `${PATH}/${encodeURIComponent(id)}${rest}`;
const oneKey = (id: string) => [...CHANGES, "one", id];

export const useKnowledgeChanges = (state: ListState) => useServerList<KnowledgeChange>({ queryKey: CHANGES, path: `${PATH}/list`, state, people: ["changed_by", "approved_by"] });

export const useKnowledgeChange = (id: string) =>
  useQuery({ queryKey: oneKey(id), queryFn: () => apiFetch<KnowledgeChangeDetail>(at(id)), retry: false });

const MORE = 10;

/** What was changed: the passages that came with the change, and ten more at a time. */
export function useChangeParts({ id, parts, parts_total: total }: KnowledgeChangeDetail) {
  const read = useInfiniteQuery({
    queryKey: [...CHANGES, "parts", id],
    queryFn: ({ pageParam }) => apiFetch<{ parts: ChangePart[]; total: number }>(at(id, `/parts?offset=${pageParam}&limit=${MORE}`)),
    initialPageParam: parts.length,
    getNextPageParam: (_, pages) => {
      const got = parts.length + pages.reduce((n, p) => n + p.parts.length, 0);
      return got < total ? got : undefined;
    },
    enabled: false,
    retry: false,
  });
  const shown = [...parts, ...(read.data?.pages.flatMap((p) => p.parts) ?? [])];
  return { shown, left: total - shown.length, failed: read.isError, loading: read.isFetching, onMore: () => void read.fetchNextPage() };
}

/** What an undone change touched is read again: the page or table, and the insights that wait again. */
export function useUndoKnowledgeChange() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, reason }: { id: string; reason: string }) =>
      apiFetch<KnowledgeChangeDetail & { insights_back: string[] }>(at(id, "/undo"), { method: "POST", body: JSON.stringify({ reason }) }),
    onSuccess: (change) => qc.setQueryData(oneKey(change.id), change),
    onSettled: () => {
      for (const queryKey of [CHANGES, ["insights"], ["knowledge-pages"], ["knowledge-page"], ["catalog"], ["memories"]]) void qc.invalidateQueries({ queryKey });
    },
  });
}
