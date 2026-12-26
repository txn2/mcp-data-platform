import { http, HttpResponse } from "msw";

import type { KnowledgeChangeDetail } from "@/api/portal/hooks/knowledgeChanges";
import { mockChangeParts, mockKnowledgeChanges, undoKnowledgeChange } from "../data/knowledgeChanges";
import { mockList, type MockList } from "../serverList";

// Knowledge changesets (#3340, internal/portal/changesets). Only somebody who
// may write knowledge is answered.

const PATH = "/api/v1/portal/knowledge/changes";

const refused = (status: number, detail: string) => HttpResponse.json({ type: "about:blank", title: detail, status, detail }, { status });
const reviews = () => globalThis.localStorage?.getItem("mock-persona") !== "analyst";
const gone = () => refused(404, "This change is not here.");
const by = (key: (c: KnowledgeChangeDetail) => string) => (a: KnowledgeChangeDetail, b: KnowledgeChangeDetail) => key(a).localeCompare(key(b));
const onOf = (c: KnowledgeChangeDetail) => c.targets.map((t) => t.reference ?? `${t.kind}:${t.name}`);

const LIST: MockList<KnowledgeChangeDetail> = {
  text: (c) => [c.name, c.how, ...c.insights.map((i) => i.name)],
  times: { at: (c) => c.at },
  filters: { on: onOf, kind: (c) => [c.kind], changed_by: (c) => [c.changed_by], approved_by: (c) => [c.approved_by], status: (c) => [c.status] },
  sorts: { name: by((c) => c.name), how: by((c) => c.how), kind: by((c) => c.kind), at: by((c) => c.at), changed_by: by((c) => c.changed_by), approved_by: by((c) => c.approved_by), status: by((c) => c.status) },
  order: (a, b) => b.at.localeCompare(a.at),
  labels: { on: (v) => mockKnowledgeChanges().flatMap((c) => c.targets).find((t) => t.reference === v)?.name ?? v },
};

export const knowledgeChangeHandlers = [
  http.get(`${PATH}/list`, ({ request }) => (reviews() ? mockList(request, mockKnowledgeChanges(), LIST) : refused(403, "your persona does not write knowledge"))),
  http.get(`${PATH}/:id/parts`, ({ params, request }) => {
    const asked = new URL(request.url).searchParams;
    const [from, count] = [Number(asked.get("offset") ?? 0), Number(asked.get("limit") ?? 10)];
    const parts = mockChangeParts(String(params.id));
    return HttpResponse.json({ parts: parts.slice(from, from + count), total: parts.length });
  }),
  http.post(`${PATH}/:id/undo`, async ({ params, request }) => {
    const { reason } = (await request.json()) as { reason: string };
    const one = mockKnowledgeChanges().find((c) => c.id === params.id);
    if (!one || !reviews()) return gone();
    if (one.cannot) return refused(409, "The item was changed again later, so it stays as it is now.");
    return HttpResponse.json(undoKnowledgeChange(one.id, reason));
  }),
  http.get(`${PATH}/:id`, ({ params }) => {
    const one = mockKnowledgeChanges().find((c) => c.id === params.id);
    return one && reviews() ? HttpResponse.json(one) : gone();
  }),
];
