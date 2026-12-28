import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { bulk, type BulkResult } from "@/api/changes";
import { useServerList, type ServerList } from "@/api/list";
import type { ListState } from "@/lib/list";
import { apiFetch } from "../portal/client";
import { again, AUTOMATIONS, LIST, pathOf, post } from "./keys";
import type { ListedAutomation } from "./types";

// The list of automations (#3399), and what is done with one or several.

/** The filters by attributes stand beside the others: `attr=<group>.<attribute>:is:<value>`. */
const withAttributes = (path: string, terms: string[]) => (terms.length ? `${path}?${new URLSearchParams(terms.map((t) => ["attr", t]))}` : path);

/** How soon a list is read again while something in it runs. */
export const LIVE = 5_000;
export const moving = (a: ListedAutomation) => a.state === "running" || a.state === "waiting";

export const useAutomations = (state: ListState, attributes: string[]) =>
  useServerList<ListedAutomation, { project_gone?: boolean }>({
    queryKey: LIST,
    path: withAttributes("/scripts/list", attributes),
    state,
    people: ["owner"],
    // While something runs, the list says when it is done.
    refetchInterval: (answer) => (answer?.items.some(moving) ? LIVE : false),
  });

/** One automation as the list has it: what starts it, its last run and its next. */
export function useAutomation(id: string | undefined) {
  return useQuery({
    queryKey: [...LIST, "row", id],
    queryFn: async () => (await apiFetch<ServerList<ListedAutomation>>(`/scripts/list?${new URLSearchParams({ "f.automation": id! })}`)).items[0] ?? null,
    enabled: Boolean(id),
    refetchInterval: (q) => (q.state.data && moving(q.state.data) ? LIVE : false),
  });
}

export const findAutomations = (q: string, signal?: AbortSignal, more: Record<string, string> = {}) =>
  apiFetch<ServerList<ListedAutomation>>(`/scripts/list?${new URLSearchParams({ ...(q && { q }), per_page: "50", ...more })}`, { signal });

export interface NameAnswer {
  available: boolean;
  /** What it is called in code and links. */
  name?: string;
  reason?: string;
}

export const checkName = (path: string, asked: Record<string, string>, signal?: AbortSignal) => apiFetch<NameAnswer>(`${path}?${new URLSearchParams(asked)}`, { signal });

/** Whether a new automation, or a new endpoint, can have the name. */
export const useNameCheck = (path: string, asked: Record<string, string>, enabled = true) =>
  useQuery({ queryKey: [...AUTOMATIONS, "name", path, asked], queryFn: ({ signal }) => checkName(path, asked, signal), enabled: enabled && Object.values(asked)[0]!.trim() !== "", staleTime: 10_000, retry: false });

export interface NewAutomation {
  display_name: string;
  description: string;
  start_with: "empty" | "copy";
  copy_of?: string;
}

export interface Created {
  id: string;
  name: string;
  display_name?: string;
}

/** Makes an automation: empty, a copy, or from a vendor's template. */
export function useCreateAutomation() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ template, ...made }: NewAutomation & { template?: string }) =>
      template ? post<Created>(`/vendor-templates/${template}/use`, { display_name: made.display_name }) : post<Created>("/scripts", made),
    onSuccess: () => again(qc, LIST),
  });
}

/** Runs it once, now, without values: the server says when it needs some. */
export function useRunNow() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => post<{ run_id?: string; id?: string }>(pathOf(id, "/runs"), { params: {} }),
    onSuccess: () => again(qc, AUTOMATIONS),
  });
}

export const bulkAutomations = (action: string, ids: Iterable<string>, args?: object) => bulk("/scripts/bulk", action, ids, args);
export const bulkHandlers = (action: "enable" | "disable", ids: Iterable<string>) => bulk("/handlers/bulk", action, ids);

/** Several things done in a row, after which all lists are read again. */
export function useBulk() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (work: () => Promise<BulkResult>) => work(),
    onSettled: () => again(qc, AUTOMATIONS),
  });
}

export function useAutomationsChanged() {
  const qc = useQueryClient();
  return () => again(qc, AUTOMATIONS);
}

/** The categories and tags in use, with how many automations have each. */
export const useFiled = () =>
  useQuery({
    queryKey: [...LIST, "filed"],
    queryFn: async () => {
      const { filters = {} } = await apiFetch<ServerList<ListedAutomation>>("/scripts/list?per_page=1");
      return { categories: filters.category ?? [], tags: filters.tag ?? [] };
    },
    staleTime: 60_000,
  });
