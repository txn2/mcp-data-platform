import { http, HttpResponse } from "msw";

import type { Change } from "@/api/admin/hooks/changes";
import { mockChange, mockChanges, mockChangeText, mockNewestText, mockWriteText } from "../data/changes";
import { mockList, mockPlace, type MockList } from "../serverList";

// The Change Log's page (#3447, internal/admin/changelogapi) and the texts it
// can put back. localStorage["mock-persona"] = "no-database" is an
// administrator of a server without one, which records nothing.

const CONFIG = "/api/v1/admin/config";
const ME = "sarah.chen@example.com";

const ACTIONS: Record<string, string> = { created: "Created", changed: "Changed", deleted: "Deleted", original: "Back to the original" };
const problem = (status: number, detail: string, more: object = {}) => HttpResponse.json({ type: "about:blank", title: detail, status, detail, ...more }, { status });

const list = (changes: Change[]): MockList<Change> => ({
  text: mockChangeText,
  times: { at: (c) => c.at },
  filters: { kind: (c) => [c.kind], what: (c) => [c.thing], by: (c) => [c.by], act: (c) => [c.action] },
  sorts: { at: (a, b) => a.at.localeCompare(b.at), by: (a, b) => a.by.localeCompare(b.by), kind: (a, b) => a.kind.localeCompare(b.kind) },
  labels: {
    kind: (v) => changes.find((c) => c.kind === v)?.kind_name ?? v,
    what: (v) => changes.find((c) => c.thing === v)?.name ?? v.replace(/^[^/]*\//, ""),
    act: (v) => ACTIONS[v] ?? v,
  },
});

/** A save based on an older version is refused, with who saved since. */
function stale(request: Request, key: string) {
  const [based, now] = [request.headers.get("If-Match")?.replace(/"/g, ""), mockNewestText(key)];
  if (!based || !now || based === String(now.id)) return undefined;
  return problem(409, `this was changed by ${now.by} since you opened it`, { type: "urn:mcp-data-platform:problem:changed-since", changed_by: now.by, changed_at: now.at });
}

export const changeHandlers = [
  http.get(`${CONFIG}/changes/list`, ({ request }) => {
    const recorded = globalThis.localStorage?.getItem("mock-persona") !== "no-database";
    const changes = recorded ? mockChanges() : [];
    return mockList(request, changes, list(changes), { recorded });
  }),
  http.get(`${CONFIG}/changes/:id`, ({ params, request }) => {
    const one = mockChange(Number(params.id));
    if (!one) return problem(404, "There is no change with this address.");
    const changes = mockChanges();
    return HttpResponse.json({ ...one, place: mockPlace(request, changes, list(changes), String(one.id)) });
  }),

  http.put(`${CONFIG}/entries/:key`, async ({ params, request }) => {
    const key = String(params.key);
    const { value } = (await request.json()) as { value: string };
    const refused = stale(request, key);
    if (refused) return refused;
    if (!mockNewestText(key) && !key.startsWith("tool.") && !["server.tags", "portal.title"].includes(key)) return problem(404, "Not found");
    mockWriteText(key, ME, value);
    const version = String(mockNewestText(key)?.id ?? 0);
    return HttpResponse.json({ key, value, version, updated_by: ME, updated_at: new Date().toISOString() }, { headers: { "X-Change-Version": version } });
  }),
  http.delete(`${CONFIG}/entries/:key`, ({ params, request }) => {
    const refused = stale(request, String(params.key));
    if (refused) return refused;
    mockWriteText(String(params.key), ME);
    return new HttpResponse(null, { status: 204, headers: { "X-Change-Version": String(mockNewestText(String(params.key))?.id ?? 0) } });
  }),
];
