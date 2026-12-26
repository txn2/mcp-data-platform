import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";

import { apiFetchAt } from "@/api/admin/client";
import { basedOn } from "@/api/changes";
import { useServerList } from "@/api/list";
import type { ListState } from "@/lib/list";
import { invalidateCorrectedSource, invalidateScratchTables } from "./hooks";
import type { ScratchSourceKind, TableFormat } from "./types";

// Scratch tables as their list and their pages show them (#3430, #3432).

export type TableState = "ok" | "live" | "pinned" | "older" | "stuck" | "making" | "updating" | "failed" | "file_gone";

export interface ScratchRow {
  id: string;
  name: string;
  /** What a query calls it. */
  full_name: string;
  connection: string;
  source: { kind: ScratchSourceKind; id: string; name: string; missing: boolean; may_open: boolean };
  state: TableState;
  /** The version of the file that it shows. 0 when that is not known. */
  version: number;
  newest_version: number;
  follows: boolean;
  /** How far it is, while it is made or updated. */
  percent?: number;
  /** Why it could not be made or updated. */
  reason?: string;
  /** A corrected version of its file would update it. */
  may_correct: boolean;
  /** 0 while they are not known. */
  columns: number;
  made_by: string;
  made_at: string;
  /** The reader may update, change and remove it. */
  may_change: boolean;
}

export interface ScratchColumn {
  name: string;
  type: string;
}

export interface ScratchDetail extends ScratchRow {
  description?: string;
  format?: TableFormat;
  declared_columns: ScratchColumn[];
  header_line: boolean;
  /** Somebody gave the names and types. */
  own_columns: boolean;
  /** Made before columns had types. */
  all_text: boolean;
  corrects_file: boolean;
  /** Why it reads a converted copy of its file. */
  copy_reason?: string;
  rows?: number;
  sql?: string;
  base_version: string;
  used_by: ScratchUses;
}

/** The automations and prompts whose text has the name of the table. */
export interface ScratchUses {
  data: { kind: "automation" | "prompt"; id: string; name: string; href: string; /** When an automation starts by itself, in words. */ schedules?: string[] }[];
  /** `data` and `hidden` together. */
  total: number;
  /** What the reader cannot open: the next two together. */
  hidden: number;
  hidden_automations: number;
  hidden_prompts: number;
}

const LIST = ["scratch-tables"] as const;
const ONE = "scratch-table";
const LOOK_AGAIN = 3000;

const ask = <T,>(path: string, init?: RequestInit) => apiFetchAt<T>("/api/v1", `/tables${path}`, init);
const at = (id: string, more = "") => `/${encodeURIComponent(id)}${more}`;

/** It changes by itself until it is ready. */
export const isBeingMade = ({ state }: ScratchRow) => state === "making" || state === "updating";

export const useScratchList = (state: ListState) =>
  useServerList<ScratchRow>({ queryKey: LIST, base: "/api/v1", path: "/tables/list", state, people: ["made_by"], refetchInterval: (answer) => (answer?.items.some(isBeingMade) ? LOOK_AGAIN : false) });

export const readTable = (id: string) => ask<ScratchDetail>(at(id, "/detail"));

export function useScratchDetail(id: string, enabled = true) {
  return useQuery({
    queryKey: [ONE, id],
    queryFn: () => readTable(id),
    refetchInterval: ({ state: { data } }) => (data && isBeingMade(data) ? LOOK_AGAIN : false),
    retry: false,
    enabled,
  });
}

export interface FirstRows {
  columns: ScratchColumn[];
  rows: (string | null)[][];
  /** Absent when they could not be counted in time. */
  total?: number;
}

/** The first rows, read again when the table changed. They run a query. */
export function useFirstRows({ id, base_version }: ScratchDetail, enabled: boolean) {
  return useQuery({ queryKey: [ONE, id, "rows", base_version], queryFn: () => ask<FirstRows>(at(id, "/rows")), enabled, retry: false });
}

/** Everything that names the table is read again, and its file where that was corrected. */
export function againTables(qc: QueryClient, row?: ScratchRow, corrected = false) {
  invalidateScratchTables(qc);
  void qc.invalidateQueries({ queryKey: ["table-reconcile"] });
  const kind = row?.source.kind;
  if (!row || !kind || kind === "webhook") return;
  void qc.invalidateQueries({ queryKey: ["tables", kind, row.source.id] });
  if (corrected) invalidateCorrectedSource(qc, kind, row.source.id);
}

export interface TableChange {
  follows?: boolean;
  corrects_file?: boolean;
  header_line?: boolean;
  /** All of them in the order of the file. None goes back to those of the file. */
  columns?: ScratchColumn[];
}

export const changeTable = (id: string, change: TableChange, version?: string) => ask<ScratchDetail>(at(id), { method: "PATCH", headers: basedOn(version), body: JSON.stringify(change) });
export const updateTable = (id: string, correct = false, version?: string) => ask<ScratchDetail>(at(id, "/update"), { method: "POST", headers: basedOn(version), body: JSON.stringify(correct ? { correct_file: true } : {}) });
export const removeTable = (id: string, version?: string) => ask<{ id: string; left: boolean }>(at(id), { method: "DELETE", headers: basedOn(version) });

/** Does one thing to a table and reads what changed again. */
export function useOnTable<V, R>(row: ScratchRow | undefined, run: (value: V) => Promise<R>, corrected = false) {
  const qc = useQueryClient();
  return useMutation({ mutationFn: run, onSettled: () => againTables(qc, row, corrected) });
}

/** The place in the file why a table could not be made. */
export function placeOf(error: unknown): { line?: number; column?: string } {
  const body = (error as { body?: { line?: number; column?: string } } | null)?.body;
  return { line: body?.line, column: body?.column };
}

export interface TableFile {
  kind: "resource" | "asset";
  id: string;
  name: string;
  file_name?: string;
  folder?: string;
  size_bytes: number;
  changed_at: string;
  format?: TableFormat;
  /** Why it cannot be a table. */
  reason?: string;
}

/** The files that can be a table, the newest first. */
export const findTableFiles = (text: string, signal?: AbortSignal) => ask<{ items: TableFile[]; more: boolean }>(`/files?${new URLSearchParams({ q: text })}`, { signal });
