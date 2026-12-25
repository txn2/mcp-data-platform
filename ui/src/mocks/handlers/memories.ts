import { http, HttpResponse } from "msw";

import type { MemoryDetail } from "@/api/portal/hooks/memories";
import { changeMemory, deleteMemory, mockMemoryRecords } from "../data/memories";
import { mockList, type MockList } from "../serverList";
import { mockUndo } from "./shared";

// Memory (#3341, internal/portal/memories): the caller's own.

const PATH = "/api/v1/portal/memory/records";

const refused = (status: number, detail: string) => HttpResponse.json({ type: "about:blank", title: detail, status, detail }, { status });
const gone = () => refused(404, "This memory was deleted, or it belongs to someone else.");
const find = (id: unknown) => mockMemoryRecords().find((m) => m.id === id);
const by = (key: (m: MemoryDetail) => string) => (a: MemoryDetail, b: MemoryDetail) => key(a).localeCompare(key(b));
const STANDS = ["out_of_date", "in_use", "replaced", "forgotten"];

const LIST: MockList<MemoryDetail> = {
  text: (m) => [m.text, ...m.tables.map((t) => t.name)],
  times: { since: (m) => m.since },
  filters: { status: (m) => [m.status], kind: (m) => [m.kind], table: (m) => m.tables.map((t) => t.reference) },
  sorts: { name: by((m) => m.name), status: (a, b) => STANDS.indexOf(a.status) - STANDS.indexOf(b.status), kind: by((m) => m.kind), since: by((m) => m.since), table: by((m) => m.tables[0]?.name ?? "") },
  order: (a, b) => b.since.localeCompare(a.since),
  labels: { table: (v) => mockMemoryRecords().flatMap((m) => m.tables).find((t) => t.reference === v)?.name ?? v },
};

/** Changes one, and answers it with a way back. */
function changed(id: string, change: Partial<MemoryDetail>) {
  const undo = mockUndo(changeMemory(id, change));
  return HttpResponse.json({ ...find(id), undo });
}

const STEPS: Record<string, Partial<MemoryDetail>> = { "still-right": { status: "in_use", why: undefined }, forget: { status: "forgotten" }, remember: { status: "in_use" } };

export const memoryRecordHandlers = [
  http.get(`${PATH}/list`, ({ request }) => mockList(request, mockMemoryRecords(), LIST)),
  http.post(`${PATH}/bulk`, async ({ request }) => {
    const { ids } = (await request.json()) as { ids: string[] };
    const can = ids.filter((id) => find(id)?.may.forget);
    const restores = can.map((id) => changeMemory(id, { status: "forgotten" }));
    const skipped = ids.filter((id) => !can.includes(id)).map((id) => ({ id, reason: "It is not in use" }));
    return HttpResponse.json({ action: "forget", requested: ids.length, applied: can, skipped, undo: mockUndo(() => restores.forEach((r) => r())) });
  }),
  ...Object.entries(STEPS).map(([step, change]) => http.post(`${PATH}/:id/${step}`, ({ params }) => (find(params.id) ? changed(String(params.id), change) : gone()))),
  http.get(`${PATH}/:id`, ({ params }) => {
    const one = find(params.id);
    return one ? HttpResponse.json(one) : gone();
  }),
  http.put(`${PATH}/:id`, async ({ params, request }) => {
    const { text, kind } = (await request.json()) as Pick<MemoryDetail, "text" | "kind">;
    return find(params.id) ? changed(String(params.id), { text, kind, status: "in_use" }) : gone();
  }),
  http.delete(`${PATH}/:id`, ({ params }) => {
    if (!find(params.id)) return gone();
    deleteMemory(String(params.id));
    return new HttpResponse(null, { status: 204 });
  }),
];
