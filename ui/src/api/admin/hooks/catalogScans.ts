import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { basedOn, toastWithUndo } from "@/api/changes";
import { listQuery, useServerList, useSteps } from "@/api/list";
import type { ListState } from "@/lib/list";
import type { OpenRow } from "@/lib/useListAddress";
import { apiFetch } from "../client";

// The scans that fill the data catalog (#3454): what the last one of each
// connection did, how often they run and what they leave out.

export type ScanKind = "trino" | "api" | "graphql";
export type ScanResult = "failed" | "partly" | "nothing" | "new" | "complete";

export interface ConnectionName {
  connection_kind: ScanKind;
  connection: string;
}

export interface ScannedConnection extends ConnectionName {
  /** "trino/warehouse", as the address names it. */
  id: string;
  result: ScanResult;
  found: number;
  removed: number;
  error?: string;
  unread: { path: string; error: string }[];
  started_at?: string;
  finished_at?: string;
  took_seconds: number;
  /** What earlier scans found, after one that failed. */
  kept: number;
  scanning?: "reading" | "waiting";
  left_out: string[];
}

export interface ScanStanding {
  state: { started_at?: string; finished_at?: string; next_at: string; everything: boolean };
  running?: { everything: boolean; finished: number; total: number };
  scan_interval: string;
}

const SCANS = ["catalog", "scans"] as const;
const SETTINGS = ["catalog", "settings"] as const;
const LIST = "/catalog/scans/list";
const WHILE_RUNNING = 3_000;
const OTHERWISE = 60_000;

export const nameId = ({ connection_kind, connection }: ConnectionName) => `${connection_kind}/${connection}`;

/** The connection an address names. */
function readName(id: string): ConnectionName {
  const [kind = "", ...rest] = id.split("/");
  return { connection_kind: kind as ScanKind, connection: rest.join("/") };
}

export const useScans = (state: ListState) =>
  useServerList<ScannedConnection, ScanStanding>({
    queryKey: SCANS,
    path: LIST,
    rows: { in: "items", id: nameId },
    state,
    admin: true,
    refetchInterval: (answer) => (answer?.running ? WHILE_RUNNING : OTHERWISE),
  });

/** The file with every connection that the list has, not only one page of it. */
export const scansFile = (state: ListState) => `${LIST}/export?${listQuery({ ...state, page: 1 })}`;

const readScans = async (query: Record<string, string>, signal?: AbortSignal) => {
  const answer = await apiFetch<{ items: Omit<ScannedConnection, "id">[]; total: number }>(`${LIST}?${new URLSearchParams({ per_page: "200", ...query })}`, { signal });
  return { ...answer, items: answer.items.map((row) => ({ ...row, id: nameId(row) })) };
};

/** The connections that can be scanned, by the words of their name. */
export const findScanned = (words: string, signal: AbortSignal) => readScans({ q: words, sort: "name" }, signal);

/** One connection beside the list. The list is asked for it by name, since it may not be on the page. */
export function useScannedConnection(state: ListState, open: OpenRow, list: ReturnType<typeof useScans>) {
  const here = list.rows.find((r) => r.id === open.id);
  const { connection, connection_kind: kind } = readName(open.id ?? "");
  const read = useQuery({
    queryKey: [...SCANS, "one", open.id],
    queryFn: async () => (await readScans({ q: connection, "f.kind": kind })).items.find((r) => r.id === open.id) ?? null,
    enabled: open.id !== null && list.load !== "loading" && !here,
  });
  const item = here ?? read.data ?? undefined;
  const load = () => {
    if (item) return undefined;
    if (read.isError) return "failed" as const;
    return read.data === null ? ("gone" as const) : ("loading" as const);
  };
  return { item, load: load(), onAgain: () => void read.refetch(), steps: useSteps({ open, list, state }), onClose: open.onClose };
}

/** Whether no scan has run yet, so that the catalog holds nothing an import could describe. */
export function useNothingScanned(): boolean {
  const { data } = useQuery({ queryKey: [...SCANS, "ran"], queryFn: () => apiFetch<ScanStanding>(`${LIST}?per_page=1`) });
  return data !== undefined && !data.state.started_at;
}

/** Asks for a scan of one connection, or of all of them. */
export function useStartScan() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (one: ConnectionName | null) =>
      apiFetch<{ status: string }>("/catalog/scans", { method: "POST", body: one ? JSON.stringify({ connection_kind: one.connection_kind, connection: one.connection }) : undefined }),
    onSuccess: () => client.invalidateQueries({ queryKey: SCANS }),
  });
}

export interface CatalogPart {
  entry: string;
  level: "catalog" | "schema" | "table" | "operation" | "description" | "queries" | "mutations" | "query" | "mutation" | "group" | string;
  /** How many tables or operations it holds. */
  found: number;
}

/** What the last scan found of a connection, the widest parts first. */
export const findParts = ({ connection_kind, connection }: ConnectionName, words: string, signal?: AbortSignal) =>
  apiFetch<{ items: CatalogPart[]; total: number }>(`/catalog/scans/parts?${new URLSearchParams({ kind: connection_kind, connection, q: words })}`, { signal });

export interface Exclusion extends ConnectionName {
  entries: string[];
}

export interface ScanSettings {
  scan_interval: string;
  exclusions: Exclusion[];
  updated_by?: string;
  updated_at?: string;
  version?: string;
  next_at: string;
  deleted_connections: ConnectionName[];
}

export const useScanSettings = () => useQuery({ queryKey: SETTINGS, queryFn: () => apiFetch<ScanSettings>("/catalog/settings") });

const put = ({ scan_interval, exclusions }: Pick<ScanSettings, "scan_interval" | "exclusions">, version?: string) =>
  apiFetch<ScanSettings>("/catalog/settings", { method: "PUT", headers: basedOn(version), body: JSON.stringify({ scan_interval, exclusions }) });

/** Saves one change of the settings, and offers to take it back. Fails when another administrator saved since. */
export function useSaveScanSettings() {
  const client = useQueryClient();
  const refresh = () => Promise.all([client.invalidateQueries({ queryKey: SETTINGS }), client.invalidateQueries({ queryKey: SCANS })]);
  return useMutation({
    mutationFn: async ({ was, change }: { was: ScanSettings; change: Partial<Pick<ScanSettings, "scan_interval" | "exclusions">>; said: (saved: ScanSettings) => string }) => put({ ...was, ...change }, was.version),
    onSuccess: (saved, { was, said }) => {
      client.setQueryData(SETTINGS, saved);
      toastWithUndo(said(saved), () => put(was, saved.version), () => void refresh());
      void client.invalidateQueries({ queryKey: SCANS });
    },
    onError: () => void refresh(),
  });
}
