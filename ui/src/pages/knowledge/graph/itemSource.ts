import { apiFetch } from "@/api/portal/client";
import type { PickItem, PickSource } from "@/lib/picker";
import { KINDS, OTHER } from "../parts/refKinds";
import type { Network } from "./network";

export interface FoundItem {
  ref: string;
  kind: string;
  name: string;
  /** Where it is, when that tells it apart. */
  where?: string;
}

const path = (q: string, kind: string) => `/knowledge-pages/graph/find?${new URLSearchParams({ q, ...(kind && { kind }) })}`;

/** Everything that knowledge can refer to, found by its name in one search. */
export function itemSource(reasonOf: (reference: string) => string | undefined = () => undefined, kind = ""): PickSource {
  const itemOf = (found: FoundItem): PickItem => {
    const { many, icon } = KINDS[found.kind] ?? OTHER;
    return { id: found.ref, name: found.name, detail: found.where, group: many, icon, reason: reasonOf(found.ref) };
  };
  return {
    word: ["item", "items"],
    placeholder: "Page, table or asset",
    hint: "Enter part of the name.",
    search: async (text, signal) => (text.trim() ? { items: (await apiFetch<{ items: FoundItem[] }>(path(text.trim(), kind), { signal })).items.map(itemOf) } : { items: [] }),
  };
}

/** The items of the network that is loaded, the most linked first, so that an answer never waits. */
export function networkSource({ items, byLinks }: Network, not = ""): PickSource {
  return {
    word: ["item", "items"],
    placeholder: "Search by name",
    items: byLinks.map((i): PickItem => {
      const { ref, kind, name } = items[i]!;
      const { one, icon } = KINDS[kind] ?? OTHER;
      return { id: ref, name, detail: one, icon, reason: ref === not ? "Already selected" : undefined };
    }),
  };
}
