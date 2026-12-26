import type { AspectName, Aspects, BrowseEntry, Change, DatasetSummary, DefinitionKind, Use } from "@/api/portal/catalog";
import type { CatalogRow, CatalogTable, PartVersions } from "@/api/portal/hooks/catalogTables";
import { canonRef } from "@/lib/refScheme";
import { seedDefinitions, seedLineage, seedProducts, seedSchema, seedTables, type SeedDefinition, type SeedTable } from "./catalogSeed";
import { ago, ME } from "./insights";
import { isAnalyst } from "./projectStore";

// The data catalog of the mock portal: what is written on tables, columns and
// definitions, with its history. A change is seen by the next read, as it is
// on a server, and one step back brings the state before it.

export interface OwnChange {
  id: string;
  reference: string;
  what: "name" | "parent" | "description" | "uses" | "merged";
  previous?: string;
  value?: string;
  added?: string[];
  removed?: string[];
  merged?: { name: string; back: boolean; changed: number; same: number };
  reverts?: string;
  written_by: string;
  written_at: string;
}

interface Store {
  tables: SeedTable[];
  definitions: SeedDefinition[];
  products: Record<string, string[]>;
  history: Change[];
  own: OwnChange[];
}

let made = 0;
const newId = () => `change-${++made}`;
const PEOPLE = ["lisa.chang", "david.park", "marcus.johnson", "emily.watson"].map((n) => `${n}@example.com`);
const someone = (i: number) => PEOPLE[i % PEOPLE.length]!;

function firstHistory(): Change[] {
  const out: Change[] = [];
  const add = (reference: string, aspects: Aspects, i: number) => {
    for (const [aspect, value] of Object.entries(aspects)) out.push({ id: newId(), reference, aspect: aspect as AspectName, version: 1, value, written_by: someone(i), written_at: ago(200 - i) });
  };
  seedTables.forEach((t, i) => {
    add(t.reference, t.aspects, i);
    t.columns.forEach((c) => add(columnOf(t.reference, c.name), c.aspects, i));
  });
  const [receipts] = seedTables;
  const now = receipts!.aspects.description!;
  out.push(
    { id: newId(), reference: receipts!.reference, aspect: "description", version: 2, previous: now, value: "Every receipt from the tills, one row each. Loaded each night.", written_by: someone(1), written_at: ago(90) },
    { id: newId(), reference: receipts!.reference, aspect: "description", version: 3, previous: "Every receipt from the tills, one row each. Loaded each night.", value: now, written_by: someone(0), written_at: ago(3) },
    { id: newId(), reference: receipts!.reference, aspect: "tags", version: 2, previous: ["daily"], value: receipts!.aspects.tags, written_by: ME, written_at: ago(0.1) },
  );
  return out;
}

const firstOwn = (): OwnChange[] => seedDefinitions.flatMap((d, i): OwnChange[] => [
  { id: newId(), reference: d.reference, what: "name", value: d.name, written_by: someone(i), written_at: ago(150 - i) },
  ...(d.aspects.description ? [{ id: newId(), reference: d.reference, what: "description" as const, value: d.aspects.description, written_by: someone(i + 1), written_at: ago(149 - i) }] : []),
  ...(d.id === "t4" ? [
    { id: newId(), reference: d.reference, what: "description" as const, previous: "Everything that comes back.", value: d.aspects.description, written_by: someone(0), written_at: ago(1.2) },
    { id: newId(), reference: d.reference, what: "uses" as const, added: [columnOf(seedTables[1]!.reference, "amount")], removed: [], written_by: someone(2), written_at: ago(0.9) },
  ] : []),
]);

export const columnOf = (table: string, column: string) => `${table.replace("mcp:dataset:(", "mcp:column:(").slice(0, -1)},${column})`;

let store: Store = { tables: structuredClone(seedTables), definitions: structuredClone(seedDefinitions), products: structuredClone(seedProducts), history: firstHistory(), own: firstOwn() };

/** What brings back the catalog as it is now. */
export function catalogNow(): () => void {
  const kept = structuredClone(store);
  return () => { store = kept; };
}

export const writes = () => !isAnalyst();
const reached = () => store.tables.filter((t) => !t.closed || writes());
export const seesTable = (reference: string) => reached().some((t) => t.reference === reference);
export const findTable = (reference: string) => reached().find((t) => t.reference === canonRef(reference));
const rowName = (reference: string) => store.definitions.find((d) => d.reference === reference)?.name;

/** The table and the column that a reference names. */
function placeIn(reference: string): { table?: SeedTable; column?: string; aspects?: Aspects } {
  const [, inside, column] = /^mcp:column:\((.*),([^,]+)\)$/.exec(reference) ?? [];
  const table = findTable(inside ? `mcp:dataset:(${inside})` : reference);
  return { table, column, aspects: column ? table?.columns.find((c) => c.name === column)?.aspects : table?.aspects };
}

export const aspectsOf = (reference: string): Aspects | undefined => placeIn(reference).aspects;

export const historyOf = (reference: string): Change[] => store.history.filter((c) => c.reference === reference).sort((a, b) => b.written_at.localeCompare(a.written_at) || b.version - a.version);

export function versionsOf(reference: string): PartVersions {
  const out: PartVersions = {};
  for (const c of historyOf(reference)) out[c.aspect] ??= { version: String(c.version), changed_by: c.written_by, changed_at: c.written_at };
  return out;
}

/** Writes one part. Nothing in it clears it. */
export function writeAspect(reference: string, aspect: AspectName, value: unknown, reverts?: string): Change | undefined {
  const aspects = aspectsOf(reference) as Record<string, unknown> | undefined;
  if (!aspects) return undefined;
  const previous = aspects[aspect];
  const empty = value === null || value === undefined || value === "" || (typeof value === "object" && Object.keys(value).length === 0);
  if (empty) delete aspects[aspect];
  else aspects[aspect] = value;
  const version = Number(versionsOf(reference)[aspect]?.version ?? 0) + 1;
  const change: Change = { id: newId(), reference, aspect, version, previous, value: empty ? undefined : value, written_by: ME, written_at: new Date().toISOString(), reverts };
  store.history.push(change);
  return change;
}

/** Everything that is under a name of the catalog's table list. */
function rowOf(t: SeedTable): CatalogRow {
  const { description, tags = [], owners = [], domain } = t.aspects;
  return {
    reference: t.reference, connection_kind: t.connection_kind, connection: t.connection, path: t.path, name: t.name, type: t.type, description, tags, owners, domain, domain_name: domain && rowName(domain),
    columns: t.columns.length, columns_described: t.columns.filter((c) => c.aspects.description).length, same_name: reached().filter((x) => x.name === t.name).length > 1 || undefined, removed_at: t.removed_at,
  };
}

export const tableRows = (): CatalogRow[] => reached().map(rowOf).sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true }));

export function readCatalogTable(reference: string): CatalogTable | undefined {
  const t = findTable(reference);
  if (!t) return undefined;
  const named = [...(t.aspects.glossary_terms ?? []), t.aspects.domain ?? "", ...t.columns.flatMap((c) => c.aspects.glossary_terms ?? [])];
  return {
    id: t.reference, reference: t.reference, name: t.name, type: t.type, schema_document: t.schema_document, columns: t.columns, aspects: t.aspects, removed_at: t.removed_at,
    live_reference: t.removed_at ? reached().find((x) => x.path === t.path && !x.removed_at)?.reference : undefined, created_at: ago(200), updated_at: ago(1), scanned_at: ago(0.2),
    upstream: seedLineage.filter((h) => h.target === t.reference), downstream: seedLineage.filter((h) => h.source === t.reference),
    names: Object.fromEntries(named.flatMap((r) => { const name = rowName(r); return name ? [[r, name]] : []; })), writable: writes(),
    versions: versionsOf(t.reference), column_versions: Object.fromEntries(t.columns.map((c) => [c.name, versionsOf(columnOf(t.reference, c.name))])),
  };
}

export const schemaOf = (reference: string) => (canonRef(reference) === seedSchema.reference ? seedSchema : undefined);

/** Names of facts, or headings of notes, with how many tables have each. */
export function suggestions(what: string) {
  const values = reached().flatMap((t) => (what === "facts" ? Object.keys(t.aspects.custom_properties ?? {}) : (t.aspects.context_documents ?? []).flatMap((d) => d.category ?? [])));
  return [...new Set(values)].map((value) => ({ value, count: values.filter((v) => v === value).length }));
}

// ---------- what the pickers of other sections read ----------

export const mockCatalogConnections = [
  { kind: "trino", name: "acme-warehouse" }, { kind: "api", name: "billing" },
  // S3 connections a site can publish from (#2593); locked-s3 is refused.
  { kind: "s3", name: "web-source" }, { kind: "s3", name: "locked-s3" },
];

const summary = ({ reference, connection_kind, connection, path, name, type, aspects }: SeedTable): DatasetSummary => ({ reference, connection_kind, connection, path, name, type, description: aspects.description, tags: aspects.tags, domain: aspects.domain });

export function searchDatasets({ q, kind, connection, tags }: { q: string; kind: string; connection: string; tags: string[] }): DatasetSummary[] {
  const text = q.trim().toLowerCase();
  return reached()
    .filter((t) => !t.removed_at && (!kind || t.connection_kind === kind) && (!connection || t.connection === connection) && tags.every((tag) => t.aspects.tags?.includes(tag)))
    .filter((t) => text === "" || text === "*" || [t.name, t.path, t.aspects.description ?? ""].some((s) => s.toLowerCase().includes(text)))
    .sort((a, b) => a.name.localeCompare(b.name))
    .map(summary);
}

export function browse(kind: string, connection: string, path: string): BrowseEntry[] {
  const at = path ? path.split(".") : [];
  const under = reached().filter((t) => t.connection_kind === kind && t.connection === connection && !t.removed_at && at.every((p, i) => t.path.split(".")[i] === p));
  const groups = new Map<string, BrowseEntry>();
  for (const t of under) {
    const parts = t.path.split(".");
    if (parts.length <= at.length) continue;
    const name = parts[at.length]!;
    if (parts.length === at.length + 1) groups.set(t.reference, { name: t.name, reference: t.reference, datasets: 0, type: t.type });
    else groups.set(name, { name, reference: `mcp:dataset:(${kind},${connection},${[...at, name].join(".")})`, datasets: (groups.get(name)?.datasets ?? 0) + 1 });
  }
  return [...groups.values()].sort((a, b) => a.name.localeCompare(b.name));
}

// ---------- definitions ----------

export const allDefinitions = () => store.definitions;
export const products = () => store.products;
export const ownChanges = () => store.own;

export function record(reference: string, change: Pick<OwnChange, "what"> & Partial<OwnChange>): OwnChange {
  const one: OwnChange = { id: newId(), reference, written_by: ME, written_at: new Date().toISOString(), ...change };
  store.own.push(one);
  return one;
}

const carries = (d: SeedDefinition, a: Aspects, table: string) => {
  if (d.kind === "tag") return (a.tags ?? []).includes(d.name);
  if (d.kind === "glossary_term") return (a.glossary_terms ?? []).includes(d.reference);
  if (d.kind === "domain") return a.domain === d.reference;
  return (store.products[d.reference] ?? []).includes(table);
};

/** Every table and column that has it, with whether this reader reaches it. */
export function usesOf(d: SeedDefinition): (Use & { path: string; description?: string; closed: boolean })[] {
  return store.tables.flatMap((t) => {
    const one = { dataset: t.reference, name: t.name, connection: t.connection, path: t.path, closed: !reached().includes(t) };
    const whole = carries(d, t.aspects, t.reference) ? [{ ...one, reference: t.reference, description: t.aspects.description }] : [];
    const parts = d.kind === "data_product" ? [] : t.columns.filter((c) => carries(d, c.aspects, "")).map((c) => ({ ...one, reference: columnOf(t.reference, c.name), column: c.name, description: c.aspects.description }));
    return [...whole, ...parts];
  });
}

/** A definition by its reference, or by a key or name it goes by. A tag may be on tables without an entry. */
export function findDefinition(reference: string): SeedDefinition | undefined {
  const ref = canonRef(reference);
  const [, kind, key] = /^mcp:([a-z_]+):(.+)$/.exec(ref) ?? [];
  const known = store.definitions.find((d) => d.reference === ref || (d.kind === kind && (d.id === key || d.slug === key)));
  if (known || kind !== "tag" || !key) return known;
  const loose: SeedDefinition = { id: `loose-${key}`, reference: ref, kind: "tag", slug: key, name: key, aspects: {} };
  return usesOf(loose).some((u) => !u.closed) ? loose : undefined;
}

/** Tags that are on tables, and that nobody has described. */
export function looseTags(): SeedDefinition[] {
  const known = new Set(store.definitions.filter((d) => d.kind === "tag").map((d) => d.name));
  const used = new Set(reached().flatMap((t) => [...(t.aspects.tags ?? []), ...t.columns.flatMap((c) => c.aspects.tags ?? [])]));
  return [...used].filter((name) => !known.has(name)).map((name) => findDefinition(`mcp:tag:${name}`)!);
}

/** Puts one on a table or column, or takes it off. false where nothing changed. */
export function setUse(d: SeedDefinition, reference: string, on: boolean): boolean {
  const { aspects, column } = placeIn(reference);
  if (!aspects || carries(d, aspects, reference) === on) return false;
  if (d.kind === "data_product") {
    const list = store.products[d.reference] ?? [];
    store.products[d.reference] = on ? [...list, reference] : list.filter((r) => r !== reference);
    return !column;
  }
  if (d.kind === "domain") return Boolean(writeAspect(reference, "domain", on ? d.reference : null));
  const [aspect, value] = d.kind === "tag" ? (["tags", d.name] as const) : (["glossary_terms", d.reference] as const);
  const list = aspects[aspect] ?? [];
  return Boolean(writeAspect(reference, aspect, on ? [...list, value] : list.filter((v) => v !== value)));
}

export function addDefinition(kind: DefinitionKind, name: string, parent?: string, description?: string): SeedDefinition {
  const id = `${kind}-${store.definitions.length + 1}`;
  const d: SeedDefinition = { id, kind, name, parent, slug: name.toLowerCase().replace(/[^a-z0-9]+/g, "-"), reference: kind === "tag" ? `mcp:tag:${name}` : `mcp:${kind}:${id}`, aspects: description ? { description } : {} };
  store.definitions.push(d);
  record(d.reference, { what: "name", value: name });
  if (description) record(d.reference, { what: "description", value: description });
  return d;
}

export function dropDefinition(d: SeedDefinition): void {
  store.definitions = store.definitions.filter((x) => x.reference !== d.reference);
}
