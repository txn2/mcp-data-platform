import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";

import { apiFetchAt } from "@/api/admin/client";
import { basedOn, bulk, undoChange, type BulkResult, type UndoTicket } from "@/api/changes";
import { useServerList } from "@/api/list";
import type { ListState } from "@/lib/list";
import type { PromptDetail, PromptFields, PromptRow, PromptShow, PromptVersion, PromptVersionText, SavedPrompt } from "./types";

// Reading and changing prompts (#3426 to #3429, #3451). An administrator reads
// and changes everyone's through routes of their own.

export const PROMPTS = ["prompts"] as const;

export const root = (admin?: boolean) => (admin ? "/api/v1/admin" : "/api/v1/portal");
export const askPrompts = <T,>(path: string, { admin, ...init }: RequestInit & { admin?: boolean } = {}) => apiFetchAt<T>(root(admin), path, init);
const at = (id: string, more = "") => `/prompts/${encodeURIComponent(id)}${more}`;

/** After a change everything that names a prompt is read again. */
export const againPrompts = (qc: QueryClient) => Promise.all([
  qc.invalidateQueries({ queryKey: PROMPTS }),
  qc.invalidateQueries({ queryKey: ["prompt-collections"] }),
  qc.invalidateQueries({ queryKey: ["portal", "prompts"] }),
]);

interface ListMore {
  /** How many each part of the list has, whatever the search is. */
  shows: Partial<Record<PromptShow | "all", number>>;
  use_known: boolean;
  removed_filters?: string[];
}

interface Asked {
  state: ListState;
  show: PromptShow;
  attributes: string[];
  /** The prompts of one collection stand together, across pages. */
  grouped?: boolean;
  admin?: boolean;
  enabled?: boolean;
  perPage?: number;
}

export function usePromptList({ state, show, attributes, grouped, admin, enabled, perPage }: Asked) {
  const more = new URLSearchParams(show === "all" ? {} : { show });
  attributes.forEach((a) => more.append("attr", a));
  if (grouped) more.set("group", "collection");
  const path = `/prompts/list${more.size > 0 ? `?${more}` : ""}`;
  const list = useServerList<PromptRow, ListMore>({ queryKey: [...PROMPTS, admin ? "admin" : "mine"], path, state, admin, enabled, perPage, people: ["owner"] });
  return { list, ...beside(list.query.data) };
}

/** What the answer says beside its rows. Runs are taken as recorded until it says otherwise. */
const beside = ({ shows = {}, use_known = true, removed_filters = [] }: Partial<ListMore> = {}) => ({ shows, used: use_known, removed: removed_filters });

/** The prompts that match a few words, for a field to choose from. */
export const findPrompts = (text: string, admin: boolean, signal?: AbortSignal) =>
  askPrompts<{ items: PromptRow[]; total: number }>(`/prompts/list?${new URLSearchParams({ q: text, per_page: "50" })}`, { admin, signal });

export function usePrompt(id: string, admin = false, enabled = true) {
  return useQuery({ queryKey: [...PROMPTS, "one", admin, id], queryFn: () => readPrompt(id, admin), enabled, retry: false });
}
export const readPrompt = (id: string, admin = false) => askPrompts<PromptDetail>(at(id, "/detail"), { admin });

export function usePromptHistory(id: string, on: boolean) {
  return useQuery({ queryKey: [...PROMPTS, "one", "history", id], queryFn: () => askPrompts<{ items: PromptVersion[] }>(at(id, "/history")), enabled: on, retry: false });
}

export function usePromptVersion(id: string, version: number) {
  return useQuery({ queryKey: [...PROMPTS, "one", "history", id, version], queryFn: () => askPrompts<PromptVersionText>(at(id, `/history/${version}`)), retry: false });
}

/** Whether a name for assistants is free, and why not. */
export function useNameFree({ name, id, admin, scope, owner }: { name: string; id?: string; admin?: boolean; scope?: string; owner?: string }) {
  const q = new URLSearchParams(Object.entries({ name, id, scope, owner }).filter((e): e is [string, string] => Boolean(e[1])));
  return useQuery({ queryKey: [...PROMPTS, "name", admin, q.toString()], queryFn: () => askPrompts<{ available: boolean; reason?: string }>(`/prompts/name-available?${q}`, { admin }), enabled: name !== "", staleTime: 10_000 });
}

type Bulked = BulkResult & { undo?: UndoTicket };

/** Does one thing to several prompts. */
export function useBulkPrompts(admin = false) {
  const qc = useQueryClient();
  return useMutation({
    /** `args` may need work of its own first, such as making the collection. */
    mutationFn: async ({ action, ids, args }: { action: string; ids: string[]; args?: object | (() => Promise<object>) }) =>
      bulk("/prompts/bulk", action, ids, typeof args === "function" ? await args() : args, <T,>(path: string, init?: RequestInit) => askPrompts<T>(path, { ...init, admin })) as Promise<Bulked>,
    onSettled: () => againPrompts(qc),
  });
}

/** Takes a change of several back, where the server can. */
export const undoOf = ({ undo, applied }: Bulked) => (undo && applied.length > 0 ? () => undoChange(undo) : undefined);

const send = (method: string, path: string, body?: object, { admin, version }: { admin?: boolean; version?: string } = {}) =>
  askPrompts<SavedPrompt>(path, { method, admin, headers: basedOn(version), body: body && JSON.stringify(body) });

export const createPrompt = (fields: PromptFields, admin: boolean) => send("POST", "/prompts/create", fields, { admin });
export const changePrompt = (id: string, fields: PromptFields, version: string | undefined, admin: boolean) => send("PATCH", at(id), fields, { admin, version });

/** An earlier text becomes the newest version. */
export const takeEarlierText = (id: string, version: number, based?: string) => send("POST", at(id, `/history/${version}/use`), {}, { version: based });
export const offerPrompt = (id: string, offer: { scope: "persona" | "global"; personas: string[]; message: string }) => send("POST", at(id, "/offer"), offer);
export const takeOfferBack = (id: string) => send("DELETE", at(id, "/offer"));
export const deletePrompt = (id: string, admin: boolean) => askPrompts<void>(at(id), { method: "DELETE", admin });

/** Answers a request: an offer, or a new text by its version. `read` is the base_version of what the person had in front of them. */
export const decidePrompt = (id: string, answer: { approve: boolean; reason?: string; version?: number }, read: string) => send("POST", at(id, "/decide"), answer, { admin: true, version: read });

const DECIDED = "urn:mcp-data-platform:problem:already-decided";

/** Who answered a request first, when that is why an answer was refused. */
export function decidedFirst(error: unknown): { by?: string; at?: string; approved?: boolean } | null {
  const body = (error as { body?: { type?: string; changed_by?: string; changed_at?: string; approved?: boolean } } | null)?.body;
  return body?.type === DECIDED ? { by: body.changed_by, at: body.changed_at, approved: body.approved } : null;
}

/** Runs one change of a prompt and reads everything about it again. */
export function useChangePrompt<V, R = unknown>(change: (value: V) => Promise<R>) {
  const qc = useQueryClient();
  return useMutation({ mutationFn: change, onSettled: () => againPrompts(qc) });
}

interface Uses {
  value: string;
  count: number;
}

/** The tags and categories that prompts have now, most used first. */
export function usePromptWords(admin: boolean) {
  return useQuery({
    queryKey: [...PROMPTS, "words", admin],
    queryFn: () => askPrompts<{ filters: { tag?: Uses[]; category?: Uses[] } }>("/prompts/list?per_page=1", { admin }),
    select: ({ filters: { tag = [], category = [] } }) => ({ tags: tag.filter((t) => t.value), categories: category.filter((c) => c.value) }),
  });
}
