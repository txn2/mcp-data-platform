import type { SearchHit, SearchResponse } from "@/api/portal/types";
import { hitDestination } from "@/pages/knowledge/hub/hitDestination";

/** The service gives one text for each result: its first line names it, the rest says more. */
export function hitWords(hit: SearchHit): { name: string; more: string } {
  const [name = "", ...rest] = hit.text.trim().split("\n");
  const more = hit.matched?.length ? hit.matched.join(" · ") : rest.join(" ").trim();
  return { name: name.trim() || hit.ref, more };
}

/** Where a result opens, or undefined for one that has no page. */
export function hitHref(hit: SearchHit, isAdmin: boolean): string | undefined {
  const to = hitDestination(hit, isAdmin);
  if (!to) return undefined;
  return "href" in to ? to.href : `/knowledge#${to.tab}`;
}

export const hitKey = (hit: SearchHit) => `${hit.source}:${hit.dimension ?? ""}:${hit.ref}`;

/** Results of every kind as one list, the best first. */
export function bestFirst(found: SearchResponse | undefined): SearchHit[] {
  return (found?.groups ?? []).flatMap((g) => g.hits).sort((a, b) => b.score - a.score);
}

/** How many match but belong to something the reader cannot open. */
export const hiddenCount = (found: SearchResponse | undefined) => (found?.coverage ?? []).reduce((n, c) => n + (c.withheld ?? 0), 0);
