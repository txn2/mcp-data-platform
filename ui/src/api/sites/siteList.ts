import { useMutation, useQuery } from "@tanstack/react-query";

import { useServerList, type FilterValue } from "@/api/list";
import { apiFetch } from "@/api/portal/client";
import type { ListState } from "@/lib/list";
import type { Findable } from "@/lib/listSearch";
import { post, SITES } from "./base";
import type { EnvironmentStatus, Site } from "./site";

// The Sites list (#3378).

export interface SiteNote {
  kind: "domain" | "offline" | "redirect" | "behind" | "not_live" | "branch" | "new";
  environment?: string;
  /** How many releases it is behind. */
  behind?: number;
  /** The site a branch was made from. */
  of?: string;
}

export interface SiteRow {
  id: string;
  name: string;
  description: string;
  owner_email: string;
  created_at: string;
  /** The most serious first. Nothing: it is up to date. */
  status: SiteNote[];
  address: string;
  more_addresses: number;
  /** Its own domains, which a search finds it by. */
  own_addresses?: string[];
  open_to: "anyone" | "people";
  /** Missing where requests are not counted. */
  requests_24h?: number;
  environments: { name: string; release: number; status: EnvironmentStatus }[];
  /** The environment its picture shows, "" for none. */
  picture_of?: string;
  projects: { id: string; name: string }[];
  attributes: { filter: string; label: string; values: string[] }[];
  manage: boolean;
  own: boolean;
  delete: boolean;
}

export interface SiteGroup {
  /** "" for the sites in no project. */
  project_id: string;
  project: string;
  total: number;
  items: SiteRow[];
}

interface More {
  need_attention: number;
  groups?: SiteGroup[];
  removed_filters?: string[];
  /** Empty: sites have no address of their own. */
  pages_domain: string;
  can_create: boolean;
  admin: boolean;
}

export const useSiteList = (state: ListState, attributes: string[], grouped: boolean) =>
  useServerList<SiteRow, More>({ queryKey: [...SITES, "list"], path: listPath(attributes, grouped), state, people: ["owner"], found: grouped ? undefined : found });

const found = (s: SiteRow): Findable => ({ names: [s.name], text: [s.description, ...(s.own_addresses ?? [])], owners: [{ address: s.owner_email }] });

function listPath(attributes: string[], grouped: boolean) {
  const q = new URLSearchParams(attributes.map((a) => ["attr", a]));
  if (grouped) q.set("group", "project");
  const text = q.toString();
  return text ? `/sites/list?${text}` : "/sites/list";
}

/** Sites to choose from, by a part of the name. */
export const findSites = (q: string, signal?: AbortSignal) => apiFetch<{ items: SiteRow[]; total: number; filters: Record<string, FilterValue[]> }>(`/sites/list?${new URLSearchParams({ q, per_page: "50" })}`, { signal });

export const useCreateSite = () => useMutation({ mutationFn: (site: { name: string; description: string }) => post<Site>("/sites", site) });

export interface SiteLimits {
  max_release_files: number;
  max_file_bytes: number;
  max_release_bytes: number;
  crawl_max_pages: number;
  crawl_max_bytes: number;
}

/** What an administrator allows for every site. */
export const useSiteLimits = () =>
  useQuery({ queryKey: [...SITES, "limits"], queryFn: () => apiFetch<{ limits: SiteLimits; pages_domain: string; admin: boolean }>("/sites?limit=1"), staleTime: 300_000 });
