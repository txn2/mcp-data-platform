import type { SearchHit, SearchResponse } from "@/api/portal/types";
import { plural, sayCount } from "@/lib/values";
import { hitDestination } from "./hitDestination";
import { PORTAL } from "./places";

/** The service gives one text for each result: its first line names it, the rest says more. */
export function hitWords(hit: SearchHit): { name: string; more: string } {
  const [name = "", ...rest] = hit.text.trim().split("\n");
  const more = hit.matched?.length ? hit.matched.join(" · ") : rest.join(" ").trim();
  return { name: name.trim() || hit.ref, more };
}

/** Where a result opens, or undefined for one that has no page. */
export function hitHref(hit: SearchHit, isAdmin: boolean): string | undefined {
  return hitDestination(hit, isAdmin) ?? undefined;
}

export const hitKey = (hit: SearchHit) => `${hit.source}:${hit.dimension ?? ""}:${hit.ref}`;

/** Results of every kind as one list, in the order the server gave them (#3589). One without ranks stays as it arrived. */
export function bestFirst(found: SearchResponse | undefined): SearchHit[] {
  return (found?.groups ?? []).flatMap((g) => g.hits).sort((a, b) => (a.rank ?? 0) - (b.rank ?? 0));
}

const BEST = 3;
/** What nobody gave a name. It is a best match only when nothing better matches. */
const UNNAMED = new Set(["memory", "calls", "sessions"]);

/** How many of the first results are the best matches. */
export function bestCount(hits: SearchHit[]): number {
  const unnamed = hits.findIndex((h) => UNNAMED.has(h.source));
  return unnamed > 0 ? Math.min(unnamed, BEST) : BEST;
}

/** How many match but belong to something the reader cannot open. */
export const hiddenCount = (found: SearchResponse | undefined) => (found?.coverage ?? []).reduce((n, c) => n + (c.withheld ?? 0), 0);

export interface Matched {
  n: number;
  /** The service stopped counting. */
  more: boolean;
}

/** How many items match in all. */
export const matchedIn = ({ coverage }: SearchResponse): Matched => ({ n: coverage.reduce((sum, c) => sum + c.matched, 0), more: coverage.some((c) => c.matched_capped) });

/** "6 in Portal, 3 items" */
export function sayHowMany(places: number, items?: Matched): string {
  const said = [places > 0 && `${sayCount(places)} in ${PORTAL}`, items && (items.more ? `more than ${sayCount(items.n)} items` : plural(items.n, "item"))].filter(Boolean).join(", ");
  return said.charAt(0).toUpperCase() + said.slice(1);
}
