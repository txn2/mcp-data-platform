import { useQuery } from "@tanstack/react-query";

import { apiFetchAt } from "@/api/admin/client";
import type { ServerList } from "@/api/list";
import type { PickItem } from "@/lib/picker";

// The services a person reaches, as the page APIs offers them to choose from (#3424).

export interface Service {
  name: string;
  kind: "api" | "graphql";
  description?: string;
  url?: string;
  /** false: nobody added a description of it, so its operations are not known. */
  listed: boolean;
  /** How many the person may use. */
  operations: number;
}

/** An API catalog, as the administrator's page offers it. */
export interface CatalogChoice {
  id: string;
  name: string;
  version?: string;
  description?: string;
  operations: number;
}

/** A search and its place in the pages of the list, as the server takes them. */
const asked = (text: string, perPage = 50) => new URLSearchParams({ ...(text && { q: text }), per_page: `${perPage}` });

const readServices = (text: string, signal?: AbortSignal) => apiFetchAt<ServerList<Service>>("/api/v1/apis/list", `?${asked(text)}`, { signal });

type CatalogList = Omit<ServerList<never>, "items"> & { catalogs: CatalogChoice[] };
const readCatalogs = (text: string, signal?: AbortSignal) => {
  const q = asked(text);
  q.set("sort", "name");
  return apiFetchAt<CatalogList>("/api/v1/admin/api-catalogs/list", `?${q}`, { signal });
};

export interface Choices<T> {
  items: T[];
  total: number;
}

export async function findServices(text: string, signal?: AbortSignal): Promise<Choices<Service>> {
  const { items, total } = await readServices(text, signal);
  return { items, total };
}

export async function findCatalogs(text: string, signal?: AbortSignal): Promise<Choices<CatalogChoice>> {
  const { catalogs, total } = await readCatalogs(text, signal);
  return { items: catalogs, total };
}

export const useServices = (enabled: boolean) =>
  useQuery({ queryKey: ["api-browse", "services"], queryFn: ({ signal }) => findServices("", signal), enabled });

export const useCatalogChoices = (enabled: boolean) =>
  useQuery({ queryKey: ["api-catalogs", "choices"], queryFn: ({ signal }) => findCatalogs("", signal), enabled });

/** What a page can be about, and how a list to choose from shows it. */
export type SourceItem = Omit<PickItem, "icon">;
