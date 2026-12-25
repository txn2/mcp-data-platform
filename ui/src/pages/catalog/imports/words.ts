import type { DataHubImport, ImportReport, ImportStatus, SkipCode, SkippedItem } from "@/api/admin/hooks/catalogImports";
import type { Tone } from "@/lib/status";
import { plural, sayNumber } from "@/lib/values";
import { catalogHref } from "@/lib/entityRefs";

export const STATUS: Record<ImportStatus, { word: string; tone: Tone; help?: string }> = {
  running: { word: "Running", tone: "go" },
  finished: { word: "Finished", tone: "ok" },
  failed: { word: "Failed", tone: "bad" },
  stopped: { word: "Stopped", tone: "off" },
  interrupted: { word: "Interrupted", tone: "warn", help: "The portal was restarted before the import ended" },
};

export const PORTAL = "The portal";
const BY_ITSELF = "platform (upgrade from DataHub)";
/** An import that the portal started by itself has no person. */
export const byPortal = (email: string) => email === "" || email === BY_ITSELF;

/** "datahub.example.com:8080" */
export const bare = (address: string) => address.replace(/^https?:\/\//, "");

export const STEPS = ["Reading the glossary, tags and domains", "Reading the tables", "Updating links in pages and memories"];

/** Which step it is on, from 0, and how many tables are done. */
export function progressOf({ progress }: DataHubImport) {
  const at = Math.max(0, (progress?.step ?? 1) - 1);
  return { at, done: progress?.detail === "datasets" ? progress.done : 0, total: progress?.detail === "datasets" && progress.total > 0 ? progress.total : undefined };
}

export const WHY: Record<SkipCode, { what: string; help?: string }> = {
  not_cataloged: { what: "The table is not in the catalog of this portal", help: "Scan the connection that has it, then import again." },
  not_scanned: { what: "It comes from a system that is not scanned", help: "The catalog knows only Trino, APIs and GraphQL services." },
  tableau: { what: "Tableau content is not imported" },
  not_imported: { what: "It refers to something that was not imported", help: "A link in a text stays as it was. A term or a domain is left out." },
  unsupported: { what: "The catalog has nothing of this kind" },
  kept: { what: "Someone changed it in this portal", help: "What this portal has was kept." },
  no_column: { what: "The table has no column with this name" },
  unreadable: { what: "DataHub could not read it", help: "Import again later." },
  invalid: { what: "What DataHub has for it could not be used" },
};

/** The reasons of one import, the most frequent first. */
export const reasonsOf = ({ skipped_by_code: codes }: ImportReport) =>
  (Object.entries(codes) as [SkipCode, number][]).filter(([, n]) => n > 0).sort(([, a], [, b]) => b - a);

const KINDS: Record<string, string> = {
  dataset: "Table", schemaField: "Column", glossaryTerm: "Term", glossaryNode: "Glossary group", tag: "Tag", domain: "Domain", dataProduct: "Data product",
  dashboard: "Dashboard", chart: "Chart", container: "Container", dataJob: "Data job", dataFlow: "Data flow", corpuser: "Person", corpGroup: "Team",
};

/** "mlModel" as "Ml model", for a kind the portal has no word for. */
const spelled = (kind: string) => {
  const words = kind.replace(/([a-z])([A-Z])/g, "$1 $2").toLowerCase();
  return words.charAt(0).toUpperCase() + words.slice(1);
};
export const kindOf = ({ kind, aspect }: SkippedItem) => (aspect ? `${spelled(aspect)} of a ${(KINDS[kind] ?? spelled(kind)).toLowerCase()}` : (KINDS[kind] ?? spelled(kind)));

type Place = NonNullable<SkippedItem["place"]>;
const PLACES: Record<string, { word: string; path: (id: string) => string | null }> = {
  knowledge_page: { word: "knowledge page", path: (id) => `/knowledge/pages/${encodeURIComponent(id)}` },
  memory: { word: "memory", path: (id) => `/knowledge/memory/${encodeURIComponent(id)}` },
  insight: { word: "insight", path: (id) => `/knowledge/insights/${encodeURIComponent(id)}` },
  changeset: { word: "changeset", path: (id) => `/knowledge/changes/${encodeURIComponent(id)}` },
  call: { word: "call", path: (id) => `/admin/calls/${encodeURIComponent(id)}` },
  table: { word: "table", path: (id) => catalogHref(id) },
};
export const placeOf = ({ kind, id }: Place) => ({ word: PLACES[kind]?.word ?? "place", path: PLACES[kind]?.path(id) });

const DEFINED: [string, string, string?][] = [["glossary_term", "glossary term"], ["glossary_node", "glossary group"], ["tag", "tag"], ["domain", "domain"], ["data_product", "data product"]];

/** "42 glossary terms, 18 tags" */
export const sayDefined = ({ definitions }: ImportReport) => DEFINED.filter(([kind]) => definitions[kind]).map(([kind, one]) => plural(definitions[kind]!, one)).join(", ") || "None";

const numberOr = (n: number, more = "") => (n > 0 ? `${sayNumber(n)}${more}` : "None");

/** What an import brought, as a label and a value each. */
export function broughtBy(report: ImportReport): [label: string, value: string][] {
  const { datasets, aspects_written: written, aspects_unchanged: same, lineage_edges: links, rewrite } = report;
  const corrected = Object.values(rewrite?.rewritten ?? {}).reduce((sum, n) => sum + n, 0);
  return [
    ["Tables read in DataHub", sayNumber(datasets.read)],
    ["Tables here with details", sayNumber(datasets.imported)],
    ["Details written", numberOr(written, ", such as descriptions, tags and owners")],
    ["Glossary and tags", sayDefined(report)],
    ["Links between tables", numberOr(links)],
    ["Links corrected", numberOr(corrected, " in pages, memories, insights and calls now lead to this catalog")],
    ...(datasets.from_removed > 0 ? [["From removed tables", `${plural(datasets.from_removed, "table")} took details that DataHub had marked as removed`] as [string, string]] : []),
    ["Already the same", numberOr(same)],
  ];
}

/** What most likely went wrong, in plain words. The technical details stand below it. */
export function sayFailure({ error = "", source_url: address }: DataHubImport): string {
  const server = bare(address).replace(/[:/].*$/, "");
  if (/no such host/.test(error)) return `The portal did not find the server ${server}. Check the address, or ask the person who manages your network.`;
  if (/\b50[234]\b|timeout|timed out|connection re/.test(error)) return "DataHub stopped answering. Try again later.";
  return "The import could not be completed. The technical details say why.";
}

/** What the file with everything that an import left out is called. */
export const skippedName = ({ started_at: at }: DataHubImport) => `not-imported-${at.slice(0, 10)}.csv`;
