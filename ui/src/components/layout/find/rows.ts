import { ArrowRight, Clock, Search, type LucideIcon } from "lucide-react";
import { useFavorites, useRecents, type LibraryItem } from "@/api/portal/hooks/library";
import { MIN_SEARCH_LEN, useSearch } from "@/api/portal/hooks";
import type { SearchHit } from "@/api/portal/types";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { libraryItemPath } from "@/lib/libraryPath";
import { useDebounced } from "@/lib/useDebounced";
import { bestFirst, hiddenCount, hitHref, hitKey, hitWords } from "@/pages/search/hits";
import { hitKind, LIBRARY_KINDS } from "@/pages/search/kinds";
import { matchPlaces, placesFor } from "@/pages/search/places";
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
  const portal = usePortalAccess();
  const isAdmin = useAuthStore((s) => s.isAdmin());
  const recents = useRecents(4, open).data ?? [];
  const favorites = useFavorites(50, open).data ?? [];
  const seen = new Set(recents.map((r) => `${r.kind}:${r.id}`));
  return [
    ...group("Recent searches", searched.map((words) => ({ key: `words:${words}`, icon: Clock, name: words, words }))),
    ...group("Recently opened", recents.map(ofLibrary)),
    ...group("Favorites", favorites.filter((f) => !seen.has(`${f.kind}:${f.id}`)).slice(0, 3).map(ofLibrary)),
    ...group("Go to", placesFor(portal, isAdmin).slice(1, 6).map((p) => ({ key: p.path, icon: ArrowRight, name: p.label, href: p.path }))),
  ];
}

export interface Found {
  groups: FindGroup[];
  /** Still looking inside items. */
  busy: boolean;
  failed: boolean;
  /** Nothing but the way to all results. */
  none: boolean;
  /** How many match that the reader cannot open. */
  hidden: number;
  short: boolean;
  retry: () => void;
}

const NOTHING = { busy: false, failed: false, none: false, hidden: 0, short: false };

/** useFound is the list for what is typed: pages by name at once, then the things that match. */
export function useFound(typed: string, open: boolean, searched: string[]): Found {
  const portal = usePortalAccess();
  const isAdmin = useAuthStore((s) => s.isAdmin());
  const atHand = useAtHand(open, searched);
  const words = typed.trim();
  const things = useThings(words, open && portal.search, isAdmin);
  if (!words) return { ...NOTHING, groups: atHand, retry: things.retry };

  const places = matchPlaces(placesFor(portal, isAdmin), words).slice(0, 3).map((p) => ({ key: `to:${p.path}`, icon: ArrowRight, name: p.label, detail: p.where, href: p.path }));
  const pages = group("Go to", places);
  if (!portal.search || [...words].length < MIN_SEARCH_LEN) {
    return { ...NOTHING, short: portal.search, none: places.length === 0, groups: pages, retry: things.retry };
  }
  const { rows, ...rest } = things;
  return { ...rest, short: false, none: !rest.busy && !rest.failed && places.length + rows.length === 0, groups: [...pages, ...group("Items", rows), allResults(words)] };
}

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
    hidden: hiddenCount(current),
    retry: () => void search.refetch(),
  };
}

function allResults(words: string): FindGroup {
  const letters = [...words];
  const said = letters.length > 60 ? `${letters.slice(0, 60).join("")}…` : words;
  return { label: "", rows: [{ key: "all", icon: Search, name: `All results for “${said}”`, words }] };
}
