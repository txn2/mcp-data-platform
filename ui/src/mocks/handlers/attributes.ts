import { http, HttpResponse } from "msw";
import type {
  AttributeKind,
  AttributeReason,
  AttributeWorkItem,
  ItemAttributeChange,
} from "@/api/portal/hooks/attributes";
import { cardOf, changeItem, definition, groupViews, groups, holding, switchesOf, turnGroup, valueID, valueText, versionOf } from "../data/attributeStore";
import { itemNamed, projectNamed, leadOf, projectsWithin } from "./projects";

// Attributes (#3156, #3157): the portal routes every kind's page and list
// reads, mirroring internal/httpserver/attributewire. The definitions are in
// settingsLists.ts, everything with one value in attributeWork.ts.
//   GET /portal/attribute-groups, GET/PATCH /portal/item-attributes, POST /portal/attribute-values
//   GET /portal/attribute-matches, GET /portal/attribute-work, POST /portal/attribute-value-id

const PORTAL = "/api/v1/portal";

const bad = (detail: string, status = 400) => HttpResponse.json({ detail }, { status });

export type Found = Map<string, { kind: AttributeKind; id: string; reasons: AttributeReason[] }>;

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

export function workItem(kind: AttributeKind, id: string, reasons: AttributeReason[]): AttributeWorkItem {
  const p = kind === "project" ? projectNamed(id) : undefined;
  if (p) return { kind, id, name: p.name, path: `/portal/projects/${id}`, facts: { description: p.description, owner: leadOf(id), updated_at: p.updated_at }, reasons };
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

export const attributeHandlers = [
  http.get(`${PORTAL}/projects/:id/attribute-groups`, ({ params }) => HttpResponse.json({ groups: switchesOf(String(params.id)) })),
  http.put(`${PORTAL}/projects/:id/attribute-groups/:group`, async ({ params, request }) => {
    const { kind, on } = (await request.json()) as { kind: "epic" | "work_item"; on: boolean };
    const said = turnGroup(String(params.id), String(params.group), kind, on);
    return said ? bad(said) : HttpResponse.json({ groups: switchesOf(String(params.id)) });
  }),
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
    const base = request.headers.get("If-Match")?.replace(/"/g, "");
    if (base && base !== versionOf(kind, id)) return HttpResponse.json({ type: "urn:mcp-data-platform:problem:changed-since", detail: "Someone else changed this since you opened it.", changed_by: "lisa.chang@example.com", changed_at: "2026-12-24T09:00:00Z" }, { status: 409 });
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
  http.get(`${PORTAL}/attribute-labels-in-use`, () => HttpResponse.json({ labels: ["Work", "Mobile", "Office"] })),
  http.post(`${PORTAL}/attribute-value-id`, async ({ request }) => {
    const { attribute, value } = (await request.json()) as { attribute: string; value: string };
    return HttpResponse.json({ id: valueID(attribute, value) });
  }),
];
