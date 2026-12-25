import { useMutation } from "@tanstack/react-query";

import { apiFetch } from "@/api/admin/client";
import { databasePath } from "./health";

// Running SQL in an application database (#3469).

export interface Answered {
  index: number;
  command: string;
  rows_affected: number;
  columns: { name: string; type: string }[] | null;
  rows: unknown[][] | null;
  /** There are more rows than the connection lets out at once. */
  truncated: boolean;
}

export interface Ran {
  read_only: boolean;
  /** What it changed is in the database. */
  committed: boolean;
  results: Answered[] | null;
  error?: { index: number; code: string; summary: string; detail?: string };
}

export const useRunSql = (name: string) =>
  useMutation({ mutationFn: (asked: { sql: string; read_only: boolean }) => apiFetch<Ran>(`${databasePath(name)}/console`, { method: "POST", body: JSON.stringify(asked) }) });

/** A table or a column, and what stands for it in a query. */
export interface SqlName {
  schema: string;
  table: string;
  column?: string;
  type?: string;
  text: string;
}

export const findNames = (name: string, text: string, signal?: AbortSignal) =>
  apiFetch<{ items: SqlName[] | null; more: boolean }>(`${databasePath(name)}/names?${new URLSearchParams({ q: text })}`, { signal });
