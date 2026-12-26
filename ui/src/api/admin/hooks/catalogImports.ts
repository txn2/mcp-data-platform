import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { listQuery, useServerList, useSteps } from "@/api/list";
import type { ListState } from "@/lib/list";
import type { OpenRow } from "@/lib/useListAddress";
import { apiFetch } from "../client";

// Imports from DataHub into the data catalog (#3456).

export type ImportStatus = "running" | "finished" | "failed" | "stopped" | "interrupted";
export type SkipCode = "not_cataloged" | "not_scanned" | "tableau" | "not_imported" | "unsupported" | "kept" | "no_column" | "unreadable" | "invalid";

export interface ImportReport {
  definitions: Record<string, number>;
  datasets: { read: number; imported: number; from_removed: number; skipped: number };
  aspects_written: number;
  aspects_unchanged: number;
  aspects_kept: number;
  lineage_edges: number;
  skipped_by_code: Partial<Record<SkipCode, number>>;
  rewrite?: { rewritten: Record<string, number>; unmapped: number };
}

export interface DataHubImport {
  id: string;
  source_url: string;
  started_by: string;
  started_at: string;
  finished_at?: string;
  status: ImportStatus;
  stopped_by?: string;
  progress?: { step: number; steps: number; detail: "definitions" | "datasets" | "references"; done: number; total: number };
  report?: ImportReport;
  error?: string;
  not_imported: number;
  /** The portal starts it again by itself after its next scan. */
  starts_again: boolean;
}

const IMPORTS = ["catalog", "imports"] as const;
const WHILE_RUNNING = 3_000;

export const useImports = (state: ListState) =>
  useServerList<DataHubImport, { configured?: string; configured_imported: boolean }>({
    queryKey: IMPORTS,
    path: "/catalog/imports/list",
    state,
    admin: true,
    people: ["started_by"],
    refetchInterval: (answer) => (answer?.items.some((r) => r.status === "running") ? WHILE_RUNNING : false),
  });

/** One import beside the list, followed while it runs. */
export function useImport(state: ListState, open: OpenRow, list: ReturnType<typeof useImports>) {
  const read = useQuery({
    queryKey: [...IMPORTS, "one", open.id],
    queryFn: () => apiFetch<DataHubImport>(`/catalog/imports/${encodeURIComponent(open.id!)}`),
    enabled: open.id !== null,
    refetchInterval: (q) => (q.state.data?.status === "running" ? WHILE_RUNNING : false),
  });
  const load = () => {
    if (read.data) return undefined;
    if (!read.isError) return "loading" as const;
    return (read.error as { status?: number }).status === 404 ? ("gone" as const) : ("failed" as const);
  };
  return { item: read.data, load: load(), onAgain: () => void read.refetch(), steps: useSteps({ open, list, state }), onClose: open.onClose };
}

/**
 * Starts an import. Without an address it is the DataHub in the configuration.
 * The token goes to the server and is kept nowhere, so this is no mutation:
 * the page would remember what it was called with.
 */
export function useStartImport() {
  const client = useQueryClient();
  return async (from: { url?: string; token?: string }) => {
    const started = await apiFetch<DataHubImport>("/catalog/imports", { method: "POST", body: JSON.stringify(from) });
    void client.invalidateQueries({ queryKey: IMPORTS });
    return started;
  };
}

export function useStopImport() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => apiFetch<{ status: string }>(`/catalog/imports/${encodeURIComponent(id)}/stop`, { method: "POST" }),
    onSettled: () => client.invalidateQueries({ queryKey: IMPORTS }),
  });
}

export interface SkippedItem {
  position: number;
  /** What DataHub calls it: "dataset". */
  kind: string;
  name: string;
  urn: string;
  code: SkipCode;
  reason: string;
  aspect?: string;
  /** Where a link stands that could not be changed. */
  place?: { kind: string; id: string; name: string };
}

const AT_ONCE = 50;

/** What an import left out, a part at a time. */
export const useSkipped = (id: string, words: string, code: SkipCode | null) =>
  useInfiniteQuery({
    queryKey: [...IMPORTS, "skipped", id, words, code],
    initialPageParam: 1,
    queryFn: ({ pageParam }) => {
      const query = new URLSearchParams({ q: words, page: String(pageParam), per_page: String(AT_ONCE) });
      if (code) query.set("f.code", code);
      return apiFetch<{ items: SkippedItem[]; total: number }>(`/catalog/imports/${encodeURIComponent(id)}/skipped?${query}`);
    },
    getNextPageParam: (last, _all, page) => (page * AT_ONCE < last.total ? page + 1 : undefined),
  });

/** The file with every import that the list has, not only one page of it. */
export const importsFile = (state: ListState) => `/catalog/imports/list/export?${listQuery({ ...state, page: 1 })}`;

/** The file with everything an import left out. */
export const skippedPath = (id: string) => `/catalog/imports/${encodeURIComponent(id)}/skipped.csv`;
