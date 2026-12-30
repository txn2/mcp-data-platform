import { useMutation, useQueryClient } from "@tanstack/react-query";

import { attributesKey, type AttributeDefinition, type AttributeGroup, type AttributeKind, type AttributeType, type AttributeVisibility } from "@/api/portal/hooks/attributes";
import { ApiError } from "../client";
import { saveSetting, useReread } from "./settingSections";

// The groups of details that people fill in, with their attributes and the
// options of a choice (#3519). Each group has a version of its own. A name that
// looks like one in use is refused with the names it looks like, and is taken
// once it is sent with `new`.

/** A group as administrators read it. */
export interface CatalogGroup extends AttributeGroup {
  /** The platform needs it as it is. */
  builtin?: boolean;
}

export interface GroupInput {
  label: string;
  description: string;
  visibility: AttributeVisibility;
  kinds: AttributeKind[];
  on_every_project: boolean;
  on_every_epic: boolean;
  on_every_work_item: boolean;
  new?: boolean;
}

export interface OptionInput {
  /** Left out for a new one. */
  key?: string;
  label: string;
  aliases: string[];
  retired: boolean;
}

export interface AttributeInput {
  label: string;
  help: string;
  type: AttributeType;
  visibility: AttributeVisibility;
  multiple: boolean;
  required: boolean;
  unit: string;
  currency: string;
  show_in_lists: boolean;
  retired: boolean;
  options: OptionInput[];
  /** Options that become another one, by key, in the same save. */
  merge?: { from: string; into: string }[];
  new?: boolean;
}

/** A name in use that looks like the one that was sent. */
export interface AlikeName {
  group: string;
  attribute?: string;
  option?: string;
  type?: AttributeType;
  uses: number;
}

/** The names in use that a refused one looks like. Undefined for any other refusal. */
export function alikeNames(err: unknown): AlikeName[] | undefined {
  if (!(err instanceof ApiError) || err.status !== 409) return undefined;
  const names = (err.body as { names?: AlikeName[] } | undefined)?.names;
  return names?.length ? names : undefined;
}

const GROUPS = "/attribute-groups";
const at = (group: string) => `${GROUPS}/${encodeURIComponent(group)}`;

/** Sends one change, and reads again everything that shows the definitions. */
function useChange<V, R>(send: (value: V) => Promise<R>) {
  const qc = useQueryClient();
  const reread = useReread("attributes");
  return useMutation({
    mutationFn: send,
    onSettled: async () => {
      void qc.invalidateQueries({ queryKey: attributesKey });
      void qc.invalidateQueries({ queryKey: ["projects"] });
      await reread();
    },
  });
}

interface Entry {
  /** Left out for a new one. */
  key?: string;
  version?: string;
}

export const useSaveGroup = () => useChange(({ key, version, input }: Entry & { input: GroupInput }) => saveSetting<AttributeGroup>(key ? at(key) : GROUPS, input, version, key ? "PUT" : "POST"));

export const useDeleteGroup = () => useChange(({ key, version }: Required<Pick<Entry, "key">> & Entry) => saveSetting(at(key), undefined, version, "DELETE"));

export const useOrderGroups = () => useChange((keys: string[]) => saveSetting("/attribute-groups-order", { keys }));

export const useOrderAttributes = () => useChange(({ group, keys }: { group: string; keys: string[] }) => saveSetting(`${at(group)}/attribute-order`, { keys }));

/** `version` is the one of its group. */
export const useSaveAttribute = () =>
  useChange(({ group, key, version, input }: Entry & { group: string; input: AttributeInput }) => saveSetting<AttributeDefinition>(`${at(group)}/attributes${key ? `/${encodeURIComponent(key)}` : ""}`, input, version, key ? "PUT" : "POST"));

