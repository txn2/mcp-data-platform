import { Columns3, Table2 } from "lucide-react";

import { apiFetch } from "@/api/portal/client";
import type { ServerList } from "@/api/list";
import type { CatalogRow } from "@/api/portal/hooks/catalogTables";
import type { CatalogTable } from "@/api/portal/hooks/catalogTables";
import { columnRef } from "@/lib/entityRefs";
import { markdownToPlainText } from "@/lib/markdownText";
import type { PickSource } from "@/lib/picker";
import { short } from "../insights/words";

const LINE = 100;
const FOUND = 50;

const findTables = (text: string, signal: AbortSignal) => apiFetch<ServerList<CatalogRow>>(`/catalog/tables/list?q=${encodeURIComponent(text)}&per_page=${FOUND}`, { signal });

/** Tables and operations, with what each is known for. `domains` says which domain a table is in instead. */
export const tableSource = (domains = false): PickSource => ({
  word: ["table", "tables"],
  placeholder: "Search tables",
  search: async (text, signal) => {
    const { items, total } = await findTables(text, signal);
    const said = (row: CatalogRow) => (domains ? (row.domain_name ? `Currently in ${row.domain_name}` : "No domain") : short(markdownToPlainText(row.description), LINE));
    return { items: items.map((row) => ({ id: row.reference, name: row.name, detail: [`${row.connection}: ${row.path}`, said(row)].filter(Boolean).join(". "), icon: Table2 })), total };
  },
});

/** The columns of the table that was chosen. */
export const columnSource = (table: CatalogTable | undefined, loading: boolean, failed: boolean, onRetry: () => void): PickSource => ({
  word: ["column", "columns"],
  placeholder: "Search columns",
  items: (table?.columns ?? []).map((c) => ({ id: columnRef(table!.reference, c.name), name: c.name, detail: short(markdownToPlainText(c.aspects.description), LINE) || c.data_type, icon: Columns3 })),
  loading,
  failed,
  onRetry,
});
