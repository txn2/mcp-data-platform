import { queryOptions, useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import type { UndoTicket } from "@/api/changes";
import type { FilterValue, ServerList } from "@/api/list";
import { apiFetch as adminFetch } from "@/api/admin/client";
import { apiFetch } from "../client";
import { PROJECTS, projectPath } from "./projectHeader";
import type { ProjectItem, ProjectKind, ProjectPage, ProjectRef, ProjectSecrets, ProjectUses } from "./projects";

// What belongs to a project (#3317): the things that were added to it and to
// the projects below it, and putting things in and taking them out.

export type ItemKind = Exclude<ProjectKind, "secret">;

export interface ListedItem extends ProjectItem {
  kind: ItemKind;
  project?: string;
  project_name?: string;
  /** It is in the sub-project `project_name`. */
  below?: boolean;
  /** The reader may take it out of the project. */
  can_take_out?: boolean;
}

export interface ItemsPage {
  items: ListedItem[];
  total: number;
  all: number;
  /** How many are in sub-projects only. */
  below: number;
  /** How many things of this project the reader cannot open. */
  hidden: number;
  /** The same by kind, only the kinds that have some. */
  hidden_kinds?: Partial<Record<ItemKind, number>>;
  filters: { kind?: FilterValue[] };
}

export interface ItemsAsked {
  q: string;
  /** Kinds to show. None shows the first few of every kind. */
  kinds: ItemKind[];
  below: boolean;
}

const FEW = 5;
const PAGE = 50;
const itemsKey = (id: string) => [...PROJECTS, id, "items"] as const;

function itemsQuery({ q, kinds, below }: ItemsAsked, page: number): string {
  const s = new URLSearchParams(kinds.length ? { page: String(page), per_page: String(PAGE) } : { each: String(FEW) });
  if (q.trim()) s.set("q", q.trim());
  if (!below) s.set("sub_projects", "false");
  for (const k of kinds) s.append("f.kind", k);
  return s.toString();
}

export const useProjectItems = (id: string, asked: ItemsAsked, enabled = true) =>
  useInfiniteQuery({
    queryKey: [...itemsKey(id), asked],
    queryFn: ({ pageParam }) => apiFetch<ItemsPage>(`${projectPath(id)}/items/list?${itemsQuery(asked, pageParam)}`),
    initialPageParam: 1,
    getNextPageParam: (last, pages) => (asked.kinds.length && pages.length * PAGE < last.total ? pages.length + 1 : undefined),
    placeholderData: (was) => was,
    enabled,
  });

/** How many things of these kinds the reader cannot open. */
export const hiddenOf = (page: ItemsPage | undefined, kinds: ItemKind[]) => kinds.reduce((n, k) => n + (page?.hidden_kinds?.[k] ?? 0), 0);

/** The files and folders linked from Resources, or the webhook sources, of the project itself. */
export const useLinkedHere = (id: string, kinds: ItemKind[], q = "") => useProjectItems(id, { q, kinds, below: false });

/** What was read about the project itself: its brief, and the projects it is related to. */
export interface ProjectAbout {
  brief?: ProjectPage;
  related: ProjectRef[];
  /** How many things of each kind the reader cannot open. */
  items_hidden?: Partial<Record<ItemKind, number>>;
  /** Goes with a change of its name, purpose or place. */
  version?: string;
}

export const useProjectAbout = (id: string) => useQuery({ queryKey: [...PROJECTS, id, "about"], queryFn: () => apiFetch<ProjectAbout>(projectPath(id)) });

/** What the project's work uses that was not added to it. Working it out takes a moment. */
export const useUsedHere = (id: string) => useQuery({ queryKey: [...PROJECTS, id, "uses"], queryFn: () => apiFetch<ProjectUses>(`${projectPath(id)}/uses`) });

export const useSecretsHere = (id: string) => useQuery({ queryKey: [...PROJECTS, id, "secrets", false], queryFn: () => apiFetch<ProjectSecrets>(`${projectPath(id)}/secrets`) });

export interface ItemRef {
  kind: ProjectKind;
  item: string;
}

export interface LinkResult {
  requested: number;
  applied: ItemRef[];
  skipped: (ItemRef & { reason: string })[];
}

const link = (id: string, items: ItemRef[], unlink = false) => apiFetch<LinkResult>(`${projectPath(id)}/links`, { method: "POST", body: JSON.stringify({ items, unlink }) });

/** Reads again what a change of the project's items changes. */
export function useItemsRefresh(id: string) {
  const qc = useQueryClient();
  return () => Promise.all([itemsKey(id), [...PROJECTS, id, "to-add"], [...PROJECTS, id, "uses"], [...PROJECTS, id, "secrets"]].map((queryKey) => qc.invalidateQueries({ queryKey })));
}

export function useAddItems(id: string) {
  const refresh = useItemsRefresh(id);
  return useMutation({ mutationFn: (items: ItemRef[]) => link(id, items), onSuccess: refresh });
}

export const takeBackItems = (id: string, items: ItemRef[]) => link(id, items, true);

export function useTakeOut(id: string) {
  const refresh = useItemsRefresh(id);
  return useMutation({
    mutationFn: ({ kind, item }: ItemRef) => apiFetch<{ undo?: UndoTicket }>(`${projectPath(id)}/items/take-out`, { method: "POST", body: JSON.stringify({ kind, id: item }) }),
    onSuccess: refresh,
  });
}

export interface ToAdd {
  recent: ProjectItem[];
  here: { kind: ProjectKind; id: string }[];
}

export const toAddQuery = (id: string) => queryOptions({ queryKey: [...PROJECTS, id, "to-add"], queryFn: () => apiFetch<ToAdd>(`${projectPath(id)}/items/to-add`) });

export const useToAdd = (id: string) => useQuery(toAddQuery(id));

/** One thing that could be added. */
export interface Candidate {
  kind: ProjectKind;
  id: string;
  name: string;
  detail?: string;
}

interface Found {
  items: Candidate[];
  /** How many there are, or one more than `items` where they are not counted. */
  all: number;
}

type Find = (q: string, signal: AbortSignal | undefined, project: string) => Promise<Found>;

const EACH = 8;

/** Searches a kind with the list its own page shows. `path` may hold a question of its own. */
function fromList<R>(path: string, kind: ProjectKind, read: (r: R) => Omit<Candidate, "kind">, fetcher: typeof apiFetch = apiFetch, rows: "items" | "secrets" = "items"): Find {
  return async (q, signal) => {
    const s = new URLSearchParams({ per_page: String(EACH), ...(q && { q }) });
    const page = await fetcher<Record<string, R[]> & Pick<ServerList<R>, "total">>(`${path}${path.includes("?") ? "&" : "?"}${s}`, { signal });
    return { items: (page[rows] ?? []).map((r) => ({ kind, ...read(r) })), all: page.total };
  };
}

/** A kind whose whole list comes at once. */
const fromAll = (path: string, name: string): Find => async (q, signal) => {
  const words = q.toLowerCase().split(/\s+/).filter(Boolean);
  const all = (await apiFetch<Record<string, ProjectItem[]>>(path, { signal }))[name] ?? [];
  const fit = all.filter((i) => words.every((w) => `${i.name} ${String(i.facts.description ?? "")} ${String(i.facts.kind ?? "")}`.toLowerCase().includes(w)));
  return { items: fit.slice(0, EACH).map((i) => ({ kind: i.kind, id: i.id, name: i.name, detail: String(i.facts.description ?? "") })), all: fit.length };
};

interface Named {
  id: string;
  name: string;
  description?: string;
  owner_email?: string;
}

const FIND: Record<ProjectKind, Find> = {
  site: fromList<Named>("/sites/list", "site", (r) => ({ id: r.name, name: r.name, detail: r.description || r.owner_email })),
  application: fromList<Named>("/application-list", "application", (r) => ({ id: r.name, name: r.name, detail: r.description || r.owner_email })),
  automation: fromList<Named & { display_name?: string; owner?: string }>("/scripts/list", "automation", (r) => ({ id: r.id, name: r.display_name || r.name, detail: r.description || r.owner })),
  asset: fromList<Named>("/assets/list", "asset", (r) => ({ id: r.id, name: r.name, detail: r.description || r.owner_email })),
  collection: fromList<Named>("/collections/list", "collection", (r) => ({ id: r.id, name: r.name, detail: r.description || r.owner_email })),
  knowledge_page: fromList<{ id: string; title: string; summary?: string }>("/knowledge-pages/list", "knowledge_page", (r) => ({ id: r.id, name: r.title, detail: r.summary })),
  resource: fromList<Named & { filename: string; library_name?: string; path?: string }>("/resources/list?only=rows", "resource", (r) => ({ id: r.id, name: r.name || r.filename, detail: [r.library_name, r.path].filter(Boolean).join(", ") })),
  resource_folder: async (q, signal, project) => {
    const { items, total } = await apiFetch<{ items: ProjectItem[]; total: number }>(`${projectPath(project)}/items/folders?${new URLSearchParams({ q })}`, { signal });
    return { items: items.slice(0, EACH).map((f) => ({ kind: "resource_folder", id: f.id, name: f.name, detail: String(f.facts.path ?? "") })), all: total };
  },
  dataset: fromList<{ reference: string; name: string; path?: string; connection?: string }>("/catalog/tables/list", "dataset", (r) => ({ id: r.reference, name: r.name, detail: r.path || r.connection })),
  connection: fromAll("/project-connections", "connections"),
  prompt: fromList<Named & { display_name?: string }>("/prompts/list", "prompt", (r) => ({ id: r.id, name: r.display_name || r.name, detail: r.description })),
  webhook_source: fromAll("/project-webhook-sources", "sources"),
  secret: fromList<{ name: string; description?: string }>("/secrets/list", "secret", (r) => ({ id: r.name, name: r.name, detail: r.description }), adminFetch, "secrets"),
};

/** Only an administrator adds these. */
const ADMIN_ONLY: ProjectKind[] = ["webhook_source", "secret"];

/** What was found so far. */
export interface FoundToAdd {
  /** The kinds in the order they are shown, which only grows at its end. */
  found: Map<ProjectKind, Found>;
  /** The kinds that have not answered yet, and those that could not. */
  waiting: ProjectKind[];
  failed: ProjectKind[];
}

/** Answers that come this close to each other are shown together, in the order of the kinds. */
const TOGETHER = 80;

interface ToFind {
  admin: boolean;
  only?: ProjectKind[];
  signal?: AbortSignal;
  /** Told what there is each time more kinds have answered. */
  onFound?: (now: FoundToAdd) => void;
}

/**
 * Everything the reader could add that has these words. Each kind is shown as
 * it answers, after the ones that are there, so that nothing on the page moves.
 * A kind that is slow or fails keeps no other waiting.
 */
export async function findToAdd(project: string, q: string, { admin, only, signal, onFound }: ToFind): Promise<FoundToAdd> {
  const kinds = (Object.keys(FIND) as ProjectKind[]).filter((k) => (only ? only.includes(k) : admin || !ADMIN_ONLY.includes(k)));
  const now: FoundToAdd = { found: new Map(), waiting: kinds, failed: [] };
  const answered = new Map<ProjectKind, Found | null>();
  let timer: ReturnType<typeof setTimeout> | undefined;
  const take = () => {
    clearTimeout(timer);
    timer = undefined;
    for (const kind of kinds) {
      const answer = answered.get(kind);
      if (answer) now.found.set(kind, answer);
      if (answer === null) now.failed.push(kind);
    }
    now.waiting = now.waiting.filter((k) => !answered.has(k));
    answered.clear();
  };
  const show = () => {
    take();
    if (now.waiting.length && !signal?.aborted) onFound?.({ found: new Map(now.found), waiting: now.waiting, failed: [...now.failed] });
  };
  await Promise.all(kinds.map(async (kind) => {
    answered.set(kind, await FIND[kind](q.trim(), signal, project).catch(() => null));
    timer ??= setTimeout(show, TOGETHER);
  }));
  take();
  if (now.found.size === 0) throw new Error("The items could not be loaded");
  return now;
}
