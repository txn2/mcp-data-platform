import { keepPreviousData, useInfiniteQuery, useQuery } from "@tanstack/react-query";

import type { FilterValue, ServerList } from "@/api/list";
import { apiFetch } from "../client";
import { attributesKey, type AttributeKind, type AttributeReason } from "./attributes";

// Everything the reader can open that has one value of an attribute, or is in
// a project with it (#3330).

export type WorkKind = AttributeKind | "epic" | "work_item";

export interface FoundItem {
  kind: WorkKind;
  id: string;
  name: string;
  path?: string;
  facts: Record<string, unknown>;
  /** Why it is here. Without a project it holds the value itself. */
  reasons?: AttributeReason[];
}

export interface FoundWork extends ServerList<FoundItem> {
  /** The value looked for, as a person reads it. */
  values: { attribute: string; label: string; text?: string }[];
  kinds: WorkKind[];
  /** How many are here through a sub-project alone. */
  below: number;
  filters: { kind?: FilterValue[] };
}

export type WorkSort = "name" | "-name" | "owner" | "-owner" | "changed" | "-changed";

export interface WorkAsked {
  /** "client-project.billing-code:is:OPS-4120" */
  term: string;
  q: string;
  kinds: WorkKind[];
  sub: boolean;
  sort: WorkSort;
}

const PAGE = 50;

function read({ term, q, kinds, sub, sort }: WorkAsked, more: Record<string, number>) {
  const s = new URLSearchParams({ attr: term, sort });
  if (q.trim()) s.set("q", q.trim());
  if (!sub) s.set("sub_projects", "false");
  for (const k of kinds) s.append("f.kind", k);
  for (const [name, n] of Object.entries(more)) s.set(name, String(n));
  return apiFetch<FoundWork>(`/attribute-work/list?${s}`);
}

/** The first few of every kind. */
export const useValueWork = (asked: WorkAsked, each: number) =>
  useQuery({ queryKey: [...attributesKey, "work", asked, each], queryFn: () => read(asked, { each }), placeholderData: keepPreviousData, retry: false });

/** All of one kind, a page at a time, once they are asked for. */
export const useValueWorkOf = (kind: WorkKind, asked: WorkAsked, enabled: boolean) =>
  useInfiniteQuery({
    queryKey: [...attributesKey, "work-of", kind, asked],
    queryFn: ({ pageParam }) => read({ ...asked, kinds: [kind] }, { page: pageParam, per_page: PAGE }),
    initialPageParam: 1,
    getNextPageParam: (last, pages) => (pages.length * PAGE < last.total ? pages.length + 1 : undefined),
    enabled,
  });

export interface ValueInUse {
  id: string;
  value: string;
  text: string;
  /** A project that has it. */
  project?: string;
  count: number;
  /** The address names it by its id. */
  by_id?: boolean;
}

/** The values in use that have these words, the most used first. */
export const readValuesInUse = (attribute: string, q: string, signal?: AbortSignal) =>
  apiFetch<{ items: ValueInUse[]; total: number }>(`/attribute-values-in-use?${new URLSearchParams({ attribute, ...(q && { q }) })}`, { signal });
