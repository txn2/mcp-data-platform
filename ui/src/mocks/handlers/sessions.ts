import { http, HttpResponse } from "msw";

import type { SessionRow, SessionStep } from "@/api/portal/hooks/sessions";
import { MOCK_CALLER_EMAIL, mockAuditEvents } from "../data/audit";
import { KEPT_DAYS, mockSessionPage, mockSessions, mockSteps } from "../data/sessions";
import { mockList, type MockList } from "../serverList";

// Sessions (#3311, #3312). A person's own routes find only their own: another
// person's session is not there, which is also all that they are told.

const PLACES = [
  { base: "/api/v1/admin", all: true },
  { base: "/api/v1/portal", all: false },
];

const missing = (detail: string) => HttpResponse.json({ title: "Not Found", status: 404, detail }, { status: 404 });
const byNumber = (of: (s: SessionRow) => number) => (a: SessionRow, b: SessionRow) => of(a) - of(b);
const byText = (of: (s: SessionRow) => string) => (a: SessionRow, b: SessionRow) => of(a).localeCompare(of(b));

const listOf = (all: boolean): MockList<SessionRow> => ({
  text: (s) => [s.title, s.id, all ? s.person : undefined],
  filters: {
    kind: (s) => [s.kind],
    failed: (s) => (s.failed ? ["yes"] : []),
    saved: (s) => (s.assets + s.insights ? ["yes"] : []),
    persona: (s) => [s.persona],
    ...(all && { person: (s: SessionRow) => [s.person] }),
  },
  times: { at: (s) => s.last_active_at },
  sorts: {
    at: byText((s) => s.last_active_at), kind: byText((s) => s.kind), person: byText((s) => s.person),
    calls: byNumber((s) => s.calls), failed: byNumber((s) => s.failed), saved: byNumber((s) => s.assets + s.insights),
  },
});

const STEPS: MockList<SessionStep> = {
  text: (s) => [s.purpose, s.tool, s.tool_title, s.connection, s.error],
  filters: { failed: (s) => (s.failed ? ["yes"] : []) },
  sorts: { at: (a, b) => a.at.localeCompare(b.at) },
};

export const sessionHandlers = [
  ...PLACES.flatMap(({ base, all }) => {
    const mine = all ? mockSessions : mockSessions.filter((s) => s.person === MOCK_CALLER_EMAIL);
    const find = (id: unknown) => mine.find((s) => s.id === String(id));
    const gone = () => missing("This session is not here, or it is older than what is kept.");
    return [
      http.get(`${base}/sessions/list`, ({ request }) => mockList(request, mine, listOf(all), { retention_days: KEPT_DAYS, filling: false })),
      http.get(`${base}/sessions/:id/page`, ({ params }) => {
        const session = find(params.id);
        return session ? HttpResponse.json(mockSessionPage(session)) : gone();
      }),
      http.get(`${base}/sessions/:id/steps`, ({ params, request }) => (find(params.id) ? mockList(request, mockSteps(String(params.id)), STEPS) : gone())),
    ];
  }),

  // Everything that was recorded of one step.
  http.get("/api/v1/admin/audit/events/:id", ({ params }) => {
    const event = mockAuditEvents.find((e) => e.id === String(params.id));
    return event ? HttpResponse.json(event) : missing("audit event not found");
  }),
  http.get("/api/v1/portal/events/:id", ({ params }) => {
    const event = mockAuditEvents.find((e) => e.id === String(params.id) && e.user_id === MOCK_CALLER_EMAIL);
    return event ? HttpResponse.json(event) : missing("no such call");
  }),
];
