import { FOUND_KINDS, type FoundKind } from "@/api/portal/hooks/knowledgeSearch";

// What is searched stands in the address, so that a search can be sent to
// somebody, and Back brings it back.

export const SEARCH_PATH = "/knowledge";

export interface Asked {
  words: string;
  kinds: FoundKind[];
  terms: string[];
  by: "best" | "kind";
}

const isKind = (k: string): k is FoundKind => (FOUND_KINDS as readonly string[]).includes(k);

export function readAsked(path: string): Asked {
  const query = new URLSearchParams(/\?([^#]*)/.exec(path)?.[1] ?? "");
  return { words: query.get("q") ?? "", kinds: [...new Set(query.getAll("kind").filter(isKind))], terms: query.getAll("attr"), by: query.get("by") === "kind" ? "kind" : "best" };
}

export function askedPath({ words, kinds, terms, by }: Partial<Asked>): string {
  const query = new URLSearchParams([
    ...(words ? [["q", words]] : []),
    ...(kinds ?? []).map((k) => ["kind", k]),
    ...(terms ?? []).map((t) => ["attr", t]),
    ...(by === "kind" ? [["by", by]] : []),
  ]);
  return SEARCH_PATH + (query.size ? `?${query}` : "");
}
