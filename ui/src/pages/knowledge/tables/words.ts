import type { AspectName, Change, ContextDocument, Owner } from "@/api/portal/catalog";
import type { CatalogTable } from "@/api/portal/hooks/catalogTables";
import type { Option } from "@/components/ui/choice-field";
import { lastName } from "../parts/catalogPlaces";

export const NOTHING = "Nothing written yet";
export const WHO_READS = "Shown to everyone who can use this connection, and to assistants.";
export const REFUSED = "You no longer have permission to edit the catalog. Copy your text before you leave, and ask an administrator to let you write.";

/** The most characters of a description in a column's own row, and of a longer text. */
export const ROW_MAX = 2_000;
// One save holds a mebibyte, and a character takes up to four bytes.
export const TEXT_MAX = 250_000;

export const ROLES: Option[] = [
  { value: "technical_owner", label: "Technical owner", help: "Maintains the table and knows how it is loaded" },
  { value: "business_owner", label: "Business owner", help: "Decides how the table is used and who can use it" },
  { value: "data_steward", label: "Data steward", help: "Keeps the description and notes correct" },
];

/** What somebody who looks after it does. An assistant may have written another word. */
export const roleOf = (type: string | undefined) => ROLES.find((r) => r.value === type)?.label ?? (type ? spoken(type) : "");

const spoken = (word: string) => `${word.charAt(0).toUpperCase()}${word.slice(1)}`.replace(/_/g, " ");

const PARTS: Record<AspectName, string> = {
  description: "Description",
  tags: "Tags",
  glossary_terms: "Terms",
  owners: "Who looks after it",
  domain: "Domain",
  custom_properties: "More facts",
  structured_properties: "More facts",
  documentation_links: "Links",
  curated_queries: "Example queries",
  incidents: "Known problems",
  context_documents: "Notes for assistants",
};

export const partWord = (aspect: AspectName) => PARTS[aspect] ?? spoken(aspect);

/** What a term, domain or table is called where only its reference was stored. */
type NameOf = (value: string) => string;

const lines = (value: unknown, say: (entry: never) => string) => ((value as never[] | undefined) ?? []).map(say).join("\n");
const facts = (value: unknown) => Object.entries((value as Record<string, unknown> | undefined) ?? {}).map(([k, v]) => `${k}: ${Array.isArray(v) ? v.join(", ") : String(v)}`).join("\n");

const SAY: Record<AspectName, (value: never, nameOf: NameOf) => string> = {
  description: String,
  tags: (value: string[]) => value.join(", "),
  glossary_terms: (value: string[], nameOf) => value.map(nameOf).join(", "),
  domain: (value: string, nameOf) => nameOf(value),
  owners: (value, nameOf) => lines(value, (o: Owner) => [nameOf(o.owner), roleOf(o.type).toLowerCase()].filter(Boolean).join(": ")),
  context_documents: (value) => lines(value, (d: ContextDocument) => [d.title, d.category, d.content].filter(Boolean).join("\n")),
  custom_properties: facts,
  structured_properties: facts,
  documentation_links: (value) => lines(value, (l: { url: string; description?: string }) => [l.description, l.url].filter(Boolean).join(": ")),
  curated_queries: (value) => lines(value, (q: { name: string; sql: string }) => `${q.name}\n${q.sql}`),
  incidents: (value) => lines(value, (i: { title: string; description?: string }) => [i.title, i.description].filter(Boolean).join(": ")),
};

/** A stored part as the text that is compared with the one before. */
export const sayPart = (aspect: AspectName, value: unknown, nameOf: NameOf): string => (value === undefined || value === null ? "" : SAY[aspect](value as never, nameOf));

/** "Description changed", "Tags written" */
export function sayChange({ aspect, previous, value, reverts }: Change): string {
  const word = partWord(aspect);
  if (reverts) return `${word} put back`;
  if (value === undefined || value === null) return `${word} deleted`;
  return `${word} ${previous === undefined || previous === null ? "written" : "changed"}`;
}

/** The name behind each reference and address that a table's parts hold. */
export const namesIn = (table: Pick<CatalogTable, "names">, people: Record<string, string>): NameOf => (value) => {
  const known = table.names?.[value] ?? people[value.toLowerCase()];
  return known ?? (value.startsWith("mcp:") ? lastName(value) : value);
};
