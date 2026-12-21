import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiFetch } from "@/api/admin/client";
import { attributesKey, type AttributeDefinition, type AttributeGroup, type AttributeKind, type AttributeType, type AttributeVisibility } from "./attributes";

// Settings > Attributes (#3156, #3157): the groups, their attributes and the
// options of a choice, which administrators define. A name that looks like
// one in use answers 409 with the names alike, and the same request with new
// set creates it.

export interface GroupInput {
  label: string;
  description: string;
  visibility: AttributeVisibility;
  kinds: AttributeKind[];
  on_every_project: boolean;
  new?: boolean;
}

export interface AttributeInput {
  label: string;
  help: string;
  type: AttributeType;
  visibility: AttributeVisibility;
  multiple: boolean;
  required: boolean;
  unit?: string;
  currency?: string;
  show_in_lists: boolean;
  retired: boolean;
  options: { key?: string; label: string; aliases: string[]; retired: boolean }[];
  new?: boolean;
}

/** A name in use that looks like the one being added. */
export interface AlikeName {
  group: string;
  attribute?: string;
  option?: string;
  type?: AttributeType;
  uses: number;
}

const base = "/attribute-groups";
const at = (group: string) => `${base}/${encodeURIComponent(group)}`;
const send = <T>(path: string, method: "POST" | "PUT", body: unknown) => apiFetch<T>(path, { method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });

export function useAttributeCatalog() {
  return useQuery({
    queryKey: [...attributesKey, "catalog"],
    queryFn: () => apiFetch<{ groups: AttributeGroup[] }>(base).then((r) => r.groups),
  });
}

/** useRefreshCatalog reads again everything read from the definitions. */
function useRefreshCatalog() {
  const qc = useQueryClient();
  return () => {
    void qc.invalidateQueries({ queryKey: attributesKey });
    void qc.invalidateQueries({ queryKey: ["projects"] });
  };
}

/** useCatalogChange sends one definition change and refreshes everything read from the definitions. */
function useCatalogChange<V, R>(mutationFn: (v: V) => Promise<R>) {
  const refresh = useRefreshCatalog();
  return useMutation({ mutationFn, onSuccess: refresh });
}

/**
 * useDeleteGroup deletes a group nothing uses (#3206). One in use is refused
 * with how many items use it, which the page did not have, so it reads again
 * either way.
 */
export function useDeleteGroup() {
  const refresh = useRefreshCatalog();
  return useMutation({
    mutationFn: (key: string) => apiFetch<{ groups: AttributeGroup[] }>(at(key), { method: "DELETE" }),
    onSettled: refresh,
  });
}

/** useSaveGroup creates a group, or changes the one key names. */
export function useSaveGroup() {
  return useCatalogChange(({ key, input }: { key?: string; input: GroupInput }) => send<AttributeGroup>(key ? at(key) : base, key ? "PUT" : "POST", input));
}

export function useOrderGroups() {
  return useCatalogChange((keys: string[]) => send<{ groups: AttributeGroup[] }>("/attribute-groups-order", "PUT", { keys }));
}

/** useSaveAttribute creates an attribute in a group, or changes the one key names. */
export function useSaveAttribute() {
  return useCatalogChange(({ group, key, input }: { group: string; key?: string; input: AttributeInput }) =>
    send<AttributeDefinition>(`${at(group)}/attributes${key ? `/${encodeURIComponent(key)}` : ""}`, key ? "PUT" : "POST", input),
  );
}

export function useOrderAttributes() {
  return useCatalogChange(({ group, keys }: { group: string; keys: string[] }) => send<{ groups: AttributeGroup[] }>(`${at(group)}/attribute-order`, "PUT", { keys }));
}

/** useMergeOption makes one option of a choice mean another: its items change and its spellings move. */
export function useMergeOption() {
  return useCatalogChange(({ group, attribute, from, into }: { group: string; attribute: string; from: string; into: string }) =>
    send<AttributeDefinition>(`${at(group)}/attributes/${encodeURIComponent(attribute)}/merge`, "POST", { from, into }),
  );
}
