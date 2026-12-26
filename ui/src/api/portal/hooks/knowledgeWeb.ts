import { useQuery } from "@tanstack/react-query";

import { apiFetch } from "../client";

// The knowledge graph (#3335, #3618): pages, what they mention, and what
// automations read and make.

/** "text" is a link in a page's text, "hand" a reference somebody added. */
export type HowLinked = "text" | "hand" | "insight" | "reads" | "made_from" | "makes" | "uses" | "contains";

export interface WebNode {
  ref: string;
  kind: string;
  /** Empty for a deleted item of which only the reference is known. */
  name: string;
  /** "unknown" is a table that the catalog never listed. */
  state?: "deleted" | "unknown";
  /** Items linked with it that the reader cannot open. */
  hidden?: number;
}

export interface WebEdge {
  from: string;
  to: string;
  how: HowLinked[];
}

export interface WebAnswer {
  nodes: WebNode[];
  edges: WebEdge[];
  /** There is more than is answered. */
  cut: boolean;
}

const FRESH = 60_000;

/**
 * The whole network in one answer. `ref` is an item that has to be in it, also
 * where there are more items than are answered. Without it, all is as usual.
 */
export const useNetwork = (ref: string, on = true) =>
  useQuery({
    queryKey: ["knowledge-pages", "graph", ref],
    queryFn: () => apiFetch<WebAnswer>(`/knowledge-pages/graph/everything${ref && `?${new URLSearchParams({ ref })}`}`),
    enabled: on,
    staleTime: FRESH,
    retry: false,
  });
