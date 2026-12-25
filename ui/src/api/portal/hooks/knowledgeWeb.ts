import { useQuery } from "@tanstack/react-query";

import { apiFetch } from "../client";

// How knowledge belongs together (#3335): pages, what they name, and what
// automations read and make.

/** "text" is a link in a page's text, "hand" a reference somebody added. */
export type HowLinked = "text" | "hand" | "insight" | "reads" | "made_from" | "makes" | "uses";

export interface WebNode {
  ref: string;
  kind: string;
  name: string;
  tags?: string[];
  /** "unknown" is a table that the catalog never listed. */
  state?: "deleted" | "unknown";
  /** How far it is from the item in the middle. */
  step?: number;
  /** Items linked with it that the reader cannot open. */
  hidden: number;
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
  pages?: number;
  /** Pages linked with nothing. */
  alone?: number;
  deleted?: number;
}

export interface WayAnswer extends WebAnswer {
  found: boolean;
}

export interface Reach {
  before: number;
  after: number;
  more: boolean;
}

const KEY = ["knowledge-pages", "graph"] as const;
const read = <T,>(what: string, asked: Record<string, string>) => apiFetch<T>(`/knowledge-pages/graph/${what}?${new URLSearchParams(asked)}`);

/** What is around one item. */
export const useAround = (ref: string, steps: number) =>
  useQuery({ queryKey: [...KEY, "around", ref, steps], queryFn: () => read<WebAnswer>("around", { ref, steps: String(steps) }), enabled: ref !== "", placeholderData: (was) => was, retry: false });

/** All of it, or what belongs to the pages with a tag. */
export const useEverything = (tag: string, on: boolean) =>
  useQuery({ queryKey: [...KEY, "everything", tag], queryFn: () => read<WebAnswer>("everything", tag ? { tag } : {}), enabled: on, placeholderData: (was) => was, retry: false });

/** How two items hang together. */
export const useWay = (from: string, to: string) =>
  useQuery({ queryKey: [...KEY, "way", from, to], queryFn: () => read<WayAnswer>("way", { from, to }), enabled: from !== "" && to !== "", retry: false });

/** How much leads to an item, and away from it. */
export const useReach = (ref: string) => useQuery({ queryKey: [...KEY, "reach", ref], queryFn: () => read<Reach>("reach", { ref }), enabled: ref !== "" });
