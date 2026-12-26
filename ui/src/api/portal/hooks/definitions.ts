import { useQuery } from "@tanstack/react-query";

import type { UndoTicket } from "@/api/changes";
import { useServerList, type ServerList } from "@/api/list";
import type { ListState } from "@/lib/list";
import type { DefinitionKind, DefinitionSummary, DefinitionView } from "../catalog";
import { apiFetch } from "../client";
import type { PartVersion } from "./catalogTables";

// What describes the tables: terms and their groups, tags, domains and data
// products (#3344 to #3348). One page and one set of routes serve all of them.

export interface DefinitionRow extends DefinitionSummary {
  parent_name?: string;
  /** The names of the groups it is in, the widest first. */
  path: string[];
  tables: number;
  columns: number;
  /** Uses on connections this reader has no access to. */
  hidden: number;
  /** false: a tag that is on tables, and that nobody has described. */
  declared: boolean;
  changed_by: string;
  changed_at: string;
}

export interface Like {
  reference: string;
  name: string;
  /** The group it is in. */
  parent?: string;
  parent_name?: string;
  uses: number;
}

export interface OneDefinition extends DefinitionView {
  declared: boolean;
  versions: Partial<Record<"name" | "description" | "parent", PartVersion>>;
  /** Terms with the same name in another group. */
  same_name: Like[];
  /** Names that differ from this one by a letter or two. */
  near: Like[];
  /** The names that stand twice in the group above when this group is deleted. */
  twice_after_delete?: string[];
  /** Tables and columns that a new name changes too, and that this reader does not reach. */
  renamed_unseen?: number;
}

/** A table or a column that has it. */
export interface UseRow {
  reference: string;
  dataset: string;
  name: string;
  column?: string;
  connection: string;
  path: string;
  description?: string;
}

const CATALOG = ["catalog"] as const;
const enc = encodeURIComponent;
const send = <T,>(path: string, method: string, body: unknown) => apiFetch<T>(path, { method, body: JSON.stringify(body) });

const listPath = (kinds: DefinitionKind[]) => `/catalog/definitions/list?${kinds.map((k) => `kind=${k}`).join("&")}`;

export const useDefinitionList = (kinds: DefinitionKind[], state: ListState) =>
  useServerList<DefinitionRow, { writable: boolean }>({ queryKey: [...CATALOG, "definition-list"], path: listPath(kinds), state, people: ["changed_by"] });

/** Definitions by a part of their name or meaning, for a picker. */
export const findDefinitions = (kinds: DefinitionKind[], text: string, signal: AbortSignal) =>
  apiFetch<ServerList<DefinitionRow>>(`${listPath(kinds)}&q=${enc(text)}&per_page=50`, { signal });

export const readDefinition = (reference: string) => apiFetch<OneDefinition>(`/catalog/definition?ref=${enc(reference)}`);

export const useOneDefinition = (reference: string) =>
  useQuery({ queryKey: [...CATALOG, "definition", reference], queryFn: () => readDefinition(reference) });

export const useDefinitionUses = (reference: string, state: ListState, perPage: number) =>
  useServerList<UseRow, { hidden: number }>({ queryKey: [...CATALOG, "uses", reference], path: `/catalog/definition/uses/list?ref=${enc(reference)}`, state, perPage });

export interface NamePlace {
  kind: DefinitionKind;
  name: string;
  parent?: string;
  /** The one that is being renamed. */
  except?: string;
}

export interface NameAnswer {
  available: boolean;
  reason?: string;
  same_name: Like[];
  near: Like[];
}

export function useNameAnswer({ kind, name, parent = "", except = "" }: NamePlace) {
  const asked = name.trim();
  return useQuery({
    queryKey: [...CATALOG, "name", kind, asked, parent, except],
    enabled: asked !== "",
    queryFn: () => apiFetch<NameAnswer>(`/catalog/definitions/name-available?${new URLSearchParams({ kind, name: asked, parent, except })}`),
  });
}

export const createDefinition = (body: { kind: DefinitionKind; name: string; parent?: string; description?: string }) =>
  send<OneDefinition>("/catalog/definitions", "POST", body);

export interface DefinitionEdit {
  reference: string;
  name?: string;
  description?: string;
  /** "" for no group. */
  parent?: string;
  versions?: Partial<Record<"name" | "description" | "parent", string>>;
}

export const editDefinition = (body: DefinitionEdit) => send<OneDefinition>("/catalog/definition", "PUT", body);

interface PutOn {
  changed: string[];
  same: string[];
  /** Tables that were in another domain. */
  moved?: { reference: string; from: string }[];
}

export interface UsesChanged {
  added?: PutOn;
  removed?: PutOn;
  skipped: { reference: string; reason: string }[];
}

/** How many tables and columns one request takes. */
export const USES_AT_ONCE = 50;

/** Puts it on tables and columns, and takes it off others. */
export const changeUses = (reference: string, add: string[], remove: string[]) =>
  send<UsesChanged>("/catalog/definition/uses", "POST", { reference, add, remove });

/** Makes two tags one: everything tagged `from` is tagged `into`. */
export const mergeTags = (from: string, into: string) =>
  send<{ definition: { reference: string; name: string }; change_id: string; changed: number; same: number }>("/catalog/definition/merge", "POST", { from, into });

/** Deletes it, and takes it off the tables and columns that have it. */
export const deleteDefinition = (reference: string) =>
  apiFetch<{ undo?: UndoTicket }>(`/catalog/definition?ref=${enc(reference)}&take_off=true`, { method: "DELETE" });

export interface UsePlace {
  reference: string;
  name: string;
  column?: string;
  /** The domain it was in before. */
  from?: string;
}

export interface DefinitionChange {
  /** Entries with one can be put back. */
  id?: string;
  what: "name" | "parent" | "description" | "uses" | "merged";
  previous?: string;
  value?: string;
  added?: UsePlace[];
  removed?: UsePlace[];
  /** Places this reader has no access to. */
  hidden?: number;
  merged?: { name: string; back: boolean; changed: number; same: number };
  reverts?: string;
  written_by: string;
  written_at: string;
}

const readChanges = (reference: string) =>
  apiFetch<{ changes: DefinitionChange[] | null; names: Record<string, string> }>(`/catalog/definition/history?ref=${enc(reference)}`);

export const useDefinitionHistory = (reference: string) =>
  useQuery({ queryKey: [...CATALOG, "definition-history", reference], queryFn: () => readChanges(reference) });
