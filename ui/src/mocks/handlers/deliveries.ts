import { http, HttpResponse } from "msw";

import type { Delivery } from "@/api/admin/hooks/deliveries";
import { MOCK_DELIVERY_REASONS, mockBatch, mockDeliveries, mockDeliveryFacts, mockDeliveryKind, mockSendAgain } from "../data/deliveries";
import { mockList, mockPlace, type MockList } from "../serverList";
import { noDatabase, problem } from "./answers";

// The Dashboard's Delivery history (#3440, internal/admin/deliveryapi).
// localStorage["mock-persona"] = "no-database" has no mail server.

type Row = ReturnType<typeof mockDeliveries>[number];

const ADMIN = "/api/v1/admin";
const STATUS: Record<string, string> = { failed: "Failed", pending: "Waiting", sending: "Sending", sent: "Sent" };
const text = (of: (d: Row) => string | undefined) => (a: Row, b: Row) => (of(a) ?? "").localeCompare(of(b) ?? "");

const LIST: MockList<Row> = {
  text: (d) => [d.subject, d.to, d.channel, d.error],
  times: { at: (d) => d.created_at },
  filters: {
    st: (d) => [d.status], to: (d) => [d.to ?? `channel:${d.channel}`], kind: (d) => [d.kind], why: (d) => (d.status === "failed" && d.reason ? [d.reason] : []), ch: (d) => (d.channel ? [d.channel] : []), batch: (d) => (d.batch ? [d.batch] : []),
  },
  sorts: {
    at: text((d) => d.created_at), st: text((d) => d.status), to: text((d) => d.to ?? d.channel), kind: text((d) => d.kind_name), why: text((d) => d.reason_name), ch: text((d) => d.channel), tries: (a, b) => a.tries - b.tries, sent: text((d) => d.sent_at),
  },
  labels: { st: (v) => STATUS[v] ?? v, kind: mockDeliveryKind, why: (v) => MOCK_DELIVERY_REASONS[v]?.name ?? v, to: (v) => (v.startsWith("channel:") ? v.slice("channel:".length) : "") },
};

const NOT_FAILED = "It did not fail.";
const GONE = "It is not in the history any more.";

export const deliveryHandlers = [
  http.get(`${ADMIN}/notifications/list`, ({ request }) => mockList(request, mockDeliveries(), LIST, mockDeliveryFacts(noDatabase() ? "none" : "ready"))),
  http.get(`${ADMIN}/notifications/:id/page`, ({ params, request }) => {
    const one = mockDeliveries().find((d) => d.id === params.id);
    if (!one) return problem(404, "There is no message with this address. Messages are removed after some time.");
    return HttpResponse.json({ ...one, place: mockPlace(request, mockDeliveries(), LIST, one.id) });
  }),
  http.post(`${ADMIN}/notifications/resend`, async ({ request }) => {
    const { ids = [], reason } = (await request.json()) as { ids?: string[]; reason?: string };
    if (Boolean(reason) === ids.length > 0) return problem(400, "Name the messages to send again, or one reason.");
    const all = mockDeliveries();
    const chosen: Delivery[] = reason ? all.filter((d) => d.status === "failed" && d.reason === reason) : all.filter((d) => ids.includes(d.id));
    const ready = chosen.filter((d) => d.can_resend);
    const skipped = [
      ...chosen.filter((d) => !d.can_resend).map((d) => ({ id: d.id, reason: d.why_not ?? NOT_FAILED })),
      ...ids.filter((id) => !chosen.some((d) => d.id === id)).map((id) => ({ id, reason: GONE })),
    ];
    return HttpResponse.json({ action: "resend", requested: chosen.length, applied: ready.map((d) => d.id), skipped, batch: ready.length > 0 ? mockSendAgain(ready) : "" });
  }),
  http.get(`${ADMIN}/notification-batches/:batch`, ({ params }) => {
    const state = mockBatch(String(params.batch));
    return state ? HttpResponse.json(state) : problem(404, "There are no messages that were sent again together with this address.");
  }),
];
