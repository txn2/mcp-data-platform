import { useMutation } from "@tanstack/react-query";

import type { UndoTicket } from "@/api/changes";
import { apiFetch } from "@/api/portal/client";
import { resourceFetchRaw } from "@/api/resources/client";
import type { PickItem } from "@/lib/picker";
import { formatBytes } from "@/lib/format";
import { environmentPath, post, query, sitePath } from "./base";
import type { SiteJob } from "./jobs";
import { libraryName } from "./resourceFolders";

// Checking a list of addresses against what an environment answers (#3386),
// and the pages a site has, to choose from.

export type AddressResult = "page" | "file" | "redirect" | "not_found" | "endpoint" | "offline" | "unreadable" | "invalid";

export interface CheckedAddress {
  address: string;
  result: AddressResult;
  status?: number;
  /** Where a redirect leads. */
  target?: string;
  content_type?: string;
  /** A page with a similar name. */
  similar?: string;
  /** The folder of Resources that did not answer, for managers. */
  folder?: string;
}

export interface AddressCheck {
  items: CheckedAddress[];
  counts: Partial<Record<AddressResult, number>>;
  release: number;
  environment: string;
  /** Lines that were in the list already. */
  repeated?: number;
  sitemap?: boolean;
  /** The environment is offline or redirects, and these are its answers once it is online. */
  as_online?: boolean;
}

export const useCheckAddresses = (site: string, environment: string) =>
  useMutation({ mutationFn: (text: string) => post<SiteJob<AddressCheck>>(environmentPath(site, environment, "/addresses/check"), { text }) });

export const useAddRedirects = (site: string) =>
  useMutation({ mutationFn: (b: { base: number; redirects: { address: string; to: string }[] }) => post<{ release: number; redirects: number; undo?: UndoTicket }>(sitePath(site, "/addresses/redirects"), b) });

export interface SitePageRow {
  path: string;
  address: string;
  title?: string;
}

/** The pages of an environment, the ones that start with the words first. */
export const findPages = (site: string, environment: string, q: string, signal?: AbortSignal) =>
  apiFetch<{ pages: SitePageRow[]; total: number }>(sitePath(site, `/pages${query({ environment, q: q.trim() })}`), { signal });

export const pageSource = (site: string, environment: string) => async (text: string, signal: AbortSignal): Promise<{ items: PickItem[]; total: number }> => {
  const { pages, total } = await findPages(site, environment, text, signal);
  return { total, items: pages.map((p) => ({ id: p.address, name: p.address, detail: p.title, group: "Pages of this release" })) };
};

/** Files of Resources that can hold a list of addresses. */
export async function searchTexts(q: string, signal: AbortSignal): Promise<{ items: PickItem[]; total: number }> {
  const asked = new URLSearchParams([["f.kind", "text"], ["f.kind", "doc"], ["f.kind", "csv"], ...(q.trim() ? [["q", q.trim()]] : [])]);
  const { items, total } = await apiFetch<{ items: { id: string; name: string; filename: string; library: string; library_name?: string; size_bytes: number }[]; total: number }>(`/resources/list?${asked}`, { signal });
  return { total, items: items.map((r) => ({ id: r.id, name: r.name || r.filename, detail: formatBytes(r.size_bytes), group: libraryName(r.library, r.library_name) })) };
}

export async function readText(resource: string): Promise<string> {
  const res = await resourceFetchRaw(`/${encodeURIComponent(resource)}/content`);
  if (!res.ok) throw new Error("This file could not be read. Choose another one, or paste the list.");
  return res.text();
}
