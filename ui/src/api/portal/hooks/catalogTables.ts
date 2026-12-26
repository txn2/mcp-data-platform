import { useQuery, useQueryClient } from "@tanstack/react-query";

import { basedOn } from "@/api/changes";
import { useServerList } from "@/api/list";
import type { ListState } from "@/lib/list";
import type { AspectName, Aspects, Change, Dataset, Owner, SchemaDocument } from "../catalog";
import { apiFetch } from "../client";

// The tables and API operations of the data catalog, and what is written
// about them (#3342, #3343).

export interface CatalogRow {
  reference: string;
  connection_kind: string;
  connection: string;
  /** "sales.receipts_daily", without the connection. */
  path: string;
  name: string;
  /** "table", "view", or what a service calls its operations. */
  type: string;
  description?: string;
  tags: string[];
  owners: Owner[];
  domain?: string;
  domain_name?: string;
  columns: number;
  columns_described: number;
  same_name?: boolean;
  /** Columns that a search is in, five of them at most. */
  found_columns?: { reference: string; name: string; description?: string }[];
  found_columns_total?: number;
  /** The last look at its connection did not find it. */
  removed_at?: string;
}

export interface PartVersion {
  version?: string;
  changed_by?: string;
  changed_at?: string;
}

/** Who wrote each part last. A part that nobody wrote is left out. */
export type PartVersions = Partial<Record<AspectName, PartVersion>>;

export interface CatalogTable extends Dataset {
  versions?: PartVersions;
  column_versions?: Record<string, PartVersions>;
  /** When the portal last looked at the connection. */
  scanned_at?: string;
}

/** The version a save goes with. */
export const versionOf = (versions: Partial<Record<string, PartVersion>> | undefined, part: string): string => versions?.[part]?.version ?? "0";

const CATALOG = ["catalog"] as const;
const enc = encodeURIComponent;

export const useCatalogTables = (state: ListState) =>
  useServerList<CatalogRow, { writable: boolean }>({ queryKey: [...CATALOG, "tables"], path: "/catalog/tables/list", state, people: ["owner"] });

export const readTable = (reference: string) => apiFetch<CatalogTable>(`/catalog/dataset?ref=${enc(reference)}`);

export const useCatalogTable = (reference: string) =>
  useQuery({ queryKey: [...CATALOG, "dataset", reference], queryFn: () => readTable(reference) });

const readHistory = (reference: string) => apiFetch<{ changes: Change[] | null }>(`/catalog/history?ref=${enc(reference)}`).then((r) => r.changes ?? []);

export const useTableHistory = (reference: string) =>
  useQuery({ queryKey: [...CATALOG, "history", reference], queryFn: () => readHistory(reference) });

export const useSchemaText = (reference: string, enabled: boolean) =>
  useQuery({ queryKey: [...CATALOG, "schema-document", reference], enabled, queryFn: () => apiFetch<SchemaDocument>(`/catalog/schema-document?ref=${enc(reference)}`) });

export interface Suggestion {
  value: string;
  count: number;
}

/** Names of facts, or headings of notes, that other tables have. */
export const useSuggestions = (what: "facts" | "headings") =>
  useQuery({ queryKey: [...CATALOG, "suggestions", what], queryFn: () => apiFetch<{ items: Suggestion[] }>(`/catalog/suggestions?what=${what}`).then((r) => r.items) });

/**
 * What is written on one table shows in the lists, in its history, and on each
 * tag, term and domain it has, so all of the catalog is read again.
 */
export function useCatalogRefresh() {
  const qc = useQueryClient();
  return () => qc.invalidateQueries({ queryKey: CATALOG });
}

export interface ItemChange {
  reference: string;
  aspect: AspectName;
  action: "add" | "set" | "remove";
  item: unknown;
  was?: unknown;
}

interface Written {
  versions: PartVersions;
}

const post = <T,>(path: string, body: unknown) => apiFetch<T>(path, { method: "POST", body: JSON.stringify(body) });

/** Adds, changes or takes off one entry, and leaves the others as they are. */
export const changeItem = (change: ItemChange) => post<Written & { value: unknown }>("/catalog/item", change);

/** What takes a change of one entry back. */
export function opposite(change: ItemChange): ItemChange {
  if (change.action === "set") return { ...change, item: change.was, was: change.item };
  return { ...change, action: change.action === "add" ? "remove" : "add", was: undefined };
}

/** Writes several parts at once: all of them, or none. */
export const writeParts = (reference: string, aspects: Partial<Aspects>, versions: Partial<Record<AspectName, string>>) =>
  apiFetch<Written>("/catalog/aspects", { method: "PUT", body: JSON.stringify({ reference, aspects, versions }) });

/** Writes one whole part. Null clears it. */
export const writePart = (reference: string, aspect: AspectName, value: unknown, version: string) =>
  apiFetch<Change>("/catalog/aspect", { method: "PUT", headers: basedOn(version), body: JSON.stringify({ reference, aspect, value }) });

/** Takes one change back. `everything` also undoes what a merge of two tags brought. */
export const putBack = (reference: string, change_id: string, everything?: boolean) =>
  post<Written>("/catalog/put-back", { reference, change_id, everything });

/** Takes the last change of a thing back again, such as after "Put the old one back". */
export async function putNewestBack(reference: string): Promise<void> {
  const [newest] = await readHistory(reference);
  if (newest) await putBack(reference, newest.id);
}
