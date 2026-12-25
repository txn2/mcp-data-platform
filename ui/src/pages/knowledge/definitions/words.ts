import { BookA, Folder, Layers, Package, Tag, type LucideIcon } from "lucide-react";

import type { DefinitionKind } from "@/api/portal/catalog";
import type { DefinitionChange, DefinitionRow, UsePlace } from "@/api/portal/hooks/definitions";
import { plural } from "@/lib/values";

export interface DefinitionWords {
  One: string;
  one: string;
  many: string;
  icon: LucideIcon;
  /** Names it by example, where one is made. */
  example: string;
  /** The heading over what has it. */
  where: string;
  put: string;
  none: string;
  /** Only whole tables have it, not single columns. */
  tables: boolean;
}

export const WORDS: Record<DefinitionKind, DefinitionWords> = {
  glossary_term: { One: "Term", one: "term", many: "terms", icon: BookA, example: "Net sales", where: "Tables and columns with this term", put: "Put it on tables or columns", none: "No table or column has this term yet.", tables: false },
  glossary_node: { One: "Group", one: "group", many: "groups", icon: Folder, example: "Finance", where: "In this group", put: "", none: "Nothing is in this group yet.", tables: false },
  tag: { One: "Tag", one: "tag", many: "tags", icon: Tag, example: "checked", where: "Where it is used", put: "Put it on tables or columns", none: "No table or column has it yet.", tables: false },
  domain: { One: "Domain", one: "domain", many: "domains", icon: Layers, example: "Finance", where: "Its tables", put: "Add tables", none: "No table belongs to it yet.", tables: true },
  data_product: { One: "Data product", one: "data product", many: "data products", icon: Package, example: "Sales by store", where: "What is in it", put: "Add tables", none: "No table is in it yet.", tables: true },
};

export const NAME_MAX = 120;
export const TAG_MAX = 50;
/** One request creates or changes a definition with at most this much text. */
export const MEANING_MAX = 100_000;
export const WHO_READS = "Shown to everyone who can open the catalog, and to assistants.";
export const REFUSED = "You no longer have permission to edit the catalog. Copy your text before you leave, and ask an administrator to let you write.";
export const TAKEN = "This name is taken. Choose another one, or open the one that has it.";
export const CREATED = (one: string) => `The ${one} is created. Assistants use it from now on`;
export const SAVED = "Saved. Assistants use it from now on";

export const nameMax = (kind: DefinitionKind) => (kind === "tag" ? TAG_MAX : NAME_MAX);

/** Terms and their groups stand in one list, and can be moved. */
export const isGlossary = (kind: DefinitionKind) => kind === "glossary_term" || kind === "glossary_node";

const NAMED = 3;

/** "“Return” is then there twice." */
export function sayTwice(names: string[]): string {
  if (names.length === 0) return "";
  if (names.length > NAMED) return `${names.length} names are then there twice.`;
  const all = names.map(quoted);
  return `${all.length > 1 ? `${all.slice(0, -1).join(", ")} and ${all[all.length - 1]} are` : `${all[0]} is`} then there twice.`;
}

export const quoted = (name: string) => `“${name}”`;

/** "1 table and 2 columns", or "" where nothing has it. */
export const sayPlaces = ({ tables, columns }: Pick<DefinitionRow, "tables" | "columns">) =>
  [tables > 0 && plural(tables, "table"), columns > 0 && plural(columns, "column")].filter(Boolean).join(" and ");

/** What a new name changes that the person who gives it does not see. */
export const sayUnseen = (n: number) => `A new name also changes ${plural(n, "table or column", "tables and columns")} that you may not open.`;

/** What a group holds, whose list says only how much. */
export const sayInside = (children: number) => (children ? plural(children, "entry", "entries") : "");

/** "receipts_daily" or "receipts_daily, reason" */
export const sayPlace = ({ name, column }: Pick<UsePlace, "name" | "column">) => (column ? `${name}, ${column}` : name);
export const linesOf = (places: UsePlace[] | undefined) => (places ?? []).map(sayPlace).join("\n");

const COUNTED = (n: number, tables: boolean) => plural(n, tables ? "table" : "place");

function sayUsesChange({ added = [], removed = [], hidden }: DefinitionChange, tables: boolean): string {
  if (added.length + removed.length === 0 && hidden) return `Changed on ${plural(hidden, "table")} that you cannot open`;
  if (removed.length === 0) return `${COUNTED(added.length, tables)} added`;
  if (added.length === 0) return `${COUNTED(removed.length, tables)} ${tables ? "taken out" : "taken off"}`;
  return tables ? "Tables changed" : "Where it is used changed";
}

const sayMerged = ({ name, back }: NonNullable<DefinitionChange["merged"]>) => (back ? `${quoted(name)} was taken out again` : `${quoted(name)} was put into it`);

/** Its first name, which nothing was before. */
export const isCreated = ({ what, previous }: DefinitionChange) => what === "name" && !previous;

const OWN: Record<"name" | "description" | "parent", string> = { name: "Name", description: "Meaning", parent: "Group" };

/** What one entry of the history says: "Meaning changed", "2 places added". */
export function sayChange(change: DefinitionChange, tables: boolean): string {
  if (change.what === "uses") return sayUsesChange(change, tables);
  if (change.what === "merged") return sayMerged(change.merged!);
  if (isCreated(change)) return "Created";
  if (change.reverts) return `${OWN[change.what]} put back`;
  return `${OWN[change.what]} ${change.previous ? "changed" : "written"}`;
}
