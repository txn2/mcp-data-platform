import { keepPreviousData, useQuery } from "@tanstack/react-query";

import { apiFetch } from "../client";

// Searching everything the reader may open, from the Knowledge section (#3333):
// one list of results in one order, with how many there are of each kind.

/** The order the kinds are shown in. */
export const FOUND_KINDS = ["page", "table", "term", "tag", "insight", "memory", "asset", "file", "prompt", "automation", "call", "session", "operation", "connection", "attribute", "feedback", "work"] as const;

export type FoundKind = (typeof FOUND_KINDS)[number];

export interface Found {
  kind: FoundKind;
  id: string;
  reference?: string;
  name: string;
  text: string;
  /** Where it stands: a project, a folder, a group of the glossary. */
  place?: string;
  /** Empty for what the portal itself made. */
  by?: string;
  changed_at?: string;
  status?: string;
  tables: { reference: string; name: string }[];
  /** The pieces of its name and text that the search is in. */
  words: string[];
  /** How it was found when neither shows it, such as by an attribute. */
  matched: string[];
  /** Where the portal opens it, when that is not at its id. */
  path?: string;
}

export interface KindFound {
  kind: FoundKind;
  matched: number;
  /** There are more than were counted. */
  more: boolean;
  /** On connections that the reader has no access to. */
  hidden: number;
  failed: boolean;
}

export interface FoundAnswer {
  items: Found[];
  kinds: KindFound[];
  hidden: number;
  /** Only the words were compared, and not what they mean. */
  words_only: boolean;
}

export interface KindHeld {
  kind: FoundKind;
  count?: number;
}

/** The most results one search answers. */
export const MOST_FOUND = 50;
export const SHORTEST = 2;
export const LONGEST = 200;

const KEY = ["knowledge-search"] as const;

export function useFound({ words, kinds, terms }: { words: string; kinds: FoundKind[]; terms: string[] }) {
  const query = new URLSearchParams([...(words ? [["q", words]] : []), ...kinds.map((k) => ["kind", k]), ...terms.map((t) => ["attr", t])]).toString();
  return useQuery({
    queryKey: [...KEY, query],
    queryFn: ({ signal }) => apiFetch<FoundAnswer>(`/search/results?${query}`, { signal }),
    enabled: [...words].length >= SHORTEST || (words === "" && terms.length > 0),
    // While one more letter is searched, what was found before stays in view.
    placeholderData: keepPreviousData,
    retry: false,
  });
}

/** Everything the reader can search, with how much there is of it where that is known. */
export const useKindsHeld = () => useQuery({ queryKey: [...KEY, "kinds"], queryFn: () => apiFetch<{ kinds: KindHeld[] }>("/search/kinds"), select: (a) => a.kinds });
