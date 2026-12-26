import { useQuery } from "@tanstack/react-query";

import { apiFetch } from "@/api/portal/client";
import { findTables } from "@/api/portal/hooks/insights";
import type { PickSource } from "@/lib/picker";
import { useDebounced } from "@/lib/useDebounced";

// The tables and columns a query can name, from the catalog (#3443).

export const tableSource: PickSource = {
  word: ["table", "tables"],
  placeholder: "Search tables",
  search: async (text, signal) => {
    const { items, total } = await findTables(text, signal);
    // The whole name is what goes into the query.
    return { items: items.map((t) => ({ ...t, id: t.detail || t.name })), total };
  },
};

export interface TableColumns {
  table: string;
  columns: string[];
}

const MOST = 2;

/** "warehouse.sales.orders" after FROM or JOIN. */
const tablesIn = (sql: string): string[] => [...new Set([...sql.matchAll(/\b(?:from|join)\s+("?[\w$]+"?(?:\."?[\w$]+"?){2})/gi)].map((m) => m[1]!.replace(/"/g, "")))].slice(0, MOST);

async function columnsOf(path: string, signal: AbortSignal): Promise<TableColumns | null> {
  const { items } = await findTables(path, signal);
  const table = items.find((t) => t.detail === path);
  if (!table) return null;
  const { items: columns } = await apiFetch<{ items: { name: string }[] }>(`/catalog/dataset/columns/list?${new URLSearchParams({ ref: table.id, per_page: "200" })}`, { signal });
  return { table: path.split(".").pop()!, columns: columns.map((c) => c.name) };
}

/** The columns of the tables a query names. A table the catalog does not know has none to offer. */
export function useColumnsOf(sql: string): TableColumns[] {
  const tables = useDebounced(tablesIn(sql).join(" "), 500);
  const { data } = useQuery({
    queryKey: ["catalog", "columns-of", tables],
    queryFn: ({ signal }) => Promise.all(tables.split(" ").map((t) => columnsOf(t, signal).catch(() => null))),
    enabled: tables !== "",
    staleTime: 300_000,
  });
  return (tables ? data ?? [] : []).filter((t) => t !== null);
}
