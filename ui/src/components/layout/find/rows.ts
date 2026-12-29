import { Clock, Search, type LucideIcon } from "lucide-react";
import { useFavorites, useRecents, type LibraryItem } from "@/api/portal/hooks/library";
import { MIN_SEARCH_LEN, useSearch } from "@/api/portal/hooks";
import type { SearchHit } from "@/api/portal/types";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { libraryItemPath } from "@/lib/libraryPath";
import { useDebounced } from "@/lib/useDebounced";
import { bestFirst, hiddenCount, hitHref, hitKey, hitWords, matchedIn, sayHowMany, sayMissing } from "@/pages/search/hits";
import { hitKind, LIBRARY_KINDS } from "@/pages/search/kinds";
import { PORTAL, type Place } from "@/pages/search/places";
import { useMatchingPlaces, usePlaces } from "@/pages/search/usePlaces";
import { useAuthStore } from "@/stores/auth";

/** One line of the list under the search field. */
export interface FindRow {
  key: string;
  icon: LucideIcon;
  name: string;
  /** What it is. */
  detail?: string;
  /** The passage that matches. */
  more?: string;
  /** Where it goes; a row of words searches for them instead. */
  href?: string;
  words?: string;
}

export interface FindGroup {
  label: string;
  rows: FindRow[];
}

export const resultsPath = (words: string) => `/search?q=${encodeURIComponent(words.trim())}`;

const LISTED = 8;
/** How many places of the portal are shown. All results has the others. */
const PLACES = 5;

function ofLibrary(item: LibraryItem): FindRow {
  const kind = LIBRARY_KINDS[item.kind];
  return { key: `${item.kind}:${item.id}`, icon: kind.icon, name: item.name, detail: kind.one, href: libraryItemPath(item) };
}

function ofHit(hit: SearchHit, isAdmin: boolean): FindRow[] {
  const href = hitHref(hit, isAdmin);
  // What has no page of its own is among all results, not here, where a press opens it.
  if (!href) return [];
  const { name, more } = hitWords(hit);
  const kind = hitKind(hit);
  return [{ key: hitKey(hit), icon: kind.icon, name, detail: kind.one, more, href }];
}

const group = (label: string, rows: FindRow[]): FindGroup[] => (rows.length > 0 ? [{ label, rows }] : []);

/** What the list shows before anything is typed. */
function useAtHand(open: boolean, searched: string[]): FindGroup[] {
  const sections = usePlaces().filter((p) => p.where === "Section");
  const recents = useRecents({ limit: 4, enabled: open }).data ?? [];
  const favorites = useFavorites({ enabled: open }).data ?? [];
  const seen = new Set(recents.map((r) => `${r.kind}:${r.id}`));
  return [
    ...group("Recent searches", searched.map((words) => ({ key: `words:${words}`, icon: Clock, name: words, words }))),
    ...group("Recently opened", recents.map(ofLibrary)),
    ...group("Favorites", favorites.filter((f) => !seen.has(`${f.kind}:${f.id}`)).slice(0, 3).map(ofLibrary)),
    ...group("Go to", sections.slice(1, 6).map((p) => ({ key: p.path, icon: p.icon, name: p.label, href: p.path }))),
  ];
}

export interface Found {
  groups: FindGroup[];
  /** Still looking inside items. */
  busy: boolean;
  failed: boolean;
  /** Which kinds did not answer, in a sentence, "" when all did. */
  missing: string;
  /** Nothing but the way to all results. */
  none: boolean;
  /** How many match that the reader cannot open. */
  hidden: number;
  short: boolean;
  retry: () => void;
}

const NOTHING = { busy: false, failed: false, missing: "", none: false, hidden: 0, short: false };

const ofPlace = (p: Place): FindRow => ({ key: `to:${p.path} ${p.label}`, icon: p.icon, name: p.label, detail: p.where, href: p.path });

/** useFound is the list for what is typed: places of the portal at once, then the things that match. */
export function useFound(typed: string, open: boolean, searched: string[]): Found {
  const portal = usePortalAccess();
  const isAdmin = useAuthStore((s) => s.isAdmin());
  const atHand = useAtHand(open, searched);
  const words = typed.trim();
  const places = useMatchingPlaces(words);
  const things = useThings(words, open && portal.search, isAdmin);
  if (!words) return { ...NOTHING, groups: atHand, retry: things.retry };

  const inPortal = group(PORTAL, places.slice(0, PLACES).map(ofPlace));
  if (!portal.search || isShort(words)) return { ...NOTHING, short: portal.search, none: places.length === 0, groups: [...inPortal, ...morePlaces(words, places.length)], retry: things.retry };
  const { rows, matched, ...rest } = things;
  const all = allResults(words, places.length > PLACES && matched ? sayHowMany(places.length, matched) : undefined);
  return { ...rest, short: false, none: !rest.busy && !rest.failed && !rest.missing && places.length + rows.length === 0, groups: [...inPortal, ...group("Items", rows), all] };
}

const isShort = (words: string) => [...words].length < MIN_SEARCH_LEN;

/** The way to all places, where the list has only the first of them. */
const morePlaces = (words: string, count: number) => (count > PLACES && !isShort(words) ? [allResults(words, sayHowMany(count))] : []);

/** useThings is what the search service finds for the words, once typing pauses. */
function useThings(words: string, on: boolean, isAdmin: boolean) {
  const asked = useDebounced(words, 250);
  const search = useSearch(on ? asked : "", { limit: 20 });
  // An answer to earlier words is not one to these.
  const current = asked === words ? search.data : undefined;
  const busy = asked !== words || search.isFetching;
  return {
    rows: bestFirst(current).flatMap((h) => ofHit(h, isAdmin)).slice(0, LISTED),
    busy,
    failed: search.isError && !busy,
    missing: busy ? "" : sayMissing(search.missing),
    hidden: hiddenCount(current),
    matched: current && matchedIn(current),
    retry: () => void search.refetch(),
  };
}

function allResults(words: string, detail?: string): FindGroup {
  const letters = [...words];
  const said = letters.length > 60 ? `${letters.slice(0, 60).join("")}…` : words;
  return { label: "", rows: [{ key: "all", icon: Search, name: `All results for “${said}”`, detail, words }] };
}
