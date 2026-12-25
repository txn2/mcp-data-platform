import { FolderKanban, Layers, SquareCheck, type LucideIcon } from "lucide-react";

import type { WorkAsked, WorkKind, WorkSort } from "@/api/portal/hooks/attributeWork";
import { attributeRef, KINDS, VALUE_ID } from "@/components/attributes/attributeFormat";
import { formatTerm } from "@/components/attributes/attributeTerms";

// The address of everything with one attribute value, and what its kinds are called.

/** In the order they are shown. */
export const ORDER: WorkKind[] = ["project", "epic", "work_item", "site", "application", "automation", "asset", "collection", "resource", "resource_folder", "knowledge_page", "prompt", "connection", "webhook_source"];

export function kindWords(kind: WorkKind): { icon: LucideIcon; many: string } {
  if (kind === "epic") return { icon: Layers, many: "Epics" };
  if (kind === "work_item") return { icon: SquareCheck, many: "Work items" };
  return KINDS[kind] ?? { icon: FolderKanban, many: "Other items" };
}

const PATTERN = /^\/attributes\/([^/]+)\/([^/]+)\/([^/]+)$/;
const SORTS: WorkSort[] = ["name", "-name", "owner", "-owner", "changed", "-changed"];

/** One part of the address. One that was typed and does not decode is read as it is. */
function segment(s: string): string {
  try {
    return decodeURIComponent(s);
  } catch {
    return s;
  }
}

/** What an address names: the attribute, and its value as text where the address has it. */
export function readValue(route: string): { ref: string; term: string; typed: string } {
  const [group = "", attribute = "", value = ""] = (PATTERN.exec(route) ?? []).slice(1).map(segment);
  const ref = attributeRef(group, attribute);
  const byID = VALUE_ID.test(value);
  return { ref, term: formatTerm({ attribute: ref, op: byID ? "id" : "is", value }), typed: byID ? "" : value };
}

export type Look = Omit<WorkAsked, "term">;
export const NO_LOOK: Look = { q: "", kinds: [], sub: true, sort: "name" };

export function readLook(location: string): Look {
  const q = new URLSearchParams(location.split("#")[0]!.split("?")[1] ?? "");
  const sort = q.get("sort") as WorkSort;
  return { q: q.get("q") ?? "", kinds: (q.get("kinds") ?? "").split(",").filter((k): k is WorkKind => ORDER.includes(k as WorkKind)), sub: q.get("sub") !== "0", sort: SORTS.includes(sort) ? sort : "name" };
}

export function writeLook(path: string, { q, kinds, sub, sort }: Look): string {
  const s = new URLSearchParams();
  if (q) s.set("q", q);
  if (kinds.length) s.set("kinds", kinds.join(","));
  if (!sub) s.set("sub", "0");
  if (sort !== "name") s.set("sort", sort);
  return s.size ? `${path}?${s}` : path;
}

/** An attribute's label inside a sentence: "billing code", but "PO number". */
export function inSentence(label: string): string {
  return /^[A-Z][a-z]/.test(label) ? label[0]!.toLowerCase() + label.slice(1) : label;
}
