import { http, HttpResponse } from "msw";
import type {
  AttributeDefinition,
  AttributeGroup,
  AttributeKind,
  AttributeReason,
  AttributeWorkItem,
  ItemAttributeChange,
} from "@/api/portal/hooks/attributes";
import type { AlikeName, AttributeInput, GroupInput } from "@/api/portal/hooks/attributeAdmin";
import { cardOf, catalog, changeItem, definition, deleteGroup, groupViews, groups, holding, moveOption, refOf, valueID, valueText } from "../data/attributeStore";
import { itemNamed, projectNamed, projectsWithin } from "./projects";

// Attributes (#3156, #3157): the portal routes every kind's page and list
// reads, and the administrator's definitions, mirroring
// internal/httpserver/attributewire and internal/project/attributehttp.
//   GET /portal/attribute-groups, GET/PATCH /portal/item-attributes, POST /portal/attribute-values
//   GET /portal/attribute-matches, GET /portal/attribute-work, POST /portal/attribute-value-id
//   GET/POST /admin/attribute-groups, PUT/DELETE /admin/attribute-groups/:group, PUT /admin/attribute-groups-order
//   POST/PUT .../attributes, PUT .../attribute-order, POST .../attributes/:attribute/merge

const PORTAL = "/api/v1/portal";
const ADMIN = "/api/v1/admin";

const bad = (detail: string, status = 400) => HttpResponse.json({ detail }, { status });

type Found = Map<string, { kind: AttributeKind; id: string; reasons: AttributeReason[] }>;

function add(found: Found, kind: AttributeKind, id: string, reason: AttributeReason) {
  const at = `${kind}:${id}`;
  const now = found.get(at) ?? { kind, id, reasons: [] };
  found.set(at, { ...now, reasons: [...now.reasons, reason] });
}

/** reach is what one filter finds: what holds the value, and the work in the projects that do. */
function reach(term: string, sub: boolean): Found | string {
  const holders = holding(term);
  if (typeof holders === "string") return holders;
  const out: Found = new Map();
  for (const h of holders) {
    add(out, h.kind, h.id, h.reason);
    if (h.kind !== "project") continue;
    for (const p of projectsWithin(h.id, sub)) {
      if (p.id !== h.id) add(out, "project", p.id, { ...h.reason, project: h.id, project_name: projectNamed(h.id)?.name });
      for (const l of p.links) if (l.kind !== "secret" && l.kind !== "dataset") add(out, l.kind, l.item, { ...h.reason, project: p.id, project_name: p.name });
    }
  }
  return out;
}

/** findWork is what every filter finds, or what refuses one. */
export function findWork(terms: string[], sub = true): Found | string {
  let all: Found | undefined;
  for (const t of terms) {
    const one = reach(t, sub);
    if (typeof one === "string") return one;
    const before = all;
    all = before ? new Map([...before].filter(([k]) => one.has(k)).map(([k, v]) => [k, { ...v, reasons: [...v.reasons, ...one.get(k)!.reasons] }])) : one;
  }
  return all ?? new Map();
}

function workItem(kind: AttributeKind, id: string, reasons: AttributeReason[]): AttributeWorkItem {
  const p = kind === "project" ? projectNamed(id) : undefined;
  if (p) return { kind, id, name: p.name, path: `/portal/projects/${id}`, facts: { description: p.description, updated_at: p.updated_at }, reasons };
  const it = itemNamed(kind, id);
  return { kind, id, name: it.name, path: it.path, facts: it.facts ?? {}, reasons };
}

/** attributeHits is the search page's attributes source: each item a filter found, and why. */
export function attributeHits(found: Found) {
  const said = (r: AttributeReason) => `${[r.label, r.text].filter(Boolean).join(" ")}${r.project_name ? `, through ${r.project_name}` : ""}`;
  const hits = [...found.values()].map((f) => {
    const it = workItem(f.kind, f.id, f.reasons);
    return { text: it.name, source: "attributes", ref: f.id, score: 1, dimension: f.kind, matched: f.reasons.map(said), portal_url: it.path };
  });
  return { source: "attributes", hits };
}

/** alike is the names in use that a new one looks like, without its case, spaces and hyphens. */
function alike(label: string, names: (AlikeName & { label: string })[]): AlikeName[] {
  const plain = (s: string) => s.toLowerCase().replace(/[^a-z0-9]/g, "");
  return names.filter((n) => plain(n.label).includes(plain(label)) || plain(label).includes(plain(n.label))).map(({ label: _label, ...n }) => n);
}

const slug = (label: string) =>
  label
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-|-$/g, "");

const conflict = (names: AlikeName[]) => HttpResponse.json({ detail: "names in use look like this one", names }, { status: 409 });
const group = (key: string | readonly string[] | undefined) => groups.find((g) => g.key === String(key));

/** inOrder puts a list in the order its keys were dragged to. */
function inOrder<T extends { key: string }>(list: T[], keys: string[]) {
  list.sort((a, b) => keys.indexOf(a.key) - keys.indexOf(b.key));
}

function made(input: AttributeInput, now?: AttributeDefinition): AttributeDefinition {
  const key = now?.key ?? slug(input.label);
  const { new: _new, options, ...rest } = input;
  return {
    ...rest,
    id: now?.id ?? `atr_${key}`,
    key,
    ...(input.type === "choice" ? { options: options.map((o) => ({ id: `opt_${o.key ?? slug(o.label)}`, key: o.key ?? slug(o.label), label: o.label, aliases: o.aliases, retired: o.retired })) } : {}),
  };
}

export const attributeHandlers = [
  http.get(`${PORTAL}/attribute-groups`, ({ request }) => {
    const kind = new URL(request.url).searchParams.get("kind");
    return HttpResponse.json({ groups: groups.filter((g) => !kind || g.kinds.includes(kind as AttributeKind)) });
  }),
  http.get(`${PORTAL}/item-attributes`, ({ request }) => {
    const q = new URL(request.url).searchParams;
    return HttpResponse.json(cardOf(q.get("kind") ?? "", q.get("id") ?? ""));
  }),
  http.patch(`${PORTAL}/item-attributes`, async ({ request }) => {
    const q = new URL(request.url).searchParams;
    const [kind, id] = [q.get("kind") ?? "", q.get("id") ?? ""];
    const said = changeItem(kind, id, (await request.json()) as ItemAttributeChange);
    return said ? bad(said) : HttpResponse.json(cardOf(kind, id));
  }),
  http.post(`${PORTAL}/attribute-values`, async ({ request }) => {
    const { kind, ids } = (await request.json()) as { kind: string; ids: string[] };
    return HttpResponse.json({ items: Object.fromEntries(ids.map((id) => [id, groupViews(kind, id)])) });
  }),
  http.get(`${PORTAL}/attribute-matches`, ({ request }) => {
    const q = new URL(request.url).searchParams;
    const found = findWork(q.getAll("attr"));
    if (typeof found === "string") return bad(found);
    return HttpResponse.json({ items: Object.fromEntries([...found.values()].filter((f) => f.kind === q.get("kind")).map((f) => [f.id, f.reasons])) });
  }),
  http.get(`${PORTAL}/attribute-work`, ({ request }) => {
    const q = new URL(request.url).searchParams;
    const terms = q.getAll("attr");
    const found = findWork(terms, q.get("sub_projects") !== "false");
    if (typeof found === "string") return bad(found);
    const items: Partial<Record<AttributeKind, AttributeWorkItem[]>> = {};
    for (const f of found.values()) (items[f.kind] ??= []).push(workItem(f.kind, f.id, f.reasons));
    const filters = terms.map((t) => {
      const [ref = "", op = "", ...rest] = t.split(":");
      const want = rest.join(":");
      return { attribute: ref, label: definition(ref)?.attribute.label ?? ref, text: op === "id" ? valueText(want) : want };
    });
    return HttpResponse.json({ filters, kinds: Object.keys(items), items });
  }),
  http.post(`${PORTAL}/attribute-value-id`, async ({ request }) => {
    const { attribute, value } = (await request.json()) as { attribute: string; value: string };
    return HttpResponse.json({ id: valueID(attribute, value) });
  }),

  http.get(`${ADMIN}/attribute-groups`, () => HttpResponse.json({ groups: catalog() })),
  http.post(`${ADMIN}/attribute-groups`, async ({ request }) => {
    const { new: sure, ...input } = (await request.json()) as GroupInput;
    const names = alike(input.label, groups.map((g) => ({ label: g.label, group: g.label, uses: 0 })));
    if (names.length > 0 && !sure) return conflict(names);
    const g: AttributeGroup = { id: `agr_${slug(input.label)}`, key: slug(input.label), ...input, attributes: [] };
    groups.push(g);
    return HttpResponse.json(g, { status: 201 });
  }),
  http.put(`${ADMIN}/attribute-groups-order`, async ({ request }) => {
    inOrder(groups, ((await request.json()) as { keys: string[] }).keys);
    return HttpResponse.json({ groups: catalog() });
  }),
  http.put(`${ADMIN}/attribute-groups/:group`, async ({ params, request }) => {
    const g = group(params.group);
    if (!g) return bad("no such group", 404);
    const { new: _new, ...input } = (await request.json()) as GroupInput;
    return HttpResponse.json(Object.assign(g, input));
  }),
  http.delete(`${ADMIN}/attribute-groups/:group`, ({ params }) => {
    const g = group(params.group);
    if (!g) return bad("no such item", 404);
    const said = deleteGroup(g);
    return said ? bad(said, 409) : HttpResponse.json({ groups: catalog() });
  }),
  http.put(`${ADMIN}/attribute-groups/:group/attribute-order`, async ({ params, request }) => {
    const g = group(params.group);
    if (!g) return bad("no such group", 404);
    inOrder(g.attributes, ((await request.json()) as { keys: string[] }).keys);
    return HttpResponse.json({ groups: catalog() });
  }),
  http.post(`${ADMIN}/attribute-groups/:group/attributes`, async ({ params, request }) => {
    const g = group(params.group);
    if (!g) return bad("no such group", 404);
    const input = (await request.json()) as AttributeInput;
    const names = alike(input.label, groups.flatMap((x) => x.attributes.map((a) => ({ label: a.label, group: x.label, attribute: a.label, type: a.type, uses: catalog().find((c) => c.key === x.key)?.attributes.find((c) => c.key === a.key)?.uses ?? 0 }))));
    if (names.length > 0 && !input.new) return conflict(names);
    const a = made(input);
    g.attributes.push(a);
    return HttpResponse.json(a, { status: 201 });
  }),
  http.put(`${ADMIN}/attribute-groups/:group/attributes/:attribute`, async ({ params, request }) => {
    const g = group(params.group);
    const at = g?.attributes.findIndex((a) => a.key === params.attribute) ?? -1;
    if (!g || at < 0) return bad("no such attribute", 404);
    const a = made((await request.json()) as AttributeInput, g.attributes[at]);
    g.attributes[at] = a;
    return HttpResponse.json(a);
  }),
  http.post(`${ADMIN}/attribute-groups/:group/attributes/:attribute/merge`, async ({ params, request }) => {
    const ref = refOf(String(params.group), String(params.attribute));
    const a = definition(ref)?.attribute;
    const { from, into } = (await request.json()) as { from: string; into: string };
    const [gone, kept] = [a?.options?.find((o) => o.key === from), a?.options?.find((o) => o.key === into)];
    if (!a || !gone || !kept) return bad("no such option", 404);
    kept.aliases = [...kept.aliases, gone.label, ...gone.aliases];
    a.options = a.options?.filter((o) => o !== gone);
    moveOption(ref, from, kept);
    return HttpResponse.json(a);
  }),
];
