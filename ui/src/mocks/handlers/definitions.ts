import { http, HttpResponse } from "msw";

import type { DefinitionKind } from "@/api/portal/catalog";
import type { PartVersion } from "@/api/portal/hooks/catalogTables";
import type { DefinitionEdit, DefinitionRow, Like, OneDefinition, UseRow } from "@/api/portal/hooks/definitions";
import { addDefinition, allDefinitions, catalogNow, dropDefinition, findDefinition, looseTags, ownChanges, readCatalogTable, record, seesTable, setUse, usesOf, writes, type OwnChange } from "../data/catalog";
import type { SeedDefinition } from "../data/catalogSeed";
import { ago } from "../data/insights";
import { mockList, type MockList } from "../serverList";
import { mockUndo } from "./shared";

// Terms, groups, tags, domains and data products (#3344 to #3348, internal/httpserver/catalogapi).
const BASE = "/api/v1/portal/catalog";

const refused = (status: number, detail: string, more: object = {}) => HttpResponse.json({ type: "about:blank", title: detail, status, detail, ...more }, { status });
const gone = () => refused(404, "definition not found");
const readOnly = () => (writes() ? undefined : refused(403, "Your persona may not write to the catalog."));
const asked = (request: Request) => new URL(request.url).searchParams;
const refIn = (request: Request) => asked(request).get("ref") ?? "";

/** Refuses a save that is based on another version than the one there is. */
export function changedMeanwhile(sent: string | undefined, now: PartVersion | undefined) {
  if (sent === undefined || sent === (now?.version ?? "0")) return undefined;
  return refused(409, "Somebody else saved this first.", { type: "urn:mcp-data-platform:problem:changed-since", changed_by: now?.changed_by, changed_at: now?.changed_at });
}

const historyFor = (reference: string) => ownChanges().filter((c) => c.reference === reference).sort((a, b) => b.written_at.localeCompare(a.written_at));

function versionsOf(reference: string): OneDefinition["versions"] {
  const out: OneDefinition["versions"] = {};
  const changes = historyFor(reference);
  for (const part of ["name", "description", "parent"] as const) {
    const own = changes.filter((c) => c.what === part);
    if (own[0]) out[part] = { version: String(own.length), changed_by: own[0].written_by, changed_at: own[0].written_at };
  }
  return out;
}

function groupsAbove(d: SeedDefinition): SeedDefinition[] {
  const up = d.parent ? findDefinition(d.parent) : undefined;
  return up ? [...groupsAbove(up), up] : [];
}

const below = (reference: string) => allDefinitions().filter((d) => d.parent === reference);
const mine = (d: SeedDefinition) => usesOf(d).filter((u) => !u.closed);

function rowOf(d: SeedDefinition): DefinitionRow {
  const above = groupsAbove(d);
  const uses = mine(d);
  const last = historyFor(d.reference)[0];
  return {
    reference: d.reference, kind: d.kind, slug: d.slug, name: d.name, description: d.aspects.description, parent: d.parent, parent_name: above[above.length - 1]?.name, path: above.map((g) => g.name), children: below(d.reference).length,
    tables: uses.filter((u) => !u.column).length, columns: uses.filter((u) => u.column).length, hidden: usesOf(d).length - uses.length, declared: !d.id.startsWith("loose-"), changed_by: last?.written_by ?? "", changed_at: last?.written_at ?? "",
  };
}

/** How many letters apart two names are, up to where it matters. */
function apart(a: string, b: string): number {
  let row = Array.from({ length: b.length + 1 }, (_, i) => i);
  for (let i = 1; i <= a.length; i++) row = b.split("").reduce((next, letter, j) => [...next, Math.min(next[j]! + 1, row[j + 1]! + 1, row[j]! + (letter === a[i - 1] ? 0 : 1))], [i]);
  return row[b.length]!;
}

const known = (kind: DefinitionKind) => [...allDefinitions(), ...looseTags()].filter((d) => d.kind === kind);
const like = (d: SeedDefinition): Like => ({ reference: d.reference, name: d.name, parent_name: rowOf(d).parent_name, uses: mine(d).length, parent: d.parent });
const alike = (kind: DefinitionKind, name: string, except = "") => known(kind).filter((d) => d.reference !== except && d.name.toLowerCase() === name.trim().toLowerCase());
const near = (kind: DefinitionKind, name: string, except = "") => (name.length < 5 ? [] : known(kind).filter((d) => d.reference !== except && d.name !== name && apart(d.name, name) <= 1));

/** The names that two things of one kind have when what is in a group moves up. */
function twiceWithout(d: SeedDefinition): string[] {
  const inside = below(d.reference);
  const all = [...inside, ...allDefinitions().filter((x) => x.kind.startsWith("glossary") && x.reference !== d.reference && (x.parent ?? "") === (d.parent ?? ""))];
  const alikeIn = (x: SeedDefinition) => all.filter((o) => o.kind === x.kind && o.name.toLowerCase() === x.name.toLowerCase()).length > 1;
  return [...new Set(inside.filter(alikeIn).map((x) => x.name))];
}

function view(d: SeedDefinition): OneDefinition {
  const uses = mine(d);
  return {
    ...d, created_at: ago(150), updated_at: ago(1), children: below(d.reference).map(rowOf), uses: uses.slice(0, 50), uses_withheld: usesOf(d).length - uses.length, more_uses: uses.length > 50, writable: writes(),
    declared: rowOf(d).declared, versions: versionsOf(d.reference), same_name: alike(d.kind, d.name, d.reference).map(like), near: near(d.kind, d.name, d.reference).map(like),
    ...(d.kind === "glossary_node" && { twice_after_delete: twiceWithout(d) }), ...(d.kind === "tag" && uses.length < usesOf(d).length && { renamed_unseen: usesOf(d).length - uses.length }),
  };
}

const by = (key: (r: DefinitionRow) => string | number) => (a: DefinitionRow, b: DefinitionRow) => String(key(a)).localeCompare(String(key(b)), undefined, { numeric: true });
const labelOf = (v: string) => (v ? [...groupsAbove(findDefinition(v)!), findDefinition(v)!].map((g) => g.name).join(" › ") : "");

const LIST: MockList<DefinitionRow> = {
  text: (r) => [r.name, r.slug, r.description],
  times: { changed: (r) => r.changed_at },
  filters: {
    kind: (r) => [r.kind], parent: (r) => [r.parent ?? ""], group: (r) => groupsAbove(findDefinition(r.reference)!).map((g) => g.reference), meaning: (r) => [r.description ? "written" : "nothing"],
    used: (r) => [r.tables + r.columns + r.hidden ? "yes" : "no"], changed_by: (r) => [r.changed_by],
  },
  sorts: { name: by((r) => r.name), used: by((r) => r.tables + r.columns), changed: by((r) => r.changed_at), children: by((r) => r.children) },
  order: by((r) => r.name),
  labels: { group: labelOf, parent: labelOf },
};

const USES: MockList<UseRow> = {
  text: (u) => [u.name, u.path, u.column, u.connection],
  filters: { connection: (u) => [u.connection], kind: (u) => [u.column ? "column" : "dataset"] },
  sorts: { name: (a, b) => a.name.localeCompare(b.name), where: (a, b) => a.path.localeCompare(b.path) },
};

const TAKEN = "This name is taken. Choose another one, or open the one that has it.";
const taken = (kind: DefinitionKind, name: string, parent = "", except = "") => alike(kind, name, except).some((d) => kind !== "glossary_term" || (d.parent ?? "") === parent);

/** A tag that is only on tables gets an entry with the first change. */
function declared(d: SeedDefinition): SeedDefinition {
  return d.id.startsWith("loose-") ? addDefinition("tag", d.name) : d;
}

function rename(d: SeedDefinition, name: string) {
  record(d.reference, { what: "name", previous: d.name, value: name });
  if (d.kind === "tag") {
    const places = usesOf(d).map((u) => u.reference);
    const was = d.reference;
    places.forEach((r) => setUse(d, r, false));
    d.name = name;
    d.reference = `mcp:tag:${name}`;
    places.forEach((r) => setUse(d, r, true));
    ownChanges().filter((c) => c.reference === was).forEach((c) => { c.reference = d.reference; });
  }
  d.name = name;
}

function edit(d: SeedDefinition, { name, description, parent }: Pick<DefinitionEdit, "name" | "description" | "parent">) {
  if (description !== undefined) {
    record(d.reference, { what: "description", previous: d.aspects.description, value: description || undefined });
    d.aspects.description = description || undefined;
  }
  if (parent !== undefined) {
    record(d.reference, { what: "parent", previous: d.parent, value: parent || undefined });
    d.parent = parent || undefined;
  }
  if (name !== undefined) rename(d, name);
}

/** What a merge that is taken back needs. */
const merges = new Map<string, { tag: SeedDefinition; places: string[]; added: string[] }>();

/** Takes back one entry of a definition's own history. */
export function takeBackOwn(reference: string, id: string, everything?: boolean) {
  const d = findDefinition(reference);
  const change = ownChanges().find((c) => c.id === id);
  if (!d || !change) return refused(404, "change not found");
  if (change.what === "merged" && everything) {
    const { tag, places, added } = merges.get(id)!;
    added.forEach((r) => setUse(d, r, false));
    allDefinitions().push(tag);
    places.forEach((r) => setUse(tag, r, true));
    record(d.reference, { what: "merged", merged: { name: tag.name, back: true, changed: added.length, same: 0 }, reverts: id });
  } else edit(d, { [change.what]: change.previous ?? "" });
  return HttpResponse.json({ versions: versionsOf(d.reference) });
}

function put(d: SeedDefinition, references: string[], on: boolean, moved: { reference: string; from: string }[]) {
  const out = { changed: [] as string[], same: [] as string[] };
  for (const reference of references) {
    const from = d.kind === "domain" && on ? readCatalogTable(reference)?.aspects.domain : undefined;
    const did = setUse(d, reference, on);
    (did ? out.changed : out.same).push(reference);
    if (did && from) moved.push({ reference, from });
  }
  return out;
}

const placeOf = (reference: string, from?: string) => {
  const [, inside, column] = /^mcp:column:\((.*),([^,]+)\)$/.exec(reference) ?? [];
  const table = readCatalogTable(inside ? `mcp:dataset:(${inside})` : reference);
  return { reference, name: table?.name ?? "", column, from };
};

function sayChange(c: OwnChange) {
  const seen = (list: string[] = []) => list.filter((r) => placeOf(r).name).map((r) => placeOf(r));
  const { id, what, added, removed, ...rest } = c;
  return { ...rest, what, ...(what === "uses" ? { added: seen(added), removed: seen(removed) } : { id }) };
}

export const definitionHandlers = [
  http.get(`${BASE}/definitions/list`, ({ request }) => {
    const kinds = asked(request).getAll("kind") as DefinitionKind[];
    return mockList(request, kinds.flatMap(known).map(rowOf), LIST, { writable: writes() });
  }),
  http.get(`${BASE}/definitions/name-available`, ({ request }) => {
    const q = asked(request);
    const [kind, name, parent, except] = [q.get("kind") as DefinitionKind, q.get("name") ?? "", q.get("parent") ?? "", q.get("except") ?? ""];
    const no = taken(kind, name, parent, except);
    return HttpResponse.json({ available: !no, reason: no ? TAKEN : undefined, same_name: alike(kind, name, except).map(like), near: near(kind, name, except).map(like) });
  }),
  // What the pickers of other sections read.
  http.get(`${BASE}/definitions`, ({ request }) => {
    const q = asked(request);
    const text = (q.get("q") ?? "").trim().toLowerCase();
    const kinds = q.getAll("kind");
    const results = allDefinitions().filter((d) => (kinds.length === 0 || kinds.includes(d.kind)) && [d.name, d.slug, d.aspects.description ?? ""].some((s) => s.toLowerCase().includes(text)));
    return HttpResponse.json({ results: results.map(rowOf) });
  }),
  http.post(`${BASE}/definitions`, async ({ request }) => {
    const { kind, name, parent, description } = (await request.json()) as { kind: DefinitionKind; name: string; parent?: string; description?: string };
    const no = readOnly() ?? (taken(kind, name, parent) ? refused(409, TAKEN) : undefined);
    return no ?? HttpResponse.json(view(addDefinition(kind, name, parent, description)), { status: 201 });
  }),
  http.get(`${BASE}/definition/uses/list`, ({ request }) => {
    const d = findDefinition(refIn(request));
    if (!d) return gone();
    const all = usesOf(d);
    return mockList(request, mine(d) as UseRow[], USES, { hidden: all.length - mine(d).length });
  }),
  http.post(`${BASE}/definition/uses`, async ({ request }) => {
    const { reference, add = [], remove = [] } = (await request.json()) as { reference: string; add?: string[]; remove?: string[] };
    const d = findDefinition(reference);
    if (!d || !writes()) return readOnly() ?? gone();
    const open = (r: string) => seesTable(r) || placeOf(r).name !== "";
    const moved: { reference: string; from: string }[] = [];
    const added = put(d, add.filter(open), true, moved);
    const removed = put(d, remove.filter(open), false, []);
    record(d.reference, { what: "uses", added: added.changed, removed: removed.changed });
    const skipped = [...add, ...remove].filter((r) => !open(r)).map((r) => ({ reference: r, reason: "It is not in the catalog, or not for you." }));
    return HttpResponse.json({ added: { ...added, moved }, removed, skipped });
  }),
  http.get(`${BASE}/definition/history`, ({ request }) => {
    const d = findDefinition(refIn(request));
    if (!d) return gone();
    const changes = historyFor(d.reference);
    const groups = changes.filter((c) => c.what === "parent").flatMap((c) => [c.previous, c.value]).filter((r) => r !== undefined);
    return HttpResponse.json({ changes: changes.map(sayChange), names: Object.fromEntries(groups.map((r) => [r, findDefinition(r)?.name ?? r])) });
  }),
  http.post(`${BASE}/definition/merge`, async ({ request }) => {
    const { from, into } = (await request.json()) as { from: string; into: string };
    const [tag, stays] = [findDefinition(from), findDefinition(into)];
    if (!tag || !stays) return gone();
    const places = usesOf(tag).map((u) => u.reference);
    const added = places.filter((r) => setUse(stays, r, true));
    places.forEach((r) => setUse(tag, r, false));
    dropDefinition(tag);
    const { id } = record(stays.reference, { what: "merged", merged: { name: tag.name, back: false, changed: added.length, same: places.length - added.length } });
    merges.set(id, { tag, places, added });
    return HttpResponse.json({ definition: view(stays), change_id: id, changed: added.length, same: places.length - added.length });
  }),
  http.get(`${BASE}/definition`, ({ request }) => {
    const d = findDefinition(refIn(request));
    return d ? HttpResponse.json(view(d)) : gone();
  }),
  http.put(`${BASE}/definition`, async ({ request }) => {
    const { reference, versions = {}, ...parts } = (await request.json()) as DefinitionEdit;
    const found = findDefinition(reference);
    if (!found || !writes()) return readOnly() ?? gone();
    const d = declared(found);
    const now = versionsOf(d.reference);
    const no = (["name", "description", "parent"] as const).map((p) => changedMeanwhile(versions[p], now[p])).find(Boolean);
    if (no) return no;
    if (parts.name && taken(d.kind, parts.name, parts.parent ?? d.parent, d.reference)) return refused(409, TAKEN);
    edit(d, parts);
    return HttpResponse.json(view(d));
  }),
  http.delete(`${BASE}/definition`, ({ request }) => {
    const d = findDefinition(refIn(request));
    if (!d || !writes()) return readOnly() ?? gone();
    const undo = mockUndo(catalogNow());
    usesOf(d).forEach((u) => setUse(d, u.reference, false));
    below(d.reference).forEach((x) => { x.parent = d.parent; });
    dropDefinition(d);
    return HttpResponse.json({ undo });
  }),
];
