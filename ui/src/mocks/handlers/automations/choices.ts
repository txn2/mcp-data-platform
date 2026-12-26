import { http, HttpResponse } from "msw";

import type { Tried } from "@/api/automations/callTry";
import { callFailures, fileNow, lastEvent, sourceNamed, SOURCES, type MockSource } from "../../data/automations/handlerSettings";
import { findAutomation, handlerOf, mayChange, signedIn } from "../../data/automations/store";
import { DANA, LEE, ago, isAnalyst } from "../../data/projectStore";
import { mockList, type MockList } from "../../serverList";
import { ADMIN, gone, PORTAL, problem } from "./shared";

// What a new handler can be set to: sources of events (#3412), files (#3413),
// and trying the code on calls before it is saved (#3414).

const LIST: MockList<MockSource & { used: string[] }> = {
  text: (s) => [s.name, s.title],
  filters: { kind: (s) => [s.kind], on: (s) => [s.enabled ? "yes" : "no"] },
  order: (a, b) => b.events - a.events,
};

/** An administrator may choose every source, an owner the forms that they own. */
const mayUse = (s: MockSource) => !isAnalyst() || s.name === "form-audience-export";

const forOwner = (act: (a: NonNullable<ReturnType<typeof findAutomation>>, request: Request, params: Record<string, unknown>) => Response | Promise<Response> | undefined) => ({ params, request }: { params: Record<string, unknown>; request: Request }) => {
  const a = findAutomation(String(params.id));
  if (!a) return undefined;
  return mayChange(a.owner) ? act(a, request, params) : gone();
};

const NOT_THERE = "No file that you can choose has this reference. Check it, or ask an administrator. You can choose only files that you own.";

const says = ["This refund is over $500.", "", "", "Refunds are not possible for orders from last year.", ""];
const does: Record<string, NonNullable<Tried["calls"]>[number]["does"][]> = { policy: ["waits", "sent", "sent", "refused", "sent"], watch: ["starts", "starts", "nothing", "starts", "starts"] };

const masked = (value: unknown): unknown => JSON.parse(JSON.stringify(value).replace(/\+?\d[\d ]{6,}(\d{4})"/g, '••• $1"')) as unknown;

interface Asked {
  kind: string;
  approve?: boolean;
  operations: string[];
  conditions: unknown[];
  answer?: unknown;
}

function tried(automation: string, { kind, approve, operations, conditions, answer }: Asked): Tried {
  const version = findAutomation(automation)?.version ?? 1;
  if (automation === "au-limit" && !approve) return { version, calls: [], not_kept: 0, problem: "none_approved" };
  if (automation === "au-stock") return { version, calls: [], not_kept: 0, problem: "no_function" };
  if (kind === "transform") {
    if (JSON.stringify(answer).includes("fails")) return { version, calls: [], not_kept: 0, error: { message: "key “phone” not in dict", line: 14 } };
    return { version, calls: [], not_kept: 0, answer: masked(answer) };
  }
  if (conditions.length > 1) return { version, calls: [], not_kept: 12 };
  return {
    version,
    not_kept: 0,
    calls: does[kind]!.map((d, i) => ({ id: `call-${i}`, at: ago([46, 190, 410, 1500, 2900][i]!), person: i % 2 ? LEE : DANA, operation: operations[0] ?? "get_order", line: `POST /returns/${4711 + i}/accept`, does: d, ...(kind === "policy" && says[i] && { says: says[i] }), ...(d === "waits" && { approvers: ["persona:finance-executive"] }) })),
  };
}

export const choiceHandlers = [
  http.get(`${PORTAL}/scripts/:id/event-sources/list`, forOwner((a, request) => {
    const usedBy = (s: MockSource) => a.handlers.filter((h) => h.settings.event_source === s.name).map((h) => String(h.settings.environment ?? ""));
    return mockList(request, SOURCES.filter(mayUse).map((s) => ({ ...s, used: usedBy(s) })), LIST);
  })),
  http.get(`${PORTAL}/scripts/:id/event-sources/:name/last`, forOwner((_, __, params) => {
    const s = sourceNamed(params.name);
    const last = s && lastEvent(s);
    return last ? HttpResponse.json(last.too_large ? { event: { id: "evt_81", source: s.name, received_at: s.last_at }, encrypted: [], too_large: true } : last) : problem(404, "No event has arrived yet.");
  })),
  http.get(`${PORTAL}/scripts/:id/handler-file`, forOwner((_, request) => {
    const f = fileNow(new URL(request.url).searchParams.get("ref") ?? "");
    if (!f || (isAnalyst() && f.owner !== signedIn())) return problem(404, NOT_THERE);
    return HttpResponse.json(f);
  })),
  http.post(`${ADMIN}/scripts/:id/call-try`, async ({ params, request }) => HttpResponse.json(tried(String(params.id), (await request.json()) as Asked))),
  http.get(`${PORTAL}/handlers/:handler/failures`, ({ params }) => {
    if (!handlerOf(String(params.handler))) return undefined;
    return isAnalyst() ? problem(404, "no such handler") : HttpResponse.json({ data: callFailures(String(params.handler)) });
  }),
];
