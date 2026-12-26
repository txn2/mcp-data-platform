import type { TimeRange } from "@/lib/chartTime";
import { readRange, writeRange } from "@/pages/dashboard/address";
import { PAGE } from "../words";

// The parts of the page Webhooks. A source can have any name, so a part is in
// the query and not in the path (#3490).

export const PARTS = { sources: "Sources", requests: "Requests", refused: "Rejected", servers: "Servers" } as const;
export type Part = keyof typeof PARTS;

export const USUAL: TimeRange = { key: "24h" };

export interface Place {
  part: Part;
  range: TimeRange;
  /** "" for every source. */
  source: string;
}

const isPart = (part: string | null): part is Part => part !== null && Object.keys(PARTS).includes(part);
const only = (values: string[]) => (values.length === 1 ? values[0]! : "");

/** What an address of the page shows. Refused is a list, so its source and time are filters. */
export function readPlace(path: string): Place {
  const q = new URLSearchParams(path.replace(/^[^?]*/, "").replace(/#.*$/, ""));
  const asked = q.get("tab");
  const part = isPart(asked) ? asked : "sources";
  const list = part === "refused";
  return { part, range: readRange(q.get(list ? "f.at" : "at"), USUAL), source: list ? only(q.getAll("f.source")) : (q.get("source") ?? "") };
}

/** The address of a part. The time and the source stay chosen when the part changes. */
export function partPath({ part, range, source }: Place, more: Record<string, string> = {}): string {
  const list = part === "refused";
  const q = new URLSearchParams();
  if (part !== "sources") q.set("tab", part);
  const at = writeRange(range);
  if (at !== USUAL.key) q.set(list ? "f.at" : "at", at);
  if (source) q.set(list ? "f.source" : "source", source);
  for (const [key, value] of Object.entries(more)) q.set(key, value);
  const text = q.toString();
  return text ? `${PAGE}?${text}` : PAGE;
}

export const requestsOf = (source: string): string => partPath({ part: "requests", range: USUAL, source });
export const refusedOf = (source: string, range: TimeRange = USUAL, outcome?: string): string => partPath({ part: "refused", range, source }, outcome ? { "f.outcome": outcome } : {});
