import { http, HttpResponse } from "msw";

import { mockPortalOps, portalShapes, type MockPortalOp } from "../data/portalOperations";
import { mockList, type MockList } from "../serverList";
import { problem } from "./answers";

// The operations of the portal itself (#3460).

const BASE = "/api/v1/portal/api-reference";
const WHO = ["everyone", "link", "administrators"];
const groupOf = (o: MockPortalOp) => `${o.for}|${o.topic}`;
const order = (a: MockPortalOp, b: MockPortalOp) => WHO.indexOf(a.for) - WHO.indexOf(b.for) || a.topic.localeCompare(b.topic) || a.path.localeCompare(b.path);

const list: MockList<MockPortalOp> = {
  rows: "operations",
  id: (o) => o.name,
  text: (o) => [o.method, o.path, o.summary, o.topic],
  filters: { do: (o) => [o.reads ? "read" : "change"], for: (o) => [o.for], group: (o) => [groupOf(o)] },
  order,
};

/** A whole address finds the operation that answers it. */
function byAddress(q: string) {
  const path = q.replace(/^https?:\/\/[^/]+/, "").replace(/^\/api\/v1/, "");
  return path.startsWith("/") ? mockPortalOps.filter((o) => new RegExp(`^${o.path.replace(/\{[^}]+\}/g, "[^/]+")}$`).test(path)) : [];
}

export const apiReferenceHandlers = [
  http.get(`${BASE}/list`, async ({ request }) => {
    const url = new URL(request.url);
    const exact = byAddress(url.searchParams.get("q") ?? "");
    if (exact.length) url.searchParams.delete("q");
    const bare = ({ description: _d, parameters: _p, body: _b, responses: _r, ...o }: MockPortalOp) => o;
    const found = exact.length ? exact : mockPortalOps;
    const answer = (await mockList(new Request(url), found.map(bare), list).json()) as { operations: MockPortalOp[] };
    const all = new URLSearchParams(url.search);
    all.set("per_page", "5000");
    all.delete("page");
    const { operations } = (await mockList(new Request(`${url.origin}${url.pathname}?${all}`), found.map(bare), list).json()) as { operations: MockPortalOp[] };
    const groups = [...new Set(operations.map(groupOf))].map((value) => {
      const its = operations.filter((o) => groupOf(o) === value);
      return { value, for: its[0]!.for, topic: its[0]!.topic, count: its.length };
    });
    const reads = mockPortalOps.filter((o) => o.reads).length;
    return HttpResponse.json({ ...answer, all: mockPortalOps.length, reads, changes: mockPortalOps.length - reads, groups });
  }),
  http.get(`${BASE}/operations/:name`, ({ params }) => {
    const o = mockPortalOps.find((x) => x.name === decodeURIComponent(String(params.name)));
    return o ? HttpResponse.json({ ...o, shapes: portalShapes }) : problem(404, "This operation is not in this version of the portal.");
  }),
];
