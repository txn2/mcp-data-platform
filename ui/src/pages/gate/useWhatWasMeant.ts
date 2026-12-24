import { useMemo, useState } from "react";

import { MIN_SEARCH_LEN, useSearch } from "@/api/portal/hooks";
import type { SearchHit } from "@/api/portal/types";
import { portalNavItems } from "@/components/layout/nav/navItems";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { nearSections, wordsOf } from "@/lib/addressWords";
import { portalSectionVisible } from "@/lib/portalAccess";
import { useDebounced } from "@/lib/useDebounced";
import { bestFirst, hitHref, hitWords } from "@/pages/search/hits";
import { hitKind } from "@/pages/search/kinds";
import { matchPlaces, placesFor } from "@/pages/search/places";
import type { NotHereProps, Place } from "./NotHere";

// What a link opens. Calls, sessions and memories are nobody's lost page.
const SOURCES = ["assets", "knowledge_pages", "prompts", "scripts", "resources", "catalog"];
const MOST = 5;

/** A result as a place to go, unless it has no page. */
function placesOf(hit: SearchHit): Place[] {
  const path = hitHref(hit, false);
  const { one, icon } = hitKind(hit);
  return path ? [{ path, name: hitWords(hit).name, kind: one, icon }] : [];
}

type Meant = Pick<NotHereProps, "near" | "query" | "onQuery" | "found" | "search" | "onSearchAgain" | "allResults">;

/**
 * What an address with nothing behind it was probably meant to open: sections
 * it nearly spells, and what the search finds for the words in it. The server
 * answers a search with only what the reader may open.
 */
export function useWhatWasMeant(route: string): Meant {
  const portal = usePortalAccess();
  const [query, setQuery] = useState(() => wordsOf(route));
  const asked = query.trim();
  const looked = useDebounced(asked, 300);
  const enough = asked.length >= MIN_SEARCH_LEN;
  const { data, isFetching, failureCount, refetch } = useSearch(portal.search ? looked : "", { sources: SOURCES, limit: 20 });

  const near = useMemo(
    () => nearSections(route, portalNavItems.filter((s) => portalSectionVisible(s.path, portal))).map((s) => ({ path: s.path, name: s.label, icon: s.icon })),
    [route, portal],
  );
  const pages = enough ? matchPlaces(placesFor(portal, false), asked).map((p) => ({ path: p.path, name: p.label, kind: p.where, icon: p.icon })) : [];
  // It is asked again by itself after a failure, which the person need not wait for.
  const failed = failureCount > 0;
  const busy = portal.search && enough && ((isFetching && !failed) || asked !== looked);
  return {
    near,
    query,
    onQuery: setQuery,
    found: [...pages, ...bestFirst(data).flatMap(placesOf)].slice(0, MOST),
    search: busy ? "busy" : failed ? "failed" : "ready",
    onSearchAgain: () => void refetch(),
    allResults: portal.search ? `/search?q=${encodeURIComponent(asked)}` : undefined,
  };
}
