import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { basedOn, toastWithUndo, undoChange, type BulkResult, type UndoTicket } from "@/api/changes";
import { useServerList } from "@/api/list";
import type { ListState } from "@/lib/list";
import { useDebounced } from "@/lib/useDebounced";
import { apiFetch } from "../client";
import type { APIChangeOp, APIChangedOp } from "./apiChanges";

// API catalogs (#3457, #3458): each holds the descriptions of an API, and
// connections use it to offer the operations of that API.

/** What needs work comes first. */
export type CatalogState = "search_failed" | "change_waits" | "not_checked" | "no_description" | "no_operations" | "search_waiting" | "search_preparing" | "ready";
export type DescriptionFormat = "openapi" | "swagger" | "wsdl" | "graphql";

export interface CatalogConnection {
  kind: string;
  name: string;
  /** It is set in the configuration file of the server. */
  file?: boolean;
}

export interface Catalog {
  id: string;
  name: string;
  /** Of the API, such as "3" or "2026-12". It may be empty. */
  version?: string;
  description?: string;
  state: CatalogState;
  operations: number;
  descriptions: number;
  formats: DescriptionFormat[];
  connections: CatalogConnection[];
  added_by?: string;
  added_at: string;
  changed_by?: string;
  changed_at?: string;
  /** It belongs to the portal, which renews it at every start. */
  portal?: boolean;
  /** Changes with every save. */
  revision: string;
}

/** What the text of a description says about itself. */
export interface DescriptionSays {
  title?: string;
  version?: string;
  summary?: string;
  /** In words: "OpenAPI 3.0", "WSDL, changed to OpenAPI by the portal". */
  format: string;
  example?: { method: string; url?: string; path: string };
}

export interface ApiDescription {
  name: string;
  /** What people and assistants see: what was typed here, or what the text says. */
  title: string;
  summary?: string;
  own_title?: string;
  own_summary?: string;
  says: DescriptionSays;
  state: CatalogState;
  source: "url" | "file" | "text" | "portal";
  url?: string;
  /** Added before every path. */
  base_path?: string;
  format: DescriptionFormat;
  operations: number;
  in_use_since: string;
  search: { state: "ready" | "waiting" | "preparing" | "failed" | "off"; done: number; tries?: number; error?: string };
  /** A change at the vendor that nobody has decided about. */
  waiting?: { id: string; at: string; from_version?: string; to_version?: string; removed: number; changed: number; outdated: number; added: number; in_place_of?: string };
  looks?: { every_seconds: number; ask_first: boolean; next?: string; last?: string; error?: string; /** Where the vendor of a file publishes it. */ vendor_url?: string };
  revision: string;
}

export interface CatalogVersion {
  id: string;
  version?: string;
  operations: number;
  connections: number;
}

export interface OneCatalog extends Catalog {
  api_descriptions: ApiDescription[];
  /** The other versions of the same API. */
  versions: CatalogVersion[];
  /** The knowledge of a vendor is set up. */
  knowledge: boolean;
}

/** Something in the portal that calls operations of a description. */
export interface OperationUse {
  kind: "script" | "endpoint" | "prompt";
  id: string;
  name: string;
  operations: number;
}

export interface Difference {
  from_version?: string;
  to_version?: string;
  added: APIChangeOp[];
  removed: APIChangeOp[];
  changed: APIChangedOp[];
  deprecated: APIChangeOp[];
  truncated?: boolean;
  used_by?: OperationUse[];
  used_operations?: number;
}

/** What was found in a description before it is saved. */
export interface ReadDescription extends DescriptionSays {
  kind: DescriptionFormat;
  operations: number;
  /** Against the one in use. Missing for formats the portal cannot compare. */
  difference?: Difference;
}

export type DescriptionSource = { url: string } | { content: string; file?: boolean };

export interface DescriptionSettings {
  title?: string;
  summary?: string;
  base_path?: string;
  every_seconds?: number;
  ask_first?: boolean;
  vendor_url?: string;
}

const KEY = ["api-catalogs"] as const;
const BASE = "/api-catalogs";
const at = (id: string, rest = "") => `${BASE}/${encodeURIComponent(id)}${rest}`;
const descriptionAt = (id: string, name: string, rest = "") => at(id, `/specs/${encodeURIComponent(name)}${rest}`);
const send = (method: string, body?: object, revision?: string): RequestInit => ({ method, headers: basedOn(revision), body: body && JSON.stringify(body) });

export const useCatalogs = (state: ListState) =>
  useServerList<Catalog, { by_meaning: boolean }>({ queryKey: KEY, path: `${BASE}/list`, rows: { in: "catalogs", id: (c) => c.id }, state, admin: true });

const PREPARING = new Set<CatalogState>(["search_waiting", "search_preparing"]);
const LOOKS_AGAIN = 5_000;

export const readCatalog = (id: string) => apiFetch<OneCatalog>(at(id, "/detail"));

/** One catalog with its descriptions, read again while its search is prepared. */
export const useCatalog = (id: string) =>
  useQuery({
    queryKey: [...KEY, "one", id],
    queryFn: () => readCatalog(id),
    refetchInterval: ({ state: { data } }) => (data?.api_descriptions.some((d) => PREPARING.has(d.state)) ? LOOKS_AGAIN : false),
  });

export interface NameAnswer {
  available: boolean;
  field?: "name" | "version" | "id";
  reason?: string;
  /** How many catalogs have this name already. */
  versions: number;
  /** The ID it would get. */
  id: string;
}

/** Whether a name and a version are free, asked while they are typed. */
export function useNameAnswer({ name, version, id = "", except = "", enabled }: { name: string; version: string; id?: string; except?: string; enabled: boolean }) {
  const query = new URLSearchParams({ name: name.trim(), version: version.trim(), ...(id && { id }), ...(except && { except }) }).toString();
  const typed = useDebounced(query, 300);
  const read = useQuery({ queryKey: [...KEY, "name", typed], queryFn: () => apiFetch<NameAnswer>(`${BASE}/name-available?${typed}`), enabled: enabled && name.trim() !== "" });
  return typed === query ? read.data : undefined;
}

/** Reads a description without saving it, and compares it with the one in use where `catalog` and `spec` name it. */
export const useReadDescription = () =>
  useMutation({ mutationFn: (input: DescriptionSource & { catalog?: string; spec?: string }) => apiFetch<ReadDescription>(`${BASE}/read-description`, send("POST", input)) });

/** Everything that shows a catalog, its operations or its connections reads again. */
function useRefresh() {
  const qc = useQueryClient();
  return () => void Promise.all([KEY, ["api-browse"], ["connections"]].map((queryKey) => qc.invalidateQueries({ queryKey })));
}

/** A change that answers with the whole catalog. */
function useCatalogChange<I>(run: (input: I) => Promise<OneCatalog>) {
  const qc = useQueryClient();
  const refresh = useRefresh();
  return useMutation({
    mutationFn: run,
    onSuccess: (catalog) => {
      qc.setQueryData([...KEY, "one", catalog.id], catalog);
      refresh();
    },
  });
}

export interface NewCatalog {
  name: string;
  version: string;
  description: string;
  id?: string;
  api_description?: DescriptionSource & DescriptionSettings;
}

const remove = (id: string) => apiFetch(at(id), { method: "DELETE" });

/** Adds a catalog, with its first description when there is one. */
export function useAddCatalog(said: (c: OneCatalog) => string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (input: NewCatalog) => apiFetch<OneCatalog>(`${BASE}/add`, send("POST", input)),
    onSuccess: (catalog) => {
      refresh();
      toastWithUndo(said(catalog), () => remove(catalog.id), refresh);
    },
  });
}

export type CatalogText = Required<Pick<Catalog, "name" | "version" | "description">>;

export function useEditCatalog() {
  const refresh = useRefresh();
  const save = (catalog: Catalog, text: CatalogText) => apiFetch<OneCatalog>(at(catalog.id), send("PATCH", text, catalog.revision));
  return useMutation({
    mutationFn: async ({ catalog, text }: { catalog: Catalog; text: CatalogText }) => ({ was: catalog, now: await save(catalog, text) }),
    onSuccess: ({ was: { name, version = "", description = "" }, now }) => {
      refresh();
      toastWithUndo("The changes are saved", () => save(now, { name, version, description }), refresh);
    },
  });
}

export const useCopyCatalog = () => useCatalogChange(({ from, version, id }: { from: string; version: string; id?: string }) => apiFetch<OneCatalog>(at(from, "/copy"), send("POST", { version, id })));

/** Takes a copy or a new catalog back. */
export function useTakeBackCatalog() {
  const refresh = useRefresh();
  return { remove, refresh };
}

export function useDeleteCatalog() {
  const qc = useQueryClient();
  const refresh = useRefresh();
  return useMutation({
    mutationFn: remove,
    onSuccess: (_, id) => {
      qc.removeQueries({ queryKey: [...KEY, "one", id] });
      refresh();
    },
    // A connection may use it since the page was read.
    onError: refresh,
  });
}

/** The operations of a catalog that another version of it does not have. */
export const useMissingIn = (id: string, other: string | null) =>
  useQuery({
    queryKey: [...KEY, "missing", id, other],
    queryFn: () => apiFetch<{ total: number; operations: APIChangeOp[]; used_by: OperationUse[] }>(at(id, `/missing-in/${encodeURIComponent(other!)}`)),
    enabled: other !== null,
  });

export function useMoveConnections(said: (moved: BulkResult) => string) {
  const refresh = useRefresh();
  const move = (from: string, to: string, connections: string[]) => apiFetch<BulkResult>(at(from, "/move-connections"), send("POST", { to, connections }));
  return useMutation({
    mutationFn: async ({ from, to, connections }: { from: string; to: string; connections: string[] }) => ({ from, to, moved: await move(from, to, connections) }),
    onSuccess: ({ from, to, moved }) => {
      refresh();
      toastWithUndo(said(moved), moved.applied.length ? () => move(to, from, moved.applied) : undefined, refresh);
    },
  });
}

/* The descriptions of a catalog. */

export type NewDescription = DescriptionSource & DescriptionSettings & { name?: string };

export const useAddDescription = (id: string) => useCatalogChange((input: NewDescription) => apiFetch<OneCatalog>(at(id, "/specs"), send("POST", input)));

const settingsOf = (d: ApiDescription): DescriptionSettings => ({
  ...(d.format !== "graphql" && { title: d.own_title ?? "", summary: d.own_summary ?? "", base_path: d.base_path ?? "", ask_first: d.looks?.ask_first, vendor_url: d.looks?.vendor_url }),
  every_seconds: d.looks?.every_seconds,
});

export function useEditDescription(id: string) {
  const refresh = useRefresh();
  const save = (name: string, settings: DescriptionSettings, revision: string) => apiFetch<OneCatalog>(descriptionAt(id, name), send("PATCH", settings, revision));
  return useMutation({
    mutationFn: async ({ description: d, settings }: { description: ApiDescription; settings: DescriptionSettings }) => ({ was: d, now: await save(d.name, settings, d.revision) }),
    onSuccess: ({ was, now }) => {
      refresh();
      const saved = now.api_descriptions.find((d) => d.name === was.name);
      toastWithUndo("The changes are saved", saved && (() => save(was.name, settingsOf(was), saved.revision)), refresh);
    },
  });
}

export function useReplaceDescription(id: string, said: (d: ApiDescription) => string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async ({ description: d, source }: { description: ApiDescription; source: DescriptionSource }) =>
      ({ was: d, now: await apiFetch<OneCatalog & { undo?: UndoTicket }>(descriptionAt(id, d.name, "/replace"), send("POST", source, d.revision)) }),
    onSuccess: ({ was, now: { undo } }) => {
      refresh();
      toastWithUndo(said(was), undo && (() => undoChange(undo)), refresh);
    },
  });
}

/** What calls the operations of a description, for the question before it is deleted. */
export const useDescriptionUses = (id: string, name: string) =>
  useQuery({ queryKey: [...KEY, "one", id, "uses", name], queryFn: () => apiFetch<{ data: OperationUse[]; total: number }>(descriptionAt(id, name, "/used-by")) });

export function useDeleteDescription(id: string) {
  const refresh = useRefresh();
  return useMutation({ mutationFn: (name: string) => apiFetch(descriptionAt(id, name), { method: "DELETE" }), onSuccess: refresh });
}

/** Prepares the search of a description again, after it failed. */
export function usePrepareSearch(id: string) {
  const refresh = useRefresh();
  return useMutation({ mutationFn: (name: string) => apiFetch(descriptionAt(id, name, "/reembed"), { method: "POST" }), onSuccess: refresh });
}

/** The whole text of a description, read when somebody wants to see it. */
export const useDescriptionText = (id: string, name: string) =>
  useQuery({ queryKey: [...KEY, "one", id, "text", name], queryFn: () => apiFetch<{ content: string }>(descriptionAt(id, name)) });
