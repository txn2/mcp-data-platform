import type { DefinitionKind } from "@/api/portal/catalog";
import { canonRef } from "@/lib/refScheme";
import { EMPTY_LIST, toAddress, type ListState } from "@/lib/list";

/** The parts of the catalog, each a list with an address of its own. */
export type CatalogPart = "tables" | "glossary" | "tags" | "domains" | "data-products";

const CATALOG = "/knowledge/catalog";

export const CATALOG_PARTS: { id: CatalogPart; label: string; about: string }[] = [
  { id: "tables", label: "Tables", about: "Tables and columns from every connection you can open, with their descriptions, owners and tags. Assistants use these descriptions too." },
  { id: "glossary", label: "Glossary", about: "Definitions of business terms, such as “return” or “net sales”, organized in groups. Assistants use these definitions too." },
  { id: "tags", label: "Tags", about: "Use tags to label tables and columns, such as “checked” or “personal data”. Assets and Resources have separate tags." },
  { id: "domains", label: "Domains", about: "A domain is one area of the business, such as Finance or Marketing. Each table can belong to one domain." },
  { id: "data-products", label: "Data products", about: "A data product is a set of related tables that has an owner and is ready to use." },
];

export const partLabel = (part: CatalogPart) => CATALOG_PARTS.find((p) => p.id === part)!.label;

export const partPath = (part: CatalogPart) => (part === "tables" ? CATALOG : `${CATALOG}/${part}`);

export const PART_OF: Record<DefinitionKind, CatalogPart> = { glossary_term: "glossary", glossary_node: "glossary", tag: "tags", domain: "domains", data_product: "data-products" };

/** The page of one table, term, tag, domain or data product, which remembers the list it is opened from. */
export const thingPath = (reference: string, state: ListState = EMPTY_LIST) => CATALOG + toAddress(state, `?ref=${encodeURIComponent(reference)}`);

/** Opening a table at one of its columns. */
export const columnPath = (reference: string, column: string) => `${thingPath(reference)}&column=${encodeURIComponent(column)}`;

export interface TablePlace {
  kind: string;
  connection: string;
  /** "iceberg.sales.receipts" */
  path: string;
}

const PARTS = /("(?:[^"]|"")*"|[^,"]+)+/g;
const bare = (part: string) => (/^"(?:[^"]|"")*"$/.test(part) ? part.slice(1, -1).replace(/""/g, '"') : part);

/** Where a table is, which its reference says. */
export function placeOf(reference: string): TablePlace {
  const inside = /\((.*)\)$/.exec(canonRef(reference))?.[1] ?? "";
  const [kind = "", connection = "", path = ""] = inside.match(PARTS) ?? [];
  return { kind: bare(kind), connection: bare(connection), path: bare(path) };
}

/** What a table is called when only its reference is known. */
export const lastName = (reference: string) => bare(/("(?:[^"]|"")*"|[^."]+)$/.exec(placeOf(reference).path)?.[1] ?? reference);

/** The schema a table is in, or "" for an operation, whose address has none. */
export const schemaOf = (path: string, type: string) => (isOperation(type) ? "" : path.split(".").slice(0, -1).join("."));

export const isOperation = (type: string) => type.endsWith("_operation");

export const TYPES: Record<string, { word: string; help: string }> = {
  table: { word: "Table", help: "Rows and columns" },
  view: { word: "View", help: "A saved query that is read like a table" },
  registered_table: { word: "Table from a file", help: "Rows of a file or an asset" },
  webhook_table: { word: "Table of what was sent in", help: "Rows that another system sends" },
  api_operation: { word: "API operation", help: "Something that a service can be asked" },
  graphql_operation: { word: "GraphQL operation", help: "Something that a service can be asked" },
};

export const typeWord = (type: string) => TYPES[type]?.word ?? "Table";
