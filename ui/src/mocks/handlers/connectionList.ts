import { http, HttpResponse } from "msw";

import type { ListedConnection } from "@/api/admin/hooks/connectionList";
import { kindLabel, SET_IN, stateWord, sayReason } from "@/pages/connections/words";
import { findMockConnection, listed, mockConnectionStore, mockStateOrder, testMockConnection, type MockConnection } from "../data/connectionStore";
import { mockList, mockPlace, type MockList } from "../serverList";
import { waitingSecrets } from "./secrets";

// The list of connections, how one stands and trying it (#3461,
// internal/admin/connlistapi). localStorage["mock-persona"] = "no-database" is
// a server whose connections all stand in its configuration file.

const ADMIN = "/api/v1/admin";
export const problem = (status: number, detail: string, more: object = {}) => HttpResponse.json({ type: "about:blank", title: detail, status, detail, ...more }, { status });

const noDatabase = () => globalThis.localStorage?.getItem("mock-persona") === "no-database";

/** What the administrator can see: without a database, what the file sets. */
function rows(): ListedConnection[] {
  const all = mockConnectionStore();
  const shown = noDatabase() ? all.filter((c) => c.set_in === "file").map((c) => ({ ...c, projects: [], problems: [], sign_in: null })) : all;
  return shown.map((c) => listed(c, noDatabase() ? [] : waitingSecrets()));
}

const names = (all: ListedConnection[]) => Object.fromEntries(all.flatMap((c) => (c.projects ?? []).map((p) => [p.id, p.name])));

const list = (all: ListedConnection[]): MockList<ListedConnection> => ({
  text: (c) => [c.name, c.description, c.address, kindLabel(c.kind), ...c.problems.flatMap((p) => [stateWord(p.state), sayReason(p.reason)]), ...(c.projects ?? []).map((p) => p.name)],
  filters: {
    kind: (c) => [c.kind],
    state: (c) => c.problems.map((p) => p.state),
    attention: (c) => [c.needs_attention ? "yes" : "no"],
    project: (c) => (c.projects?.length ? c.projects.map((p) => p.id) : ["none"]),
    set_in: (c) => [c.set_in],
    added_by: (c) => [c.added_by],
  },
  sorts: {
    state: (a, b) => mockStateOrder(a.state) - mockStateOrder(b.state) || a.name.localeCompare(b.name),
    kind: (a, b) => a.kind.localeCompare(b.kind) || a.name.localeCompare(b.name),
    name: (a, b) => a.name.localeCompare(b.name),
    tools: (a, b) => a.tools - b.tools,
    changed: (a, b) => (a.updated_at ?? "").localeCompare(b.updated_at ?? ""),
  },
  order: (a, b) => mockStateOrder(a.state) - mockStateOrder(b.state) || a.name.localeCompare(b.name),
  labels: { project: (v) => names(all)[v] ?? "No project", set_in: (v) => SET_IN[v as keyof typeof SET_IN]?.label ?? v },
});

export const named = (params: Record<string, unknown>) => findMockConnection(String(params.kind), decodeURIComponent(String(params.name)));

/** One that waits for a value is not asked. */
function tested(connection: MockConnection) {
  const waits = listed(connection, waitingSecrets()).waiting_for ?? [];
  if (waits.length) return { kind: connection.kind, name: connection.name, ok: false, error: `Not tested: ${waits[0]} has no value yet` };
  return testMockConnection(connection);
}

export const connectionListHandlers = [
  http.get(`${ADMIN}/connection-instances/list`, ({ request }) => {
    const all = rows();
    return mockList(request, all, list(all), { need_attention: all.filter((c) => c.needs_attention).length, sign_ins_known: globalThis.localStorage?.getItem("mock-sign-ins") !== "unknown", has_database: !noDatabase() });
  }),

  http.post(`${ADMIN}/connection-instances/bulk`, async ({ request }) => {
    const { action, ids } = (await request.json()) as { action: string; ids: string[] };
    const answers = ids.map((id) => {
      const connection = mockConnectionStore().find((c) => c.id === id);
      return { id, ...(connection ? tested(connection) : { ok: false, error: "there is no such connection" }) };
    });
    return HttpResponse.json({ action, requested: ids.length, applied: answers.filter((a) => a.ok).map((a) => a.id), skipped: answers.filter((a) => !a.ok).map(({ id, error }) => ({ id, reason: error })) });
  }),

  http.get(`${ADMIN}/connection-instances/:kind/:name/state`, ({ params, request }) => {
    const connection = named(params);
    if (!connection) return problem(404, "there is no such connection");
    const all = rows();
    return HttpResponse.json({ ...listed(connection, waitingSecrets()), unused: connection.unused, place: mockPlace(request, all, list(all), connection.id) });
  }),

  http.post(`${ADMIN}/connection-instances/:kind/:name/test`, ({ params }) => {
    const connection = named(params);
    if (!connection) return problem(404, "there is no such connection");
    const answer = tested(connection);
    return HttpResponse.json(answer, { status: answer.ok ? 200 : 503 });
  }),

  http.delete(`${ADMIN}/connection-instances/:kind/:name`, ({ params }) => {
    const connection = named(params);
    if (!connection) return problem(404, "there is no such connection");
    if (!connection.can_change) return problem(409, "The configuration file declares this connection. Remove it there.");
    mockConnectionStore().splice(mockConnectionStore().indexOf(connection), 1);
    return new HttpResponse(null, { status: 204 });
  }),
];
