import { BookA, Folder, Layers, Package, Tag, type LucideIcon } from "lucide-react";

import type { DefinitionKind } from "@/api/portal/catalog";
import { findDefinitions, type DefinitionRow } from "@/api/portal/hooks/definitions";
import { markdownToPlainText } from "@/lib/markdownText";
import type { PickItem, PickSource } from "@/lib/picker";
import { plural } from "@/lib/values";
import { short } from "../insights/words";

const ICONS: Record<DefinitionKind, LucideIcon> = { glossary_term: BookA, glossary_node: Folder, tag: Tag, domain: Layers, data_product: Package };
const LINE = 120;

/** One that is chosen already, as its field shows it before the list is read. */
export const chosenItem = (kind: DefinitionKind, id: string, name: string): PickItem => ({ id, name, icon: ICONS[kind] });

/** Where it is used, for the ones whose name says little. */
const usedOn = ({ tables, columns }: DefinitionRow) => {
  const parts = [tables > 0 && plural(tables, "table"), columns > 0 && plural(columns, "column")].filter(Boolean);
  return parts.length ? `On ${parts.join(" and ")}` : "";
};

function itemOf(row: DefinitionRow, by: "name" | "reference"): PickItem {
  const meaning = short(markdownToPlainText(row.description), LINE);
  const inside = row.path.length ? `In ${row.path.join(" › ")}` : "";
  return { id: by === "name" ? row.name : row.reference, name: row.name, detail: [meaning || usedOn(row), inside].filter(Boolean).join(". ") || undefined, icon: ICONS[row.kind] };
}

const search = (kind: DefinitionKind, by: "name" | "reference", without = "") => async (text: string, signal: AbortSignal) => {
  const { items, total } = await findDefinitions([kind], text, signal);
  return { items: items.filter((row) => row.reference !== without).map((row) => itemOf(row, by)), total };
};

const TAG_MAX = 50;

/** Tags are kept by their name, so a new word becomes a tag. */
export const TAGS: PickSource = {
  word: ["tag", "tags"],
  placeholder: "Search tags, or type a new one",
  search: search("tag", "name"),
  create: { label: "Create the tag", make: (name) => (name.trim() && [...name.trim()].length <= TAG_MAX ? { id: name.trim(), name: name.trim(), detail: "A new tag. Nothing has it yet", icon: Tag, fresh: "New" } : null) },
};

export const TERMS: PickSource = { word: ["term", "terms"], placeholder: "Search terms and meanings", search: search("glossary_term", "reference") };
export const DOMAINS: PickSource = { word: ["domain", "domains"], placeholder: "Search domains", search: search("domain", "reference") };

/** The groups of the glossary, without the one that is moved. */
export const groupsWithout = (reference = ""): PickSource => ({ word: ["group", "groups"], placeholder: "Search groups", search: search("glossary_node", "reference", reference) });

/** The other tags, for putting one together with another. */
export const tagsWithout = (reference: string): PickSource => ({ word: ["tag", "tags"], placeholder: "Search tags", search: search("tag", "reference", reference) });
