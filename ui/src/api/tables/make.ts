import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { basePath, invalidateCorrectedSource, invalidateScratchTables, tableFetch, tablesKey } from "./hooks";
import type { TableRegistration, TableSourceKind } from "./types";

// Making a table from a file, and keeping it (#3353, #3364).

const TABLES = "/api/v1/tables";
const one = (id: string) => `${TABLES}/${encodeURIComponent(id)}`;

/** Where a table can go. With a reason, it cannot. */
export interface TablePlace {
  name: string;
  catalog?: string;
  schema?: string;
  reason?: string;
}

export function useTablePlaces(enabled = true) {
  return useQuery({
    queryKey: ["table-places"],
    queryFn: () => tableFetch<{ connections: TablePlace[] }>(`${TABLES}/connections`).then((r) => r.connections ?? []),
    enabled,
    staleTime: 5 * 60 * 1000,
  });
}

export interface NameAnswer {
  available: boolean;
  /** Why it is not. */
  reason?: string;
  full_name?: string;
  /** A table of the reader's own that the new one takes the place of. */
  replaces?: string;
}

export function useNameAvailable(connection: string, name: string) {
  return useQuery({
    queryKey: ["table-name", connection, name],
    queryFn: () => tableFetch<NameAnswer>(`${TABLES}/name-available?${new URLSearchParams({ connection, name })}`),
    enabled: connection !== "" && name !== "",
    staleTime: 10_000,
  });
}

export interface FirstLines {
  format: "csv" | "jsonl" | "parquet";
  records?: string[][];
  /** Why it could not be read further. */
  problem?: string;
}

export function useFirstLines(kind: TableSourceKind, id: string) {
  return useQuery({
    queryKey: ["table-first-lines", kind, id],
    queryFn: () => tableFetch<FirstLines>(`${TABLES}/files/${kind}/${encodeURIComponent(id)}/preview`),
    staleTime: 0,
    enabled: id !== "",
  });
}

export interface TableWanted {
  connection: string;
  table_name: string;
  header?: boolean;
  /** All of them in order, each "name TYPE". */
  columns?: string[];
  follow: boolean;
  /** Save a corrected version of the file first. */
  repair?: boolean;
}

/** What changes about a file with its tables: them, the list of all, and with a correction the file. */
function useAfterTables(kind: TableSourceKind, id: string) {
  const qc = useQueryClient();
  return (corrected = false) => {
    void qc.invalidateQueries({ queryKey: tablesKey(kind, id) });
    void qc.invalidateQueries({ queryKey: ["table-name"] });
    invalidateScratchTables(qc);
    if (corrected) invalidateCorrectedSource(qc, kind, id);
  };
}

export function useMakeTable(kind: TableSourceKind, id: string) {
  const after = useAfterTables(kind, id);
  return useMutation({
    mutationFn: (wanted: TableWanted) => tableFetch<TableRegistration>(basePath(kind, id), { method: "POST", body: JSON.stringify(wanted) }),
    onSettled: (_made, _error, wanted) => after(wanted.repair),
  });
}

export function useKeepTable(kind: TableSourceKind, id: string) {
  const after = useAfterTables(kind, id);
  const settled = { onSettled: () => after() };
  return {
    update: useMutation({ mutationFn: (table: string) => tableFetch(`${one(table)}/update`, { method: "POST", body: "{}" }), ...settled }),
    follow: useMutation({ mutationFn: ({ table, follows }: { table: string; follows: boolean }) => tableFetch(one(table), { method: "PATCH", body: JSON.stringify({ follows }) }), ...settled }),
    drop: useMutation({ mutationFn: (table: string) => tableFetch(one(table), { method: "DELETE" }), ...settled }),
  };
}
