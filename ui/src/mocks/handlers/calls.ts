import { http, HttpResponse } from "msw";

import type { CallPage, CallReview, CallRow } from "@/api/portal/hooks/calls";
import { MOCK_CALLER_EMAIL, mockAuditEvents } from "../data/audit";
import { mockCallRecords, mockTopCallers } from "../data/calls";
import { mockServices } from "../data/operations";
import { mockPersonaDetails } from "../data/personas";
import { KEPT_DAYS, mockSessions } from "../data/sessions";
import { mockTitleOf } from "../data/toolStore";
import { mockList, type MockList } from "../serverList";

// Calls (#3313, #3314). A person's own routes find only their own: another
// person's call is not there, which is also all that they are told.

const PLACES = [
  { base: "/api/v1/admin", all: true },
  { base: "/api/v1/portal", all: false },
];

function reviewOf(c: CallRow): CallReview | undefined {
  if (c.promoted_urn) return "published";
  if (c.rejected_at) return "declined";
  if (c.outcome !== "satisfied") return undefined;
  return c.kind === "graphql" ? "never" : "waiting";
}

const withReview = (c: CallRow): CallRow => ({ ...c, review: reviewOf(c) });
const byText = (of: (c: CallRow) => string | undefined) => (a: CallRow, b: CallRow) => (of(a) ?? "").localeCompare(of(b) ?? "");
const personOf = (c: CallRow) => c.user_email || c.user_id;

const listOf = (all: boolean): MockList<CallRow> => ({
  text: (c) => [c.purpose, c.statement, c.path, all ? personOf(c) : undefined],
  filters: {
    connection: (c) => [c.connection], tool: (c) => [c.tool_name], session: (c) => [c.session_id],
    result: (c) => [c.outcome], review: (c) => [c.review], kind: (c) => [c.kind],
    ...(all && { person: (c: CallRow) => [personOf(c)] }),
  },
  labels: { tool: mockTitleOf },
  times: { at: (c) => c.created_at },
  sorts: {
    at: byText((c) => c.created_at), connection: byText((c) => c.connection), result: byText((c) => c.outcome),
    kind: byText((c) => c.kind), review: byText((c) => c.review), person: byText(personOf), reuse: (a, b) => a.reuse_count - b.reuse_count,
  },
});

/** The calls that wait, the most used first. */
const waiting = (mine: CallRow[]) => mine.map(withReview).filter((c) => c.review === "waiting").sort((a, b) => b.reuse_count - a.reuse_count);

/** The operation as its service describes it, found by its name or by its line. */
function askedOf({ kind, connection, operation_id: id }: CallRow): CallPage["asked"] {
  const op = kind === "api" ? mockServices.find((s) => s.name === connection)?.ops.find((o) => o.operation_id === id || `${o.method} ${o.path}` === id) : undefined;
  return op && { operation_id: op.operation_id, spec: op.spec || undefined, method: op.method, path: op.path, summary: op.summary || undefined };
}

/** What a request sent, as it would be published. */
function valuesOf(call: CallRow): CallPage["values"] {
  if (call.kind !== "api" || call.arguments_not_kept) return undefined;
  const { path_params, query_params, headers, body } = (mockAuditEvents.find((e) => e.id === call.event_id)?.parameters ?? {}) as NonNullable<CallPage["values"]>;
  return path_params || query_params || headers || body ? { path_params, query_params, headers, body } : undefined;
}

function pageOf(call: CallRow, mine: CallRow[], all: boolean): CallPage {
  const queue = waiting(mine);
  const at = queue.findIndex((c) => c.id === call.id);
  const reads = call.kind === "sql" ? call.targets : [];
  const blocked = call.kind === "sql" && reads.length === 0 ? "reads_nothing" : call.kind === "api" && !call.operation_id ? "not_described" : undefined;
  return {
    ...withReview(call), reads, blocked, asked: askedOf(call), values: valuesOf(call), can_take_back: all || (call.promoted_by ?? call.rejected_by) === MOCK_CALLER_EMAIL, tool_title: mockTitleOf(call.tool_name), retention_days: KEPT_DAYS,
    session_title: mockSessions.find((s) => s.id === call.session_id)?.title,
    queue: { total: queue.length, position: at + 1, previous: queue[at - 1]?.id, next: at < 0 ? undefined : queue[at + 1]?.id },
  };
}

const problem = (status: number, detail: string, more: object = {}) => HttpResponse.json({ title: status === 404 ? "Not Found" : "Conflict", status, detail, ...more }, { status });

/** What each action does to a call that stands as it must, and what it says otherwise. */
const ACTS: Record<string, { from: CallReview; run: (c: CallRow, by: string, note: string) => void }> = {
  promote: { from: "waiting", run: (c, by) => Object.assign(c, { promoted_urn: c.targets[0] ?? c.reference, promoted_at: new Date().toISOString(), promoted_by: by }) },
  reject: { from: "waiting", run: (c, by, note) => Object.assign(c, { rejected_at: new Date().toISOString(), rejected_by: by, rejection_note: note }) },
  unpublish: { from: "published", run: (c) => Object.assign(c, { promoted_urn: undefined, promoted_at: undefined, promoted_by: undefined }) },
  "put-back": { from: "declined", run: (c) => Object.assign(c, { rejected_at: undefined, rejected_by: undefined, rejection_note: undefined }) },
};

function refusal(call: CallRow, from: CallReview) {
  const review = reviewOf(call);
  if (from !== "waiting") return problem(409, `nothing was changed: this call is not ${from} any more`);
  if (review !== "published" && review !== "declined") return problem(409, "only a call that something was made from can be published");
  return problem(409, "somebody else was faster", { review, decided_by: call.promoted_by ?? call.rejected_by, decided_at: call.promoted_at ?? call.rejected_at });
}

export const callHandlers = [
  http.get("/api/v1/admin/calls/top-callers", () => HttpResponse.json(mockTopCallers((persona) => mockPersonaDetails[persona]?.service_account ?? false))),
  ...PLACES.flatMap(({ base, all }) => {
    const mine: CallRow[] = all ? mockCallRecords : mockCallRecords.filter((c) => c.user_id === MOCK_CALLER_EMAIL);
    const find = (id: unknown) => mine.find((c) => c.id === String(id));
    return [
      http.get(`${base}/calls/list`, ({ request }) => mockList(request, mine.map(withReview), listOf(all), { retention_days: KEPT_DAYS })),
      http.get(`${base}/calls/:id/page`, ({ params }) => {
        const call = find(params.id);
        return call ? HttpResponse.json(pageOf(call, mine, all)) : problem(404, `This call is not here. A call that nothing came of is deleted after ${KEPT_DAYS} days.`);
      }),
      ...Object.entries(ACTS).map(([name, act]) =>
        http.post(`${base}/calls/:id/${name}`, async ({ params, request }) => {
          const call = find(params.id);
          if (!call) return problem(404, "call not found");
          if (reviewOf(call) !== act.from) return refusal(call, act.from);
          const { note = "" } = (await request.json().catch(() => ({}))) as { note?: string };
          act.run(call, MOCK_CALLER_EMAIL, note);
          return HttpResponse.json(call);
        }),
      ),
    ];
  }),
];
