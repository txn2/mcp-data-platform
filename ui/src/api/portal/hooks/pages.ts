import { useQuery, useQueryClient } from "@tanstack/react-query";

import { basedOn, type UndoTicket } from "@/api/changes";
import { useServerList } from "@/api/list";
import { askTerms, type RowAttribute } from "@/components/attributes/termList";
import type { ListState } from "@/lib/list";
import { apiFetch } from "../client";
import type { KnowledgePage } from "../types";

// The knowledge pages (#3334, #3336, #3337): their list, one page with how
// current it is and what it refers to, and writing one.

export interface NamedRef {
  id: string;
  name: string;
}

export interface KnowledgePageRow {
  id: string;
  slug?: string;
  title: string;
  summary?: string;
  tags: string[];
  /** The place in its text that was found. */
  passage?: string;
  /** "here", "project", "builtin", or "vendor:" and the API it comes with. */
  from: string;
  vendor?: string;
  /** The project it is a page of. */
  project?: NamedRef;
  /** That one, and those it is linked to. */
  projects: NamedRef[];
  attributes: RowAttribute[];
  open_feedback: number;
  /** Empty for what the portal itself wrote. */
  updated_by: string;
  updated_at: string;
  version: number;
}

export interface PagesExtras {
  removed_filters?: string[];
  /** Told to those who can bring them back. */
  hidden_builtin?: number;
}

export interface TrashedPage {
  id: string;
  title: string;
  /** A built-in page that was hidden, and not deleted. */
  hidden: boolean;
  from: string;
  vendor?: string;
  updated_by: string;
  deleted_at: string;
  purge_at?: string;
  days_left?: number;
  may_restore: boolean;
}

/** What a page's own page says about it beside its text. */
export interface PageFacts {
  state: "live" | "trash" | "hidden" | "closed";
  id?: string;
  title?: string;
  from: string;
  vendor?: string;
  version?: number;
  updated_at?: string;
  updated_by?: string;
  confirmed_at?: string;
  confirmed_by?: string;
  /** Nobody changed it, or said that it is right, for a year. */
  old?: boolean;
  open_feedback?: number;
  deleted_at?: string;
  purge_at?: string;
  may_edit?: boolean;
  may_delete?: boolean;
}

export interface PageRef {
  urn: string;
  type: string;
  label: string;
  exists: boolean;
  /** "inline": it is a link in the text. "manual": somebody added it. */
  source: string;
}

export interface PageVersion {
  version: number;
  title: string;
  change_summary?: string;
  created_by?: string;
  created_at: string;
  by_agent?: boolean;
  current?: boolean;
}

export interface PageText {
  title: string;
  summary?: string;
  body: string;
  tags?: string[];
}

export type OldPage = PageVersion & PageText;

export interface PageWrite {
  title: string;
  summary: string;
  body: string;
  tags: string[];
}

export interface AlikePage {
  id: string;
  title: string;
  summary?: string;
  updated_by?: string;
  updated_at?: string;
}

export interface SourceInsight {
  id: string;
  text: string;
  category: string;
  status: string;
  captured_by: string;
}

const PAGES = ["knowledge-pages"] as const;
/** One page, under the key that everything reading a page shares. */
const ONE = ["knowledge-page"] as const;
const enc = encodeURIComponent;
const at = (id: string, rest = "") => `/knowledge-pages/${enc(id)}${rest}`;
const send = <T,>(path: string, method: string, body?: unknown, version?: number) =>
  apiFetch<T>(path, { method, headers: basedOn(version), body: body === undefined ? undefined : JSON.stringify(body) });

export function usePagesList(state: ListState) {
  const asked = askTerms("/knowledge-pages/list", state);
  return useServerList<KnowledgePageRow, PagesExtras>({ queryKey: [...PAGES, "list"], path: asked.path, state: asked.state, people: ["changed_by"] });
}

export const usePagesTrash = (state: ListState) =>
  useServerList<TrashedPage, { retention_days: number }>({ queryKey: [...PAGES, "trash"], path: "/knowledge-pages/trash/list", state });

export const readPage = (id: string) => apiFetch<KnowledgePage>(at(id));

export const useOnePage = (id: string) => useQuery({ queryKey: [...ONE, id], queryFn: () => readPage(id), retry: false });

export const usePageFacts = (id: string) => useQuery({ queryKey: [...ONE, id, "facts"], queryFn: () => apiFetch<PageFacts>(at(id, "/facts")), retry: false });

export const usePageRefs = (id: string) =>
  useQuery({ queryKey: [...ONE, id, "refs"], queryFn: () => apiFetch<{ refs: PageRef[] }>(at(id, "/refs")), select: (a) => a.refs });

export const usePageInsights = (id: string, on: boolean) =>
  useQuery({ queryKey: [...ONE, id, "lineage"], queryFn: () => apiFetch<{ insights: SourceInsight[] }>(at(id, "/lineage")), select: (a) => a.insights, enabled: on });

export const usePageVersions = (id: string, offset: number) =>
  useQuery({
    queryKey: [...ONE, id, "versions", offset],
    queryFn: () => apiFetch<{ versions: PageVersion[]; total: number }>(at(id, `/versions/list?offset=${offset}`)),
    placeholderData: (was) => was,
  });

export const useOldPage = (id: string, version: number) =>
  useQuery({ queryKey: [...ONE, id, "version", version], queryFn: () => apiFetch<OldPage>(at(id, `/versions/${version}`)) });

/** Pages with a title like this one. */
export const useAlikePages = (title: string, except: string, on: boolean) =>
  useQuery({
    queryKey: [...PAGES, "similar", title, except],
    queryFn: () => apiFetch<{ pages: AlikePage[] }>(`/knowledge-pages/similar?title=${enc(title)}${except && `&except=${enc(except)}`}`),
    select: (a) => a.pages,
    enabled: on && title.trim().length > 2,
    placeholderData: (was) => was,
  });

export const createPage = (page: PageWrite, force = false) => send<KnowledgePage>("/knowledge-pages", "POST", { ...page, force_new: force });

/** A page that a new one was found to repeat. */
export interface AlikeCandidate {
  id: string;
  title: string;
  /** It comes with the portal, so nothing is added to it. */
  builtin?: boolean;
  /** Nobody, for one that comes with the portal. */
  updated_by?: string;
  updated_at: string;
  can_change: boolean;
}

/** The pages that say nearly the same, when that is why a new one was refused. */
export function alikeOf(error: unknown): AlikeCandidate[] {
  const body = (error as { body?: { candidates?: AlikeCandidate[] } } | null)?.body;
  return body?.candidates ?? [];
}

export const savePage = (id: string, version: number, page: PageWrite & { change_summary?: string }) => send<KnowledgePage>(at(id), "PUT", page, version);
/** Moves a page to Trash, or hides one that comes with the portal or an API. */
export const deletePage = (id: string) => send<unknown>(at(id), "DELETE");
export const restorePage = (id: string) => send<{ page: PageFacts }>(at(id, "/restore"), "POST");
export const restoreBuiltinPages = () => send<{ restored: number }>("/knowledge-pages/restore-builtin", "POST");
/** Says that the version on the screen is still right. It is refused when the page has another one by now. */
export const confirmPage = (id: string, version: number) => send<{ page: PageFacts; undo?: UndoTicket }>(at(id, "/confirm"), "POST", undefined, version);
export const changePageRefs = (id: string, change: { add?: string[]; remove?: string[] }) => send<{ add: string[]; remove: string[] }>(at(id, "/refs"), "POST", change);

export const writeOf = (p: PageText): PageWrite => ({ title: p.title, summary: p.summary ?? "", body: p.body, tags: p.tags ?? [] });

/** Reads the pages again after one was changed. */
export function usePagesRefresh() {
  const qc = useQueryClient();
  return () => Promise.all([PAGES, ONE, ["knowledge-backlinks"], ["knowledge-search"]].map((queryKey) => qc.invalidateQueries({ queryKey })));
}
