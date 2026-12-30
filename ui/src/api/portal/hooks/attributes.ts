import { useMemo } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { basedOn } from "@/api/changes";
import { apiFetch } from "../client";
import { compareOrdinal } from "@/lib/sortByName";

// Attributes (#3156, #3157): details a deployment defines, held by projects
// and by the work itself. The server decides who reads each one: an attribute
// the caller may not read is absent from every answer here, so nothing in the
// portal works out who sees what.

export const ATTRIBUTE_KINDS = [
  "project",
  "site",
  "application",
  "automation",
  "asset",
  "collection",
  "resource",
  "resource_folder",
  "knowledge_page",
  "prompt",
  "connection",
  "webhook_source",
  "epic",
  "work_item",
] as const;
export type AttributeKind = (typeof ATTRIBUTE_KINDS)[number];

export type AttributeType =
  | "text"
  | "long_text"
  | "whole_number"
  | "number"
  | "money"
  | "duration"
  | "yes_no"
  | "date"
  | "choice"
  | "email"
  | "phone"
  | "link"
  | "person"
  | "connection";

export type AttributeVisibility = "readers" | "managers";

export interface Money {
  amount: string | number;
  currency: string;
}

/** An option of a choice; aliases are other spellings that mean it. */
export interface AttributeOption {
  id?: string;
  key: string;
  label: string;
  aliases: string[];
  retired?: boolean;
  /** How many items hold it, sent to administrators only. */
  uses?: number;
}

export interface AttributeDefinition {
  id: string;
  key: string;
  label: string;
  help?: string;
  type: AttributeType;
  visibility: AttributeVisibility;
  multiple?: boolean;
  required?: boolean;
  unit?: string;
  currency?: string;
  show_in_lists?: boolean;
  retired?: boolean;
  options?: AttributeOption[];
  /** How many items hold a value, sent to administrators only. */
  uses?: number;
}

export interface AttributeGroup {
  id: string;
  key: string;
  label: string;
  description: string;
  visibility: AttributeVisibility;
  kinds: AttributeKind[];
  on_every_project: boolean;
  on_every_epic?: boolean;
  on_every_work_item?: boolean;
  attributes: AttributeDefinition[];
  /** How many items of each kind hold a value, sent to administrators only. */
  uses?: Partial<Record<AttributeKind, number>>;
}

/** One value an item holds. A hidden one is a connection the reader does not see. */
export interface AttributeValue {
  id?: string;
  value?: string | number | boolean | Money;
  text?: string;
  label?: string;
  retired?: boolean;
  hidden?: boolean;
  /** A person whose access to the portal was taken away. */
  left?: boolean;
  /** An address names the value by its id. */
  by_id?: boolean;
}

/** One attribute with what an item holds for it. */
export interface AttributeView {
  key: string;
  label: string;
  help?: string;
  type: AttributeType;
  visibility: AttributeVisibility;
  multiple?: boolean;
  required?: boolean;
  unit?: string;
  currency?: string;
  show_in_lists?: boolean;
  options?: { key: string; label: string }[];
  /** Required, and empty. */
  missing?: boolean;
  values: AttributeValue[];
  set_by?: string;
  set_at?: string;
}

/** What a row of a list says of an attribute that lists show. */
export interface RowAttribute {
  /** "attr.<group>.<attribute>" */
  filter: string;
  label: string;
  values: string[];
}

export interface AttributeGroupView {
  key: string;
  label: string;
  description?: string;
  on_every_project?: boolean;
  held: number;
  attributes: AttributeView[];
}

export interface AttributeCard {
  groups: AttributeGroupView[];
  can_write: boolean;
  can_manage: boolean;
  addable: { key: string; label: string; description: string }[];
  /** Of all the values together. Goes with a save, so that it does not write over another one. */
  version?: string;
}

/** Why an item matches: the value it holds, or the project it is in that holds it. */
export interface AttributeReason {
  attribute: string;
  label: string;
  text?: string;
  project?: string;
  project_name?: string;
}

export interface AttributeWorkItem {
  kind: AttributeKind;
  id: string;
  name: string;
  path?: string;
  facts: Record<string, unknown>;
  reasons?: AttributeReason[];
}

export interface AttributeWork {
  filters: { attribute: string; label: string; text?: string }[];
  kinds: AttributeKind[];
  items: Partial<Record<AttributeKind, AttributeWorkItem[]>>;
}

/** What a search hit found by its attributes adds to the others. */
export interface AttributeHit {
  /** The values that matched: "Billing code ACME-2041, through Acme website". */
  matched?: string[];
  /** Where the item opens, inside the portal. */
  portal_url?: string;
}

/** The values a save sends, by group key and attribute key; null clears one. */
export type AttributeChanges = Record<string, Record<string, unknown>>;

export interface ItemAttributeChange {
  attributes?: AttributeChanges;
  add_group?: string;
  remove_group?: string;
  clear_values?: boolean;
}

export const attributesKey = ["attributes"] as const;

/** attrQuery is the attr parameters of a list, in the order the filters were added. */
function attrQuery(terms: string[]): string {
  return terms.map((t) => `attr=${encodeURIComponent(t)}`).join("&");
}

/** useAttributeGroups is the groups a kind can carry, with the attributes the caller may read. */
export function useAttributeGroups(kind: AttributeKind | undefined, enabled = true) {
  return useQuery({
    queryKey: [...attributesKey, "groups", kind ?? "all"],
    queryFn: () => apiFetch<{ groups: AttributeGroup[] }>(`/attribute-groups${kind ? `?kind=${kind}` : ""}`).then((r) => r.groups),
    enabled,
  });
}

/** The kinds whose attributes narrow another kind's list: folders are listed beside files, and a work item is found by its epic's. */
const LISTED_WITH: Partial<Record<AttributeKind, AttributeKind[]>> = { resource: ["resource_folder", "project"], work_item: ["epic"], epic: [] };

/**
 * useFilterGroups is the groups a kind's list is filtered by: the ones its
 * items can carry, and the ones their projects can, since an item is found
 * through its project's values too. A work item is found by its own and its
 * epic's. No kind is every group.
 */
export function useFilterGroups(kind: AttributeKind | undefined, enabled = true) {
  const groups = useAttributeGroups(undefined, enabled);
  const { data } = groups;
  const own = useMemo(() => {
    if (!kind) return data;
    const of = [kind, ...(LISTED_WITH[kind] ?? ["project" as const])];
    return data?.filter((g) => g.kinds.some((k) => of.includes(k)));
  }, [data, kind]);
  return { ...groups, data: own };
}

const itemQuery = (kind: AttributeKind, id: string) => `/item-attributes?kind=${kind}&id=${encodeURIComponent(id)}`;

export function useItemAttributes(kind: AttributeKind, id: string) {
  return useQuery({
    queryKey: [...attributesKey, "item", kind, id],
    queryFn: () => apiFetch<AttributeCard>(itemQuery(kind, id)),
    enabled: !!id,
    retry: false,
  });
}

/** useChangeAttributes sets an item's values and adds or removes its groups. */
export function useChangeAttributes(kind: AttributeKind, id: string) {
  const qc = useQueryClient();
  const key = [...attributesKey, "item", kind, id];
  const change = useMutation({
    mutationFn: ({ version, ...change }: ItemAttributeChange & { /** What it is based on. Left out to take a change back. */ version?: string }) =>
      apiFetch<AttributeCard>(itemQuery(kind, id), { method: "PATCH", headers: basedOn(version), body: JSON.stringify(change) }),
    onSuccess: (card) => {
      qc.setQueryData(key, card);
      void qc.invalidateQueries({ queryKey: attributesKey });
      // One of them can be a budget.
      void qc.invalidateQueries({ queryKey: ["logs"] });
      if (kind === "project") void qc.invalidateQueries({ queryKey: ["projects"] });
      // Its version and its history are the item's own.
      if (kind === "epic" || kind === "work_item") void qc.invalidateQueries({ queryKey: ["work"] });
    },
  });
  return { ...change, /** Reads what somebody else saved. */ reread: () => void qc.invalidateQueries({ queryKey: key }) };
}

/** A group that the epics or the work items of a project can carry. */
export interface AttributeSwitch {
  group: string;
  label: string;
  description: string;
  kind: "epic" | "work_item";
  attributes: { key: string; label: string }[];
  on: boolean;
  /** An administrator put it on every project. */
  everywhere: boolean;
}

const switchesPath = (project: string) => `/projects/${encodeURIComponent(project)}/attribute-groups`;
const switchesKey = (project: string) => [...attributesKey, "switches", project] as const;

/** Which groups are on for the epics and the work items of a project. */
export const useAttributeSwitches = (project: string) =>
  useQuery({ queryKey: switchesKey(project), queryFn: () => apiFetch<{ groups: AttributeSwitch[] }>(switchesPath(project)).then((r) => r.groups) });

/** Turns one of them on or off. The sub-projects can follow, so everything about work is read again. */
export function useTurnAttributes(project: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ group, kind, on }: Pick<AttributeSwitch, "group" | "kind" | "on">) =>
      apiFetch<{ groups: AttributeSwitch[] }>(`${switchesPath(project)}/${encodeURIComponent(group)}`, { method: "PUT", body: JSON.stringify({ kind, on }) }),
    onSuccess: ({ groups }) => {
      qc.setQueryData(switchesKey(project), groups);
      for (const key of [attributesKey, ["work"], ["logs"]]) void qc.invalidateQueries({ queryKey: key });
    },
  });
}

/** What people called the entries of an attribute so far, such as Mobile. */
export function useLabelsInUse(attribute: string, enabled: boolean) {
  return useQuery({
    queryKey: [...attributesKey, "labels", attribute],
    queryFn: () => apiFetch<{ labels: string[] }>(`/attribute-labels-in-use?${new URLSearchParams({ attribute })}`).then((r) => r.labels),
    enabled,
  });
}

/** The most items one request asks the values of. */
const VALUES_CHUNK = 500;

/** useAttributeValues is what each listed item holds, by id. */
export function useAttributeValues(kind: AttributeKind, ids: string[]) {
  const asked = [...new Set(ids)].sort(compareOrdinal);
  return useQuery({
    queryKey: [...attributesKey, "values", kind, asked.join(",")],
    queryFn: async () => {
      const chunks: string[][] = [];
      for (let i = 0; i < asked.length; i += VALUES_CHUNK) chunks.push(asked.slice(i, i + VALUES_CHUNK));
      const answers = await Promise.all(
        chunks.map((c) => apiFetch<{ items: Record<string, AttributeGroupView[]> }>("/attribute-values", { method: "POST", body: JSON.stringify({ kind, ids: c }) })),
      );
      return Object.assign({}, ...answers.map((a) => a.items)) as Record<string, AttributeGroupView[]>;
    },
    enabled: asked.length > 0,
  });
}

/** useAttributeMatches is the items of a kind that match every filter, each with why. */
export function useAttributeMatches(kind: AttributeKind, terms: string[]) {
  return useQuery({
    queryKey: [...attributesKey, "matches", kind, terms],
    queryFn: () => apiFetch<{ items: Record<string, AttributeReason[]> }>(`/attribute-matches?kind=${kind}&${attrQuery(terms)}`).then((r) => r.items),
    enabled: terms.length > 0,
    retry: false,
  });
}

/** useAttributeWork is everything the caller can open that matches every filter, by kind. */
export function useAttributeWork(terms: string[], sub = true) {
  return useQuery({
    queryKey: [...attributesKey, "work", terms, sub],
    queryFn: () => apiFetch<AttributeWork>(`/attribute-work?${attrQuery(terms)}${sub ? "" : "&sub_projects=false"}`),
    enabled: terms.length > 0,
    retry: false,
  });
}

/**
 * attributeValueID is the id an address names a value by, "" when nothing the
 * caller can open holds the value. The value goes in the body, so it reaches
 * no address.
 */
export async function attributeValueID(attribute: string, value: string | Money): Promise<string> {
  const r = await apiFetch<{ id: string }>("/attribute-value-id", { method: "POST", body: JSON.stringify({ attribute, value }) });
  return r.id;
}
