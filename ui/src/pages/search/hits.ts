import { laidOver } from "@/api/portal/hooks/knowledge-pages";
import type { SearchHit, SearchResponse } from "@/api/portal/types";
import { plural, sayCount } from "@/lib/values";
import { hitDestination } from "./hitDestination";
import { kindOf } from "./kinds";
import { markdownToPlainText } from "@/lib/markdownText";
import { PORTAL } from "./places";

/** The service gives one text for each result: its first line names it, the rest says more. */
export function hitWords(hit: SearchHit): { name: string; more: string } {
  const [name = "", ...rest] = hit.text.trim().split("\n");
  // A collection's description is written in Markdown.
  const said = hit.source === "collections" ? markdownToPlainText(rest.join("\n")) : rest.join(" ");
  const more = hit.matched?.length ? hit.matched.join(" · ") : said.replace(/\s+/g, " ").trim();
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

const LISTED_KINDS = 4;

const NO_MEANING = "Results that are close in meaning are missing.";

/**
 * sayMissing says what a search came back without: the kinds that did not
 * answer (#3699), and what is close in meaning when only words were compared
 * (#3716). "" when nothing is missing.
 */
export const sayMissing = ({ missing, noMeaning }: { missing: string[]; noMeaning: boolean }) =>
  [sayKinds(missing), noMeaning && NO_MEANING].filter(Boolean).join(" ");

function sayKinds(sources: string[]): string {
  if (sources.length === 0) return "";
  const names = [...new Set(sources.filter(Boolean).map((s) => kindOf(s).many))];
  if (names.length === 0) return "Some results are missing.";
  const listed = names.length > LISTED_KINDS ? [...names.slice(0, LISTED_KINDS - 1), `${names.length - LISTED_KINDS + 1} more types`] : names;
  const last = listed[listed.length - 1]!;
  const said = listed.length > 1 ? `${listed.slice(0, -1).join(", ")} and ${last}` : last;
  return `Results are missing from ${said}.`;
}

export interface Matched {
  n: number;
  /** The service stopped counting. */
  more: boolean;
}

/**
 * withKnown is one kind's results when only its words were compared, with those
 * of the kind that the search of every kind found before by meaning (#3716).
 */
export function withKnown(one: SearchResponse | undefined, all: SearchResponse | undefined, kind: string): SearchResponse | undefined {
  if (!one || !all) return one;
  return laidOver(one, { ...all, groups: all.groups.filter((g) => g.source === kind), coverage: all.coverage.filter((c) => c.source === kind) });
}

/** countedBy is how many there are of each kind, that of one kind from the search of that kind. */
export function countedBy(all: SearchResponse | undefined, one: SearchResponse | undefined, kind: string): SearchResponse | undefined {
  const own = one?.coverage.find((c) => c.source === kind);
  if (!all || !own) return all;
  return { ...all, coverage: [...all.coverage.filter((c) => c.source !== kind), own] };
}

/** How many items match in all. */
export const matchedIn = ({ coverage }: SearchResponse): Matched => ({ n: coverage.reduce((sum, c) => sum + c.matched, 0), more: coverage.some((c) => c.matched_capped) });

/** "6 in Portal, 3 items" */
export function sayHowMany(places: number, items?: Matched): string {
  const said = [places > 0 && `${sayCount(places)} in ${PORTAL}`, items && (items.more ? `more than ${sayCount(items.n)} items` : plural(items.n, "item"))].filter(Boolean).join(", ");
  return said.charAt(0).toUpperCase() + said.slice(1);
}
