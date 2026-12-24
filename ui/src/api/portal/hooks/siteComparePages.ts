import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { apiFetch } from "../client";
import type { SiteRedirect } from "./sites";

// What changed in the pages two releases of a site serve (#3571).

/** What became of a path; whitespace is the same once whitespace is read as one space. */
export type PageChangeKind = "different" | "added" | "removed" | "whitespace";

export interface DifferingLine {
  line: number;
  text: string;
}

export interface PageChange {
  path: string;
  change: PageChangeKind;
  /** The first differing lines of a text file, from each side. */
  excerpt?: { from: DifferingLine[]; to: DifferingLine[] };
  /** Why a file has no lines to show. */
  note?: string;
}

export interface PagesComparison {
  counts: Record<PageChangeKind | "identical", number>;
  pages: PageChange[];
  total: number;
  next_offset?: number;
  redirects_added: SiteRedirect[];
  redirects_removed: SiteRedirect[];
  /** What was not compared. */
  left_out?: string;
}

export interface PageDiff {
  path: string;
  change: PageChangeKind | "identical";
  diff: string;
  truncated: boolean;
  note?: string;
}

const root = (site: string) => `/sites/${encodeURIComponent(site)}/compare-pages`;
const key = (site: string, from: number, to: number) => ["sites", site, "compare-pages", from, to];

/** One group of a comparison, read a page at a time. */
export function useComparePages(site: string, from: number, to: number, changes: PageChangeKind[]) {
  return useInfiniteQuery({
    queryKey: [...key(site, from, to), changes.join()],
    retry: false,
    initialPageParam: 0,
    queryFn: ({ pageParam }) => {
      const q = new URLSearchParams({ from: String(from), to: String(to), offset: String(pageParam) });
      for (const c of changes) q.append("change", c);
      return apiFetch<PagesComparison>(`${root(site)}?${q}`);
    },
    getNextPageParam: (last) => last.next_offset || undefined,
  });
}

/** One page's whole change between two releases, as each serves it. */
export function usePageDiff(site: string, from: number, to: number, path: string) {
  return useQuery({
    queryKey: [...key(site, from, to), "diff", path],
    retry: false,
    queryFn: () => apiFetch<PageDiff>(`${root(site)}/diff?${new URLSearchParams({ from: String(from), to: String(to), path })}`),
  });
}
