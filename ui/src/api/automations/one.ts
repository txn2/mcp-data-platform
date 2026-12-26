import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { basedOn } from "@/api/changes";
import { apiFetch } from "../portal/client";
import { again, AUTOMATIONS, one, pathOf, post, put, remove } from "./keys";

// The page of one automation: its code and questions, and what stands on its overview (#3405).

/** A question that a run asks. */
export interface Param {
  name: string;
  label?: string;
  description?: string;
  type: string;
  required?: boolean;
  default?: unknown;
  values?: string[];
  min?: number | string;
  max?: number | string;
  pattern?: string;
  /** The pattern in the words of who wrote it. */
  pattern_help?: string;
  /** What the entries of a list are. */
  items?: string;
  min_items?: number;
  max_items?: number;
  /** Filled in from who asks, so nobody is asked for it. */
  bind?: string;
  group?: string;
  order?: number;
}

export interface Contract {
  id: string;
  name: string;
  display_name?: string;
  description?: string;
  owner_email?: string;
  version: number;
  enabled: boolean;
  library?: boolean;
  category?: string;
  tags?: string[];
  params?: Param[];
  exclusive?: "off" | "refuse" | "queue";
  state?: { reads_state?: boolean; saves_state?: boolean; revision?: number; updated_at?: string };
  status?: string;
}

export interface FullAutomation {
  owned: boolean;
  source: string;
  contract: Contract;
}

export interface UsedConnection {
  name: string;
  kind?: string;
  description?: string;
  problem?: "missing" | "no_access";
}

export interface WrittenFile {
  id: string;
  kind: "asset" | "resource" | "collection";
  name: string;
  content_type?: string;
  version?: number;
  written_at: string;
  first_at?: string;
  owner?: string;
  times?: number;
  created?: boolean;
  deleted?: boolean;
  others?: boolean;
}

export interface Overview {
  failed_in_row: number;
  last_worked_at?: string;
  usual_ms?: number;
  connections: UsedConnection[];
  more_connections?: boolean;
  files?: WrittenFile[];
  file_count?: number;
  owner_known?: boolean;
  owner_signed_in_at?: string;
  /** Of a library: how many use it, and how many of them an older version. */
  used_by: number;
  behind: number;
}

export const fullQuery = (id: string) => ({ queryKey: [...one(id), "full"], queryFn: async (): Promise<FullAutomation> => {
  const { source = "", ...full } = await apiFetch<Omit<FullAutomation, "source"> & { source?: string }>(pathOf(id));
  return { ...full, source };
} });
export const useFull = (id: string, enabled = true) => useQuery({ ...fullQuery(id), enabled });
export const useOverview = (id: string) => useQuery({ queryKey: [...one(id), "overview"], queryFn: () => apiFetch<Overview>(pathOf(id, "/overview")) });

export const switchAutomation = (id: string, on: boolean) => post<{ enabled: boolean }>(pathOf(id, on ? "/enable" : "/disable"));

/** What a new name in code changes, and what keeps it from being taken. */
export interface RenamePreview {
  stays: string[];
  changes: string[];
  unchanged: string[];
  loaders: { name?: string; display_name?: string }[];
  problem?: string;
  waits_on_person?: boolean;
}

export const useRenamePreview = (id: string, to: string, enabled: boolean) =>
  useQuery({ queryKey: [...one(id), "rename", to], queryFn: ({ signal }) => apiFetch<RenamePreview>(pathOf(id, `/rename?${new URLSearchParams({ to })}`), { signal }), enabled, retry: false });

export const saveNames = (id: string, version: number, names: { display_name: string; name: string }) => put<{ version: number }>(pathOf(id, "/names"), names, basedOn(version));

export interface Facts {
  description: string;
  category: string;
  tags: string[];
}

export const saveFacts = (id: string, version: number | undefined, facts: Partial<Facts>) => put<{ version: number }>(pathOf(id, "/metadata"), facts, basedOn(version));
export const deleteAutomation = (id: string) => remove<object>(pathOf(id));

/** One change to an automation, after which everything about automations is read again. */
export function useWork() {
  const qc = useQueryClient();
  return useMutation({ mutationFn: (work: () => Promise<unknown>) => work(), onSettled: () => again(qc, AUTOMATIONS) });
}
