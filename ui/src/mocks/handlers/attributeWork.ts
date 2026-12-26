import { http, HttpResponse } from "msw";

import type { AttributeReason, AttributeValue } from "@/api/portal/hooks/attributes";
import type { FoundItem } from "@/api/portal/hooks/attributeWork";
import { compareOrdinal } from "@/lib/sortByName";
import { definition, heldValues, valueText } from "../data/attributeStore";
import { epics, epicView, itemView, live } from "../data/workStore";
import { mockList } from "../serverList";
import { findWork, workItem, type Found } from "./attributes";
import { projectNamed } from "./projects";

// Everything with one attribute value, and the values in use (#3330), as
// internal/httpserver/attributewire answers them.

const PORTAL = "/api/v1/portal";
const bad = (detail: string) => HttpResponse.json({ detail }, { status: 400 });

/** What was found, with the epics and work items of the projects in it. */
function rowsOf(found: Found): FoundItem[] {
  const things: FoundItem[] = [...found.values()].map((f) => workItem(f.kind, f.id, f.reasons));
  const work = [...found.values()].filter((f) => f.kind === "project").flatMap((f): FoundItem[] => {
    const name = projectNamed(f.id)?.name;
    const reasons: AttributeReason[] = [{ ...f.reasons[0]!, project: f.id, project_name: name }];
    const path = (ref: string) => `/portal/projects/${f.id}/work/${ref}`;
    return [
      ...epics.filter((e) => e.project === f.id && e.status !== "archived").map((e) => epicView(e)).map((e) => ({ kind: "epic" as const, id: e.id, name: e.title, path: path(e.reference), facts: { owner: e.owner, updated_at: e.updated_at }, reasons })),
      ...live(f.id).map((x) => itemView(x)).map((x) => ({ kind: "work_item" as const, id: x.id, name: x.title, path: path(x.reference), facts: { owner: x.assignee, updated_at: x.updated_at }, reasons })),
    ];
  });
  return [...things, ...work];
}

const at = (i: FoundItem) => String(i.facts.updated_at ?? "");
const owner = (i: FoundItem) => String(i.facts.owner ?? i.facts.updated_by ?? "~");

const wordOf = (v: AttributeValue) => (typeof v.value === "string" ? v.value : (v.text ?? ""));

export const attributeWorkHandlers = [
  http.get(`${PORTAL}/attribute-work/list`, async ({ request }) => {
    const url = new URL(request.url);
    const terms = url.searchParams.getAll("attr");
    const [found, own] = [findWork(terms, true), findWork(terms, false)];
    if (typeof found === "string") return bad(found);
    if (typeof own === "string") return bad(own);
    const [every, direct] = [rowsOf(found), rowsOf(own)];
    const each = Number(url.searchParams.get("each") ?? 0);
    if (each) url.searchParams.set("per_page", "1000");
    const values = terms.map((t) => {
      const [ref = "", op = "", ...rest] = t.split(":");
      const want = rest.join(":");
      return { attribute: ref, label: definition(ref)?.attribute.label ?? ref, text: op === "id" ? valueText(want) : want };
    });
    const list = mockList(new Request(url), url.searchParams.get("sub_projects") === "false" ? direct : every, {
      text: (i) => [i.name, ...(i.reasons ?? []).map((r) => r.project_name)],
      filters: { kind: (i) => [i.kind] },
      sorts: { name: (a, b) => compareOrdinal(a.name.toLowerCase(), b.name.toLowerCase()), owner: (a, b) => compareOrdinal(owner(a), owner(b)), changed: (a, b) => compareOrdinal(at(a), at(b)) },
      order: (a, b) => compareOrdinal(at(b), at(a)),
    }, { values, kinds: [...new Set(every.map((i) => i.kind))], below: every.length - direct.length });
    if (!each) return list;
    const page = (await list.json()) as { items: FoundItem[] };
    const seen = new Map<string, number>();
    const first = page.items.filter((i) => {
      seen.set(i.kind, (seen.get(i.kind) ?? 0) + 1);
      return seen.get(i.kind)! <= each;
    });
    return HttpResponse.json({ ...page, items: first });
  }),
  http.get(`${PORTAL}/attribute-values-in-use`, ({ request }) => {
    const q = new URL(request.url).searchParams;
    const ref = q.get("attribute") ?? "";
    const found = definition(ref);
    if (!found) return bad(`"${ref}" is not an attribute`);
    const by = new Map<string, { id: string; value: string; text: string; project?: string; count: number; by_id?: boolean }>();
    for (const { at: holder, value } of heldValues(ref)) {
      const text = value.text ?? "";
      if (!text.toLowerCase().includes((q.get("q") ?? "").toLowerCase())) continue;
      const now = by.get(text) ?? { id: value.id ?? "", value: wordOf(value), text, count: 0, ...(["email", "phone", "link", "person"].includes(found.attribute.type) && { by_id: true }) };
      const [kind = "", id = ""] = holder.split(":");
      by.set(text, { ...now, count: now.count + 1, project: now.project ?? (kind === "project" ? projectNamed(id)?.name : undefined) });
    }
    const items = [...by.values()].sort((a, b) => b.count - a.count);
    return HttpResponse.json({ items, total: items.length });
  }),
];
