import type { DefinitionKind } from "@/api/portal/catalog";
import { PART_OF, partPath } from "../parts/catalogPlaces";

const SHORT = { glossary_term: "term", glossary_node: "group", tag: "tag", domain: "domain", data_product: "data-product" } as const satisfies Record<DefinitionKind, string>;

/** Where a new one is written. `inside` is the group it starts in. */
export function newPath(kind: DefinitionKind, inside = ""): string {
  const query = new URLSearchParams({ new: SHORT[kind], ...(inside && { in: inside }) });
  return `${partPath(PART_OF[kind])}?${query}`;
}

const searchOf = (path: string) => new URLSearchParams(/\?[^#]*/.exec(path)?.[0]);

/** What the address asks to be written, if anything. */
export function newIn(path: string): { kind: DefinitionKind; inside: string } | null {
  const search = searchOf(path);
  const kind = (Object.keys(SHORT) as DefinitionKind[]).find((k) => SHORT[k] === search.get("new"));
  return kind ? { kind, inside: search.get("in") ?? "" } : null;
}

/** Whether the glossary shows its groups, in place of its terms. */
export const showsGroups = (path: string) => searchOf(path).get("show") === "groups";
export const glossaryPath = (groups: boolean) => partPath("glossary") + (groups ? "?show=groups" : "");
